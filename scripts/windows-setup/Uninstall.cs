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
                throw new SetupIssue(SetupCopy.LinkedPath);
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
            throw new SetupIssue(SetupCopy.OtherUninstaller);
        }
        File.WriteAllText(At("uninstall.sha256"),Hash(Uninstaller));
#if SETUP_TEST
        File.WriteAllText(At("registered.test"),Quote(Uninstaller));
#else
        using(var key=Registry.CurrentUser.CreateSubKey(AppKey)){
            key.SetValue("DisplayName",ReceiverName);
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
        if(!Installed)throw new SetupIssue(Existing?SetupCopy.ManualInstall:SetupCopy.MissingReceiver);
        foreach(var file in new[]{Marker,"receiver.json",Manager,"tanokami.exe","tls",@"tls\authority.cer",
            @"tls\server.cer","pc",@"pc\tls",@"pc\tls\authority.cer",@"pc\tls\server.cer",LanRecord,"data","uninstall.sha256","lan.enabled"})NoLink(At(file));
        if(!File.Exists(At(Manager)) || !File.Exists(At("tanokami.exe")))
            throw new SetupIssue(SetupCopy.MissingFiles);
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
                    throw new SetupIssue(SetupCopy.StopFailed);
                }
                using(signal)signal.Set();
                // A process discovered by name has no owned exit-code handle
                // in .NET Framework. Wait for it, then verify the image is free.
                if(!p.WaitForExit(25000))
                    throw new SetupIssue(SetupCopy.WaitForStop);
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
        if(File.Exists(At("cancel.test")))throw new SetupIssue(SetupCopy.FirewallCancelled);
#else
        if(HasRule(ip)){
            var start=new ProcessStartInfo(Path.Combine(Environment.SystemDirectory,"netsh.exe"),FirewallArgs(ip,true)){
                UseShellExecute=true,Verb="runas",WindowStyle=ProcessWindowStyle.Hidden
            };
            using(var p=Process.Start(start)){
                p.WaitForExit();
                if(p.ExitCode!=0 || HasRule(ip))throw new SetupIssue(SetupCopy.FirewallFailed);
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
            if(store.Certificates.Contains(ca))throw new SetupIssue(SetupCopy.RemoveTrust);
        }
#endif
    }
    void RemoveWindowsSettings(){
        RemoveLanSettings();
        if(Directory.Exists(At("pc")))RemoveTrust(@"pc\tls");
        RemoveShortcut(Environment.SpecialFolder.Programs,"TANOKAMI","");
        foreach(bool en in new[]{false,true}){
            RemoveShortcut(Environment.SpecialFolder.Startup,SetupCopy.ReceiverName.In(en),"--auto");
            RemoveShortcut(Environment.SpecialFolder.Programs,SetupCopy.NodeName.In(en),ConnectArg);
            RemoveShortcut(Environment.SpecialFolder.DesktopDirectory,SetupCopy.DashboardName.In(en),DashboardArg);
        }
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
        if(!HasShell())throw new SetupIssue(SetupCopy.UninstallerRemains);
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
        Title(SetupCopy.RemoveTitle);
        Text("Kicker",SetupCopy.Windows);
        Text("Step0",SetupCopy.ReviewRemovalStep);
        Text("Step1",SetupCopy.RemoveStep);
        Text("Step2",SetupCopy.CheckFilesStep);
        Step(0);
        next.IsDefault=false;
        other.IsCancel=true;
        try{
            receiver.ValidateInstallation();
            Content(SetupCopy.ConfirmRemoval,
                SetupCopy.RemovalInfo,
                SetupCopy.RemovalNotice,
                SetupCopy.RemovalDetails);
            next.Background=new SolidColorBrush(Color.FromRgb(157,57,38));
            Actions(SetupCopy.Uninstall,Remove,SetupCopy.Cancel,window.Close);
        }catch(Exception ex){
            Content(SetupCopy.NothingToRemove,ex is SetupIssue?((SetupIssue)ex).Description:SetupCopy.CheckCertificate,
                SetupCopy.NoChanges,SetupCopy.UseAccount);
            Actions(SetupCopy.Close,window.Close,SetupCopy.Empty,window.Close);
            other.Visibility=Visibility.Collapsed;
        }
        return window;
    }
    internal void RemovalDone(string saved){
        Step(2);
        next.ClearValue(System.Windows.Controls.Control.BackgroundProperty);
        Content(receiver.CleanupIncomplete?SetupCopy.CleanupIncomplete:SetupCopy.Removed,
            SetupCopy.Stopped,
            SetupCopy.ProtectKeys,new Caption(saved,saved));
        Actions(SetupCopy.OpenFolder,()=>Link(saved),SetupCopy.Close,window.Close);
    }
    async void Remove(){
        if(busy)return;
        Lock(true);
        Step(1);
        Content(SetupCopy.Removing,SetupCopy.KeepOpen,
            SetupCopy.RemovalPrompt,SetupCopy.RemovePermissions);
        try{
            string saved=await Task.Run(()=>receiver.Uninstall());
            RemovalDone(saved);
        }catch(Exception ex){
            Content(SetupCopy.RemovalInterrupted,ex is SetupIssue?((SetupIssue)ex).Description:
                SetupCopy.CloseFiles,
                SetupCopy.ReadingsKept,SetupCopy.MayHaveStopped);
            Actions(SetupCopy.Retry,Remove,SetupCopy.Close,window.Close);
        }finally{Lock(false);}
    }
    void RunUninstaller(){
        Environment.CurrentDirectory=Path.GetDirectoryName(Receiver.Self);
        next.Click+=(s,e)=>((Action)next.Tag)();
        other.Click+=(s,e)=>((Action)other.Tag)();
        Application.Current.Run(RemovalPreview());
    }
}
