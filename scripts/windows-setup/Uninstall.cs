using System;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Media;
using Microsoft.Win32;

internal sealed partial class Receiver {
    const string AppKey=@"Software\Microsoft\Windows\CurrentVersion\Uninstall\TANOKAMI.Receiver";
    const string Tool="TANOKAMI-Uninstall-x64.exe";
    string Parent {get{return Path.GetDirectoryName(Root);}}
    string Uninstaller {get{return Path.Combine(Parent,Tool);}}

    static bool Same(string x,string y){return String.Equals(x,y,StringComparison.OrdinalIgnoreCase);}
    static void NoLink(string path){
        try{
            if((File.GetAttributes(path)&FileAttributes.ReparsePoint)!=0)
                throw new SetupIssue("リンク先は変更できません。保存先を確認してください。");
        }catch(FileNotFoundException){}catch(DirectoryNotFoundException){}
    }
    static string Hash(string file){
        using(var sha=SHA256.Create())
        using(var input=File.OpenRead(file))return BitConverter.ToString(sha.ComputeHash(input)).Replace("-","");
    }
    void RegisterUninstaller(){
        NoLink(Uninstaller);
        var bytes=Resource("uninstall.exe");
        if(!File.Exists(Uninstaller)){
            using(var stream=new FileStream(Uninstaller,FileMode.CreateNew))stream.Write(bytes,0,bytes.Length);
        }else if(!File.ReadAllBytes(Uninstaller).SequenceEqual(bytes)){
            throw new SetupIssue("別のアンインストーラーがあります。保存先を確認してください。");
        }
        File.WriteAllText(At("uninstall.sha256"),Hash(Uninstaller));
#if SETUP_TEST
        File.WriteAllText(At("registered.test"),Quote(Uninstaller));
#else
        using(var key=Registry.CurrentUser.CreateSubKey(AppKey)){
            key.SetValue("DisplayName","TANOKAMI 受信機");
            key.SetValue("DisplayIcon",At(Manager));
            key.SetValue("InstallLocation",Root);
            key.SetValue("UninstallString",Quote(Uninstaller));
            key.SetValue("NoModify",1);
            key.SetValue("NoRepair",1);
        }
#endif
    }
    void Unregister(string saved){
#if SETUP_TEST
        File.Delete(Path.Combine(saved,"registered.test"));
#else
        using(var key=Registry.CurrentUser.OpenSubKey(AppKey)){
            if(key==null || !Same(key.GetValue("InstallLocation") as string,Root) ||
                !Same(key.GetValue("UninstallString") as string,Quote(Uninstaller)))return;
        }
        Registry.CurrentUser.DeleteSubKey(AppKey,false);
#endif
    }

