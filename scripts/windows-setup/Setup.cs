using System;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Net;
using System.Net.Sockets;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Markup;
using System.Windows.Media;
using System.Windows.Media.Imaging;

internal sealed partial class Setup {
    readonly Receiver receiver;
    readonly Window window;
    readonly Button next,other;
    readonly ComboBox address;
    readonly CheckBox startup;
    readonly bool automatic,connect;
    bool busy;
    T Find<T>(string name) where T:FrameworkElement {return (T)window.FindName(name);}
    void Text(string key,string text){Find<TextBlock>(key).Text=text;}
    void Show(string key,bool visible){Find<FrameworkElement>(key).Visibility=visible?Visibility.Visible:Visibility.Collapsed;}

    internal Setup(Receiver app,bool auto,bool addNode=false){
        connect=addNode;
        receiver=app;
        automatic=auto;
        window=(Window)XamlReader.Load(new MemoryStream(Receiver.Resource("Setup.xaml")));
        using (var stream = new MemoryStream(Receiver.Resource("brand.ico"))) {
            var frames = new IconBitmapDecoder(stream, BitmapCreateOptions.PreservePixelFormat, BitmapCacheOption.OnLoad).Frames;
            Find<Image>("Brand").Source = frames.OrderByDescending(frame => frame.PixelWidth).First();
        }
#if FIELD_TEST
        window.Title="TANOKAMI  |  実機試験用・未署名  |  ビルド "+Receiver.BuildNumber;
#endif
        next=Find<Button>("Next");other=Find<Button>("Other");
        address=Find<ComboBox>("Address");startup=Find<CheckBox>("Startup");
        window.Closing+=(s,e)=>{e.Cancel=busy;};
        window.MaxHeight=Math.Max(window.MinHeight,SystemParameters.WorkArea.Height-12);
    }
    void Step(int index){
        for(int i=0;i<3;i++){
            var step=Find<TextBlock>("Step"+i);
            step.Foreground=i==index?Brushes.White:new SolidColorBrush(Color.FromRgb(186,207,193));
            step.FontWeight=i==index?FontWeights.Bold:FontWeights.Normal;
        }
        Find<ScrollViewer>("Scroll").ScrollToTop();
    }
    void Actions(string label,Action primary,string secondary,Action fallback){
        next.Content=label;next.Command=null;
        next.Tag=primary;
        other.Content=secondary;
        other.Tag=fallback;
    }
    void Content(string heading,string intro,string title,string desc){
        Text("Heading",heading); Text("Intro",intro);
        Text("NoteTitle",title);Text("Note",desc);
        Show("Network",false);Show("Startup",false);Show("Progress",false);
        Text("Feedback","");
    }
    void Lock(bool on){
        busy=on;
        next.IsEnabled=other.IsEnabled=address.IsEnabled=startup.IsEnabled=!on;
    }
    internal static string Browser(){
        foreach(var root in new[]{Environment.SpecialFolder.ProgramFilesX86,Environment.SpecialFolder.ProgramFiles}){
            foreach(var rel in new[]{@"Microsoft\Edge\Application\msedge.exe",@"Google\Chrome\Application\chrome.exe"}){
                var exe=Path.Combine(Environment.GetFolderPath(root),rel);
                if(File.Exists(exe))return exe;
            }
        }
        throw new SetupIssue("このPCにMicrosoft EdgeまたはGoogle Chromeをインストールしてください。");
    }
    void Open(string url){
#if SETUP_TEST
        File.WriteAllText(receiver.At("opened.test"),url);
        window.Close();
#else
        try{
            Process.Start(new ProcessStartInfo(Browser(),url){UseShellExecute=true});
            window.Close();
        }catch{Text("Feedback","EdgeまたはChromeで次のページを開いてください。 "+url);}
#endif
    }
    void Link(string url){
        try{Process.Start(new ProcessStartInfo(url){UseShellExecute=true});}
        catch{Text("Feedback","開けませんでした。 "+url);}
    }
    void Dependency(){
        Step(0);
        Content("ダッシュボードの準備","このPCで安全にダッシュボードを開くために、MicrosoftのPowerShell 7.6 LTS以上が必要です。",
            "Windowsのアプリ配布機能を使います","WinGetでMicrosoftの公式パッケージを取得します。インストールの確認が表示されたら許可してください。");
        Actions(File.Exists(Receiver.Shell) ? "PowerShellを更新" : "PowerShellをインストール",GetShell,"再確認",Check);
    }
    // The receiver binds to Program Files\PowerShell\7, not the per-user MSIX.
    // WinGet's short version "7.6" can select 7.6.0, so request the full latest LTS patch.
    const string ShellPackage=" --id Microsoft.PowerShell --exact --source winget --disable-interactivity";
    internal static string ShellInstallArgs(string versions,bool upgrade){
        Version latest=null;
        foreach(var line in versions.Split('\n')){
            Version v;
            if(Version.TryParse(line.Trim(),out v) && v.Major==7 && v.Minor==6 && v.Build>=0 &&
                (latest==null || v>latest))latest=v;
        }
        if(latest==null)return null;
        return (upgrade ? "upgrade" : "install")+ShellPackage+" --version "+latest+
            " --installer-type wix --scope machine --silent";
    }
    static void InstallShell(string winget){
        var query=Receiver.Hidden(winget,"show"+ShellPackage+" --versions");
        query.RedirectStandardOutput=true;
        string args;
        using(var p=Process.Start(query)){
            var list=p.StandardOutput.ReadToEndAsync();
            if(!p.WaitForExit(30000)){p.Kill();return;}
            if(p.ExitCode!=0)return;
            args=ShellInstallArgs(list.Result,File.Exists(Receiver.Shell));
        }
        if(args==null)return;
        using(var p=Process.Start(Receiver.Hidden(winget,args)))p.WaitForExit();
    }
    async void GetShell(){
        if(busy)return;
        Lock(true);
        Text("Feedback","PowerShellの準備が終わるまでお待ちください。");
        try{
            var winget=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),@"Microsoft\WindowsApps\winget.exe");
            await Task.Run(()=>InstallShell(winget));
        }catch(System.ComponentModel.Win32Exception){}
        catch(InvalidOperationException){}
        catch(IOException){}
        finally{Lock(false);}
        if(Receiver.HasShell()){Check();return;}
        Content("PowerShellを準備してください","Windowsの自動インストールを完了できませんでした。",
            "Microsoftの配布ページから入手","PowerShell 7.6 LTS以上のWindows x64用MSIを標準の場所にインストールし、再確認を押してください。");
        Actions("Microsoftの配布ページへ",()=>Link("https://learn.microsoft.com/ja-jp/powershell/scripting/install/install-powershell-on-windows"),"再確認",Check);
    }
    void Welcome(){
        Step(0);
        Text("Kicker","はじめての設定");
        Content("ダッシュボードをインストール","このPCだけで始められます。子機やセンサーは後から追加できます。",
            "このPCで安全に開くために","このWindowsユーザーに管理権限と専用のルート証明書を設定します。証明書はほかのアプリにも適用されます。LANからの接続は許可しません。");
        Show("Startup",true);
        Actions("同意してインストール",Install,"閉じる",window.Close);
    }
    void Networks(System.Collections.Generic.List<Lan> items){
        Step(0);
        Text("Kicker","子機の接続設定");
        Text("Step0","01　接続先の選択");
        Text("Step1","02　通信の許可");
        Text("Step2","03　子機の設定");
        Content("子機からの受信を有効にする","設定後は新しいアドレスで開きます。保存したデータは引き継ぎます。",
            "証明書と通信の許可","LAN用のルート証明書をこのユーザーに追加し、同じネットワークの端末から測定値を閲覧できるようにします。");
        Show("Network",true);
        address.ItemsSource=items;
        address.SelectedIndex=items.Count==1?0:-1;
        Actions("同意して受信を有効にする",Install,"キャンセル",window.Close);
    }
    void Problem(Exception ex){
        var msg=ex is SetupIssue?ex.Message:
            ex is System.ComponentModel.Win32Exception?"Windowsの確認が完了しませんでした。もう一度許可してください。":
            ex is System.Security.Cryptography.CryptographicException?"証明書または保存した鍵を確認できませんでした。設定したWindowsユーザーで再試行してください。":
            "インストール先の空き容量と書き込み権限、PowerShellの設定を確認してください。";
        Content("準備を完了できませんでした",msg,"もう一度試すには","この画面から再試行できます。すでにある測定履歴と子機の登録は残ります。");
        Actions("再試行",Check,"閉じる",window.Close);
        if(!window.IsVisible)window.Show();
    }
    void NetworkProblem(string ip){
        Step(0);
        Text("Kicker","子機の接続設定");
        Content("子機を受信するLANを確認してください",ip==null?
            "PCを子機と同じ自宅・農場のLANに接続してください。接続先のプロパティで「プライベート」を選びます。":
            "設定時のアドレス "+ip+" がありません。元のネットワークに接続し、ルーターの設定でこのPCのアドレスを元に戻してください。",
            ip==null?"ダッシュボードはこのまま使えます":"自宅・農場のLANで受信します","自分で管理しているネットワークだけをプライベートにしてください。接続を変更したら、再確認を押してください。");
        Actions("再確認",Check,"ネットワーク設定",()=>Link("ms-settings:network-status"));
    }
    void Existing(){
        Step(0);
        Content("設定済みの受信機があります","インストール先に以前のファイルがあるため、上書きを止めました。",
            "測定履歴と子機の設定を保持しています","すでに受信機が動いている場合は、そのダッシュボードを開けます。停止中は従来の方法で起動してください。");
        Actions("ダッシュボードを開く",()=>{
            try{Open(receiver.Origin+"/");}catch{Text("Feedback","既存の受信機の設定を確認してください。");}
        },"閉じる",window.Close);
    }
    void Progress(string title,int value){
        Text("NoteTitle",title);
        Find<ProgressBar>("Progress").Value=value;
    }
    void Installing(bool lan){
        Step(1);Text("Kicker",lan?"子機の接続設定":"ダッシュボードの設定");
        Content("このPCを準備しています","この画面を開いたままお待ちください。",
            "受信機を準備しています",lan?"Windowsで証明書と通信の許可を確認してください。切り替え中は受信機が一度停止します。":"「TANOKAMI Local」で始まる証明書の確認が表示されたら、内容を確認して許可してください。");
        Show("Progress",true);Progress("受信機を準備しています",1);
        Actions("設定中",null,"閉じる",null);
    }
    void Done(bool local){
        Step(2);Text("Kicker","準備完了");
        Content("ダッシュボードを開けます","初回はブラウザーで管理パスワードを設定できます。次回からはデスクトップの［TANOKAMI ダッシュボード］を開いてください。",
            "子機を追加するときは",local?"Windowsのスタートメニューで［TANOKAMI 子機の接続設定］を開きます。":"［子機とセンサー］で［＋ 子機を追加］を選びます。");
        Actions("ダッシュボードを開く",()=>Open(receiver.Origin+"/"),"閉じる",window.Close);
    }
    async void Check(){
        if(busy)return;
        Lock(true);
        bool resume=false;
        try{
            if(receiver.Updating){
                try{
                    await Task.Run(()=>receiver.Recover());
                    UpdateSteps();
                    Step(2);
                    Content("前の版に戻しました","受信機を再起動しました。","測定履歴を引き継ぎました","ダッシュボードで最終受信時刻を確認してください。");
                    Actions("ダッシュボードを開く",()=>Open(receiver.Origin+"/"),"閉じる",window.Close);
                }catch(Exception ex){UpdateProblem(ex);}
                return;
            }
            if(receiver.Existing){Existing();return;}
            if(!Receiver.HasShell()){Dependency();return;}
            if(!receiver.Installed){Welcome();return;}
            var ip=receiver.Address();
            bool local=receiver.PcOnly;
            if(!local || (connect && receiver.Ready)){
                Text("Feedback","使用できるネットワークを確認しています…");
                var lans=await Task.Run(()=>Receiver.Networks());
                if(local){
                    if(lans.Count==0)NetworkProblem(null);else Networks(lans);
                    return;
                }
                for(int i=0;receiver.Ready && i<8 && !lans.Any(x=>x.Ip==ip);i++){
                    await Task.Delay(5000);
                    lans=await Task.Run(()=>Receiver.Networks());
                }
                if(!lans.Any(x=>x.Ip==ip)){NetworkProblem(ip);return;}
            }
            if(!receiver.Ready){
                Content("受信機の準備を再開します","前回の設定を使います。","Windowsの確認を許可してください",
                    local?"このユーザーに専用の証明書と管理権限を設定します。LANからの接続は許可しません。":"専用の証明書を登録し、同じLANの端末から測定値を閲覧できるようにします。");
                Actions("同意して再開",Install,"閉じる",window.Close);
                return;
            }
            if(receiver.External && !connect){
                try{
                    if(await Task.Run(()=>receiver.CanUpdate())){UpdatePreview();return;}
                }catch(Exception ex){UpdateProblem(ex);return;}
            }
            Text("Feedback","受信機に接続しています…");
            await Task.Run(()=>receiver.Launch());
            if(automatic){resume=true;return;}
            Done(local);
            Lock(false);
            Open(receiver.Origin+(connect?"/usb-setup.html":"/"));
        }catch(Exception ex){Problem(ex);}
        finally{
            Lock(false);
            if(resume)window.Close();
            else if(automatic){window.ShowInTaskbar=true;window.WindowState=WindowState.Normal;}
        }
    }
    async void Install(){
        if(busy)return;
        var lan=address.SelectedItem as Lan;
        bool enabling=connect && receiver.Ready && receiver.PcOnly;
        if(enabling && lan==null){Text("Feedback","使うネットワークを選んでください。");return;}
        Lock(true);
        bool auto=startup.IsChecked==true;
        Installing(enabling || (receiver.Installed && !receiver.PcOnly));
        try{
            if(enabling){
                Browser();
                if(!(await Task.Run(()=>Receiver.Networks())).Any(x=>x.Ip==lan.Ip)){NetworkProblem(null);return;}
                await Task.Run(()=>receiver.ConnectLan(lan.Ip));
                Step(2);
                Content("子機を追加できます","新しいダッシュボードで測定値を確認できます。以前のタブは閉じてください。",
                    "USBの接続はあとで行います","子機とデータ転送用USBケーブルを準備してください。");
                Actions("子機の設定へ",()=>Open(receiver.Origin+"/usb-setup.html?first=1"),"ダッシュボードを開く",()=>Open(receiver.Origin+"/"));
                return;
            }
            bool complete=await Task.Run(()=>InstallReceiver(receiver,auto,false,
                (title,step)=>window.Dispatcher.Invoke(()=>Progress(title,step)),
                action=>window.Dispatcher.Invoke(action)));
            if(!complete){NetworkProblem(receiver.Address());return;}
            Done(receiver.PcOnly);
        }catch(Exception ex){Problem(ex);}
        finally{Lock(false);}
    }
    void Run(){
        next.Click+=(s,e)=>((Action)next.Tag)();
        other.Click+=(s,e)=>((Action)other.Tag)();
        Step(0);
        if(receiver.Ready){
            Text("Kicker","ダッシュボード");
            Content("受信機に接続しています","ネットワークの準備ができるまでお待ちください。","前回の測定履歴を読み込みます","子機に残っている未送信の記録は、再接続後に順次反映されます。");
        }else Content("このPCを確認しています","Windowsの設定を確認しています。","子機は後から追加できます","USBの接続は不要です。");
        var app=Application.Current;
        app.MainWindow=window;
        window.Loaded+=(s,e)=>Check();
        if(automatic){window.ShowInTaskbar=false;window.WindowState=WindowState.Minimized;}
        app.Run(window);
    }

    [STAThread]
    static int Main(string[] args){
        ServicePointManager.SecurityProtocol=SecurityProtocolType.Tls12;
        bool cli=false;
        try{
#if !SETUP_TEST && !UNINSTALL
            cli=args.Length!=0 && !(args.Length==1 &&
                new[]{"--auto","--repair",Receiver.DashboardArg,Receiver.ConnectArg}.Contains(args[0]));
            if(cli)AttachTerminal();
#endif
            if(!cli)new Application();
#if SETUP_TEST
            if(args.Length!=1 || (args[0]!="--auto" && args[0]!=Receiver.DashboardArg))return Smoke.Run(args);
            var parent=Smoke.ManagerParent();
            var receiver=new Receiver(parent);
            if(!receiver.Ready || receiver.Address()!="127.0.0.1")return 2;
            string mutexName=@"Local\TANOKAMI.Test."+Path.GetFileName(parent);
#else
            var parent=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"TANOKAMI");
            var receiver=new Receiver(parent);
            string mutexName=@"Local\TANOKAMI.WindowsSetup";
#endif
            bool dashboard=args.Length==1 && args[0]==Receiver.DashboardArg;
            using(var guard=new Mutex(false,mutexName)){
                // A click immediately after sign-in can race the hidden --auto launcher.
                bool owns;
                try{owns=guard.WaitOne(dashboard || args.Contains("--repair") ? 60000 : 0);}
                catch(AbandonedMutexException){owns=true;}
                if(!owns){
                    if(cli)throw new SetupIssue("別のセットアップが進行中です。");
                    if(args.Length==1 && args[0]=="--auto")return 0;
                    MessageBox.Show("開いているTANOKAMIの設定画面を閉じてから、もう一度お試しください。","TANOKAMI");
                    return 0;
                }
                try{
                    if(cli)return InstallCli(receiver,args);
                    using(receiver.InstallLock()){
#if FIELD_TEST
                    receiver.CheckFieldInstall();
#endif
                    receiver.CleanupUpdate();
#if UNINSTALL
                    if(receiver.Updating)throw new SetupIssue("先に更新用のセットアップを開いて修復してください。");
                    new Setup(receiver,false).RunUninstaller();
#else
                    if(receiver.DispatchRecovery())return 0;
                    new Setup(receiver,args.Length==1 && args[0]=="--auto" && receiver.Ready,args.Length==1 && args[0]==Receiver.ConnectArg).Run();
#endif
                    }
                }finally{guard.ReleaseMutex();}
            }
            return 0;
        }catch(SetupIssue ex){
            if(cli){Console.Error.WriteLine(ex.Message);return 1;}
#if SETUP_TEST
            Console.Error.WriteLine(ex.Message);
#else
            MessageBox.Show(ex.Message,"TANOKAMI");
#endif
            return 1;
        }catch{
            if(cli){Console.Error.WriteLine("処理を完了できませんでした。証明書・通信の許可と保存先を確認してください。");return 1;}
#if SETUP_TEST
            return 1;
#else
            MessageBox.Show("TANOKAMIを開始できませんでした。Windows 11 x64 の一般ユーザーで開いてください。","TANOKAMI");
            return 1;
#endif
        }
    }
#if SETUP_TEST
    internal Window Preview(int step){
        if(step==0){
            // Exercise the actual entry point. A LAN probe here would block first install.
            Check();
            if(busy || address.IsVisible || Find<FrameworkElement>("Network").Visibility!=Visibility.Collapsed ||
                !next.IsEnabled || (string)next.Content!="同意してインストール" || next.Tag==null)
                throw new Exception("fresh setup must offer install before LAN selection");
            Console.WriteLine("PASS fresh wizard offers install without LAN or USB");
        }else Welcome();
        if(step==7)Networks(new System.Collections.Generic.List<Lan>{new Lan{Label="Wi-Fi　 192.168.1.12",Ip="192.168.1.12"}});
        if(step==1)Installing(false);
        if(step==2)Done(true);
        if(step==3)NetworkProblem(null);
        if(step==4)Dependency();
        if(step==5)Existing();
        return window;
    }
#endif
}