    // All paths are relative to a fixed per-user location. Never use the registry
    // or a user-editable JSON field as an instruction to delete a file.
    internal void ValidateInstallation(){
        NoLink(Parent);NoLink(Root);NoLink(Uninstaller);
        if(!Installed)throw new SetupIssue(Existing?"手動で設置した受信機は対象外です。":"このユーザーの受信機は見つかりません。");
        foreach(var file in new[]{Marker,"receiver.json",Manager,"tanokami.exe","tls",@"tls\authority.cer",
            @"tls\server.cer","pc",@"pc\tls",@"pc\tls\authority.cer",@"pc\tls\server.cer",LanRecord,"data","uninstall.sha256","lan.enabled"})NoLink(At(file));
        if(!File.Exists(At(Manager)) || !File.Exists(At("tanokami.exe")))
            throw new SetupIssue("受信機のファイルがそろっていません。");
        Address();
        var meta=Parse(File.ReadAllText(At(Marker)));
        if(!(meta["startup"] is bool))throw new InvalidDataException();
        if(PcOnly || Directory.Exists(At("pc")))ValidateIssuer(@"pc\tls");
        if(LanAddress()!=null)ValidateIssuer("tls");
    }
    void ValidateIssuer(string dir){
        using(var ca=Authority(dir))
        using(var server=new X509Certificate2(At(Path.Combine(dir,"server.cer")))){
            if(!server.Issuer.Equals(ca.Subject) || !ca.Subject.StartsWith("CN=TANOKAMI Local "))
                throw new InvalidDataException();
        }
    }
    internal void StopReceiver(){
        foreach(var p in Process.GetProcessesByName("tanokami")){
            using(p){
                try{
                    if(!Same(p.MainModule.FileName,At("tanokami.exe")))continue;
                }catch(InvalidOperationException){continue;}
                catch(System.ComponentModel.Win32Exception){continue;}
                EventWaitHandle signal;
                if(!EventWaitHandle.TryOpenExisting(@"Local\TANOKAMI.Stop."+p.Id,out signal)){
                    if(p.HasExited)continue;
                    throw new SetupIssue("受信機を停止できません。自動起動を解除してサインインし直し、受信機を開かずに再試行してください。");
                }
                using(signal)signal.Set();
                // A process discovered by name has no owned exit-code handle
                // in .NET Framework. Wait for it, then verify the image is free.
                if(!p.WaitForExit(25000))
                    throw new SetupIssue("受信機の終了を確認できません。少し待ってから再試行してください。");
            }
        }
        // Deny cleanup if a running copy could not be inspected.
        using(File.Open(At("tanokami.exe"),FileMode.Open,FileAccess.Read,FileShare.None)){}
    }
    void RemoveShortcut(Environment.SpecialFolder folder,string title,string arguments){
        var path=ShortcutPath(folder,title);
        if(!Path.IsPathRooted(path) || !File.Exists(path))return;
        NoLink(path);
        dynamic shell=Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
        dynamic shortcut=shell.CreateShortcut(path);
        if(Same((string)shortcut.TargetPath,At(Manager)) && (string)shortcut.Arguments==arguments)File.Delete(path);
    }
#if !SETUP_TEST
    bool HasRule(string ip){
        dynamic policy=Activator.CreateInstance(Type.GetTypeFromProgID("HNetCfg.FwPolicy2"));
        string name="TANOKAMI Receiver "+ip;
        foreach(dynamic rule in policy.Rules){
            if(Same((string)rule.Name,name) && Same((string)rule.ApplicationName,At("tanokami.exe")) &&
                rule.Direction==1 && rule.Protocol==6 && (string)rule.LocalPorts==Port.ToString())return true;
        }
        return false;
    }
#endif
    void RemoveLanSettings(){
        var ip=LanAddress();
        if(ip==null)return;
#if SETUP_TEST
        if(File.Exists(At("cancel.test")))throw new SetupIssue("通信許可の解除を中断しました。");
#else
        if(HasRule(ip)){
            var start=new ProcessStartInfo(Path.Combine(Environment.SystemDirectory,"netsh.exe"),FirewallArgs(ip,true)){
                UseShellExecute=true,Verb="runas",WindowStyle=ProcessWindowStyle.Hidden
            };
            using(var p=Process.Start(start)){
                p.WaitForExit();
                if(p.ExitCode!=0 || HasRule(ip))throw new SetupIssue("通信許可を解除できませんでした。Windowsの確認で許可して再試行してください。");
            }
        }
#endif
        RemoveTrust("tls");
        File.Delete(At("lan.enabled"));
    }
    void RemoveTrust(string dir){
#if SETUP_TEST
        File.Delete(At(Path.Combine(dir,"trusted.test")));
#else
        using(var ca=Authority(dir))
        using(var store=new X509Store(StoreName.Root,StoreLocation.CurrentUser)){
            store.Open(OpenFlags.ReadWrite);
            if(store.Certificates.Contains(ca))store.Remove(ca);
            if(store.Certificates.Contains(ca))throw new SetupIssue("証明書の解除が必要です。確認画面で許可して再試行してください。");
        }
#endif
    }
    void RemoveWindowsSettings(){
        RemoveLanSettings();
        if(Directory.Exists(At("pc")))RemoveTrust(@"pc\tls");
        RemoveShortcut(Environment.SpecialFolder.Startup,"TANOKAMI 受信機","--auto");
        RemoveShortcut(Environment.SpecialFolder.Programs,"TANOKAMI","");
        RemoveShortcut(Environment.SpecialFolder.Programs,Connect,ConnectArg);
        RemoveShortcut(Environment.SpecialFolder.DesktopDirectory,Dashboard,DashboardArg);
    }

    // Preserve modified files, unknown files, credentials and the complete DB
    // directory (including SQLite journals). No directory tree is ever deleted.
    static void RemovePackage(string saved){
        foreach(string row in Encoding.UTF8.GetString(Resource("payload.txt")).Split('\n')){
            if(row.Trim().Length==0)continue;
            var pair=row.Trim().Split('|');
            string file=saved;
            foreach(var part in pair[1].Split('/')){
                if(part=="" || part=="." || part==".." || part.IndexOfAny(Path.GetInvalidFileNameChars())>=0)
                    throw new InvalidDataException();
                file=Path.Combine(file,part);
                NoLink(file);
            }
            if(File.Exists(file) && Hash(file)==pair[0])File.Delete(file);
        }
        File.Delete(Path.Combine(saved,Manager));
        foreach(var leaf in new[]{"setup.complete","uninstall.sha256",Marker})
            File.Delete(Path.Combine(saved,leaf));
    }
    void RemoveTool(string hash){
        if(hash==null || !File.Exists(Uninstaller) || Hash(Uninstaller)!=hash)return;
        if(!Same(Self,Uninstaller)){File.Delete(Uninstaller);return;}
        // The running image is locked. Only remove this exact build after it exits.
        if(!HasShell())throw new SetupIssue("アンインストーラーが残りました。");
        var start=Hidden(Shell,"-NoProfile -NonInteractive -Command \""+
            "$p=Get-Process -Id $env:TK_STOP_PID -ErrorAction SilentlyContinue; "+
            "if($p){$p.WaitForExit()}; $f=$env:TK_REMOVE_EXE; "+
            "if(Test-Path -LiteralPath (Join-Path (Split-Path -Parent $f) 'Receiver')){exit}; "+
            "if((Get-FileHash -LiteralPath $f).Hash -eq $env:TK_REMOVE_HASH){Remove-Item -LiteralPath $f}\"");
        start.EnvironmentVariables["TK_STOP_PID"]=Process.GetCurrentProcess().Id.ToString();
        start.EnvironmentVariables["TK_REMOVE_EXE"]=Uninstaller;
        start.EnvironmentVariables["TK_REMOVE_HASH"]=hash;
        Process.Start(start).Dispose();
    }
    internal bool CleanupIncomplete;
    internal string Uninstall(){
        ValidateInstallation();
        var hash=File.Exists(At("uninstall.sha256"))?File.ReadAllText(At("uninstall.sha256")):null;
        using(UpdateLease()){StopReceiver();}
        RemoveWindowsSettings();
        var saved=Path.Combine(Parent,"Saved-"+DateTime.Now.ToString("yyyyMMdd-HHmmss")+"-"+Guid.NewGuid().ToString("N").Substring(0,8));
        Directory.Move(Root,saved);
        // The rename commits removal. Never roll back or purge the retained data on failure.
        foreach(Action finish in new Action[]{()=>Unregister(saved),()=>RemovePackage(saved),()=>RemoveTool(hash)}){
            try{finish();}catch{CleanupIncomplete=true;}
        }
        return saved;
    }
}

internal sealed partial class Setup {
    internal Window RemovalPreview(){
        window.Title="TANOKAMI  |  アンインストール";
        Text("Kicker","Windows 版");
        Text("Step0","01　内容の確認");
        Text("Step1","02　受信機の削除");
        Text("Step2","03　履歴の確認");
        Step(0);
        next.IsDefault=false;
        other.IsCancel=true;
        try{
            receiver.ValidateInstallation();
            Content("受信機をアンインストールしますか？",
                "子機からの受信を停止し、アプリと自動起動、専用の通信許可と証明書を削除します。",
                "測定履歴と子機の設定は残ります",
                "完了後に保存先を開けます。再インストールすると新しい受信機として始まります。子機への書き込みが終わってから進めてください。");
            next.Background=new SolidColorBrush(Color.FromRgb(157,57,38));
            Actions("アンインストール",Remove,"キャンセル",window.Close);
        }catch(Exception ex){
            Content("削除できる受信機がありません",ex is SetupIssue?ex.Message:"インストールの記録と専用証明書が一致するか確認してください。",
                "変更はありません","受信機を設定したWindowsユーザーで開いてください。");
            Actions("閉じる",window.Close,"",window.Close);
            other.Visibility=Visibility.Collapsed;
        }
        return window;
    }
    internal void RemovalDone(string saved){
        Step(2);
        next.ClearValue(System.Windows.Controls.Control.BackgroundProperty);
        Content(receiver.CleanupIncomplete?"一部のファイルや登録が残りました":"アンインストールが完了しました",
            "受信を停止しました。測定履歴と設定は次の場所に保存されています。",
            "保存先には鍵が含まれます。共有しないでください。",saved);
        Actions("保存先を開く",()=>Link(saved),"閉じる",window.Close);
    }
    async void Remove(){
        if(busy)return;
        Lock(true);
        Step(1);
        Content("受信機を取り外しています","この画面を開いたままお待ちください。",
            "Windowsの確認が表示されたら","通信許可と証明書の解除を確認してください。");
        try{
            string saved=await Task.Run(()=>receiver.Uninstall());
            RemovalDone(saved);
        }catch(Exception ex){
            Content("アンインストールを中断しました",ex is SetupIssue?ex.Message:
                "Windowsの許可と、受信機のファイルを開いているアプリがないか確認してください。",
                "測定履歴は残っています","受信が停止している場合があります。もう一度お試しください。");
            Actions("再試行",Remove,"閉じる",window.Close);
        }finally{Lock(false);}
    }
    void RunUninstaller(){
        Environment.CurrentDirectory=Path.GetDirectoryName(Receiver.Self);
        next.Click+=(s,e)=>((Action)next.Tag)();
        other.Click+=(s,e)=>((Action)other.Tag)();
        Application.Current.Run(RemovalPreview());
    }
}
