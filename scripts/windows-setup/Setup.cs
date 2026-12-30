using System;
using System.Collections.Generic;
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
    readonly Dictionary<FrameworkElement,Action> captions=new Dictionary<FrameworkElement,Action>();
    bool busy;
    T Find<T>(string name) where T:FrameworkElement {return (T)window.FindName(name);}
    // Only the most recent caption for each control is live. Switching languages
    // never triggers actions, resets the selected network or dismisses an error.
    void Bind(FrameworkElement target,DependencyProperty property,Caption value){
        Action refresh=()=>target.SetValue(property,value.ToString());
        captions[target]=refresh;
        refresh();
    }
    void Text(string key,Caption text){Bind(Find<TextBlock>(key),TextBlock.TextProperty,text);}
    void Title(Caption title){Bind(window,Window.TitleProperty,title);}
    void SetLanguage(bool english){
        SetupCopy.English=english;
        window.Language=XmlLanguage.GetLanguage(english?"en-US":"ja-JP");
        window.FontFamily=new FontFamily(english?"Segoe UI, Yu Gothic UI":"Yu Gothic UI, Meiryo");
        foreach(var refresh in captions.Values)refresh();
    }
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
        next=Find<Button>("Next");other=Find<Button>("Other");
        address=Find<ComboBox>("Address");startup=Find<CheckBox>("Startup");
        var ja=Find<RadioButton>("Japanese");
        var en=Find<RadioButton>("English");
        ja.Checked+=(s,e)=>SetLanguage(false);
        en.Checked+=(s,e)=>SetLanguage(true);
        (SetupCopy.English?en:ja).IsChecked=true;
#if FIELD_TEST
        Title(SetupCopy.FieldTitle.Format(Receiver.BuildNumber));
#else
        Title(SetupCopy.Title);
#endif
        Text("Step0",SetupCopy.StartStep);
        Text("Step1",SetupCopy.InstallStep);
        Text("Step2",SetupCopy.DashboardStep);
        Text("Kicker",SetupCopy.FirstRun);
        Bind(Find<Label>("NetworkLabel"),ContentControl.ContentProperty,SetupCopy.NetworkLabel);
        Text("NetworkHint",SetupCopy.NetworkHint);
        Bind(startup,ContentControl.ContentProperty,SetupCopy.AutoStart);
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
    void Actions(Caption label,Action primary,Caption secondary,Action fallback){
        Bind(next,ContentControl.ContentProperty,label);
        next.Tag=primary;
        Bind(other,ContentControl.ContentProperty,secondary);
        other.Tag=fallback;
    }
    void Content(Caption heading,Caption intro,Caption title,Caption desc){
        Text("Heading",heading); Text("Intro",intro);
        Text("NoteTitle",title);Text("Note",desc);
        Show("Network",false);Show("Startup",false);Show("Progress",false);
        Text("Feedback",SetupCopy.Empty);
    }
    void Lock(bool on){
        busy=on;
        Find<StackPanel>("Languages").IsEnabled=!on;
        next.IsEnabled=other.IsEnabled=address.IsEnabled=startup.IsEnabled=!on;
    }
    internal static string Browser(){
        foreach(var root in new[]{Environment.SpecialFolder.ProgramFilesX86,Environment.SpecialFolder.ProgramFiles}){
            foreach(var rel in new[]{@"Microsoft\Edge\Application\msedge.exe",@"Google\Chrome\Application\chrome.exe"}){
                var exe=Path.Combine(Environment.GetFolderPath(root),rel);
                if(File.Exists(exe))return exe;
            }
        }
        throw new SetupIssue(SetupCopy.BrowserMissing);
    }
    void Open(string url){
#if SETUP_TEST
        File.WriteAllText(receiver.At("opened.test"),url);
        window.Close();
#else
        try{
            Process.Start(new ProcessStartInfo(Browser(),url){UseShellExecute=true});
            window.Close();
        }catch{Text("Feedback",SetupCopy.OpenInBrowser.Format(url));}
#endif
    }
    void Link(string url){
        try{Process.Start(new ProcessStartInfo(url){UseShellExecute=true});}
        catch{Text("Feedback",SetupCopy.OpenFailed.Format(url));}
    }
    void Dependency(){
        Step(0);
        Content(SetupCopy.Dependencies,SetupCopy.RequiresShell,
            SetupCopy.GetWithWinget,SetupCopy.WingetInfo);
        Actions(File.Exists(Receiver.Shell) ? SetupCopy.UpdateShell : SetupCopy.InstallShell,GetShell,SetupCopy.CheckAgain,Check);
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
        Text("Feedback",SetupCopy.ShellProgress);
        try{
            var winget=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),@"Microsoft\WindowsApps\winget.exe");
            await Task.Run(()=>InstallShell(winget));
        }catch(System.ComponentModel.Win32Exception){}
        catch(InvalidOperationException){}
        catch(IOException){}
        finally{Lock(false);}
        if(Receiver.HasShell()){Check();return;}
        Content(SetupCopy.ShellManual,SetupCopy.ShellFailed,
            SetupCopy.MicrosoftDownload,SetupCopy.MsiInfo);
        Actions(SetupCopy.OpenMicrosoft,()=>Link("https://learn.microsoft.com/"+(SetupCopy.English?"en-us":"ja-jp")+"/powershell/scripting/install/install-powershell-on-windows"),SetupCopy.CheckAgain,Check);
    }
    void Welcome(){
        Step(0);
        Text("Kicker",SetupCopy.FirstRun);
        Content(SetupCopy.Welcome,SetupCopy.StartLocal,
            SetupCopy.LocalNotice,SetupCopy.LocalConsent);
        Show("Startup",true);
        Actions(SetupCopy.AcceptInstall,Install,SetupCopy.Close,window.Close);
    }
    void NetworkSteps(){
        Step(0);
        Text("Kicker",SetupCopy.NetworkSetup);
        Text("Step0",SetupCopy.ChooseNetworkStep);
        Text("Step1",SetupCopy.AllowLanStep);
        Text("Step2",SetupCopy.NodeStep);
    }
    void Networks(List<Lan> items){
        NetworkSteps();
        Content(SetupCopy.NetworkHeading,SetupCopy.NewAddress,
            SetupCopy.NetworkNotice,SetupCopy.NetworkConsent);
        Show("Network",true);
        address.ItemsSource=items;
        address.SelectedIndex=items.Count==1?0:-1;
        Actions(SetupCopy.AcceptLan,Install,SetupCopy.Cancel,window.Close);
    }
    void Problem(Exception ex){
        var msg=ex is SetupIssue?((SetupIssue)ex).Description:
            ex is System.ComponentModel.Win32Exception?SetupCopy.WindowsPrompt:
            ex is System.Security.Cryptography.CryptographicException?SetupCopy.CertificateIssue:
            SetupCopy.DiskIssue;
        Content(SetupCopy.SetupFailed,msg,SetupCopy.RetryHeading,SetupCopy.RetryInfo);
        Actions(SetupCopy.Retry,Check,SetupCopy.Close,window.Close);
        if(!window.IsVisible)window.Show();
    }
    void NetworkProblem(string ip){
        NetworkSteps();
        Content(SetupCopy.CheckLan,ip==null?
            SetupCopy.PrivateNetwork:
            SetupCopy.MissingIp.Format(ip),
            ip==null?SetupCopy.LocalAvailable:SetupCopy.UseLan,SetupCopy.PrivateOnly);
        Actions(SetupCopy.CheckAgain,Check,SetupCopy.NetworkSettings,()=>Link("ms-settings:network-status"));
    }
    void Existing(){
        Step(0);
        Content(SetupCopy.Existing,SetupCopy.ExistingInfo,
            SetupCopy.ExistingNotice,SetupCopy.ExistingAction);
        Actions(SetupCopy.OpenDashboard,()=>{
            try{Open(receiver.Origin+"/");}catch{Text("Feedback",SetupCopy.CheckExisting);}
        },SetupCopy.Close,window.Close);
    }
    void Progress(Caption title,int value){
        Text("NoteTitle",title);
        Find<ProgressBar>("Progress").Value=value;
    }
    void Installing(bool lan){
        Step(1);Text("Kicker",lan?SetupCopy.NetworkSetup:SetupCopy.DashboardSetup);
        Content(SetupCopy.PreparingPc,SetupCopy.KeepOpen,
            SetupCopy.PreparingReceiver,lan?SetupCopy.LanProgress:SetupCopy.LocalProgress);
        Show("Progress",true);Progress(SetupCopy.PreparingReceiver,1);
        Actions(SetupCopy.Working,null,SetupCopy.Close,null);
    }
    void Done(bool local){
        Step(2);Text("Kicker",SetupCopy.Ready);
        Content(SetupCopy.DashboardReady,SetupCopy.FirstOpen.Format(receiver.Dashboard),
            SetupCopy.AddLater,local?SetupCopy.OpenNode.Format(receiver.Connect):SetupCopy.AddNode);
        Actions(SetupCopy.OpenDashboard,()=>Open(receiver.Origin+"/"),SetupCopy.Close,window.Close);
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
                    Content(SetupCopy.Recovered,SetupCopy.Restarted,SetupCopy.HistoryKept,SetupCopy.CheckLatest);
                    Actions(SetupCopy.OpenDashboard,()=>Open(receiver.Origin+"/"),SetupCopy.Close,window.Close);
                }catch(Exception ex){UpdateProblem(ex);}
                return;
            }
            if(receiver.Existing){Existing();return;}
            if(!Receiver.HasShell()){Dependency();return;}
            if(!receiver.Installed){Welcome();return;}
            var ip=receiver.Address();
            bool local=receiver.PcOnly;
            if(!local || (connect && receiver.Ready)){
                Text("Feedback",SetupCopy.CheckingLan);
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
                Content(SetupCopy.Resume,SetupCopy.ResumeInfo,SetupCopy.ConfirmWindows,
                    local?SetupCopy.ResumeLocal:SetupCopy.ResumeLan);
                Actions(SetupCopy.AcceptResume,Install,SetupCopy.Close,window.Close);
                return;
            }
            if(receiver.External && !connect){
                try{
                    if(await Task.Run(()=>receiver.CanUpdate())){UpdatePreview();return;}
                }catch(Exception ex){UpdateProblem(ex);return;}
            }
            Text("Feedback",SetupCopy.ConnectingProgress);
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
        if(enabling && lan==null){Text("Feedback",SetupCopy.SelectLan);return;}
        Lock(true);
        bool auto=startup.IsChecked==true;
        Installing(enabling || (receiver.Installed && !receiver.PcOnly));
        try{
            if(enabling){
                Browser();
                if(!(await Task.Run(()=>Receiver.Networks())).Any(x=>x.Ip==lan.Ip)){NetworkProblem(null);return;}
                await Task.Run(()=>receiver.ConnectLan(lan.Ip));
                Step(2);
                Content(SetupCopy.NodeReady,SetupCopy.NewTab,
                    SetupCopy.UsbLater,SetupCopy.UsbItems);
                Actions(SetupCopy.SetUpNode,()=>Open(receiver.Origin+"/usb-setup.html?first=1"),SetupCopy.OpenDashboard,()=>Open(receiver.Origin+"/"));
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
            Text("Kicker",SetupCopy.Dashboard);
            Content(SetupCopy.Connecting,SetupCopy.WaitForLan,SetupCopy.LoadingHistory,SetupCopy.Backfill);
        }else Content(SetupCopy.CheckingPc,SetupCopy.CheckingWindows,SetupCopy.AddNodesLater,SetupCopy.NoUsb);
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
            receiver.LoadLanguage();
            bool dashboard=args.Length==1 && args[0]==Receiver.DashboardArg;
            using(var guard=new Mutex(false,mutexName)){
                // A click immediately after sign-in can race the hidden --auto launcher.
                bool owns;
                try{owns=guard.WaitOne(dashboard || args.Contains("--repair") ? 60000 : 0);}
                catch(AbandonedMutexException){owns=true;}
                if(!owns){
                    if(cli)throw new SetupIssue(SetupCopy.AnotherSetup);
                    if(args.Length==1 && args[0]=="--auto")return 0;
                    MessageBox.Show(SetupCopy.CloseSetup.ToString(),"TANOKAMI");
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
                    if(receiver.Updating)throw new SetupIssue(SetupCopy.RepairFirst);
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
            if(cli){Console.Error.WriteLine(SetupCopy.OperationFailed);return 1;}
#if SETUP_TEST
            return 1;
#else
            MessageBox.Show(SetupCopy.CannotStart.ToString(),"TANOKAMI");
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
                !next.IsEnabled || (string)next.Content!=SetupCopy.AcceptInstall.ToString() || next.Tag==null)
                throw new Exception("fresh setup must offer install before LAN selection");
            Console.WriteLine("PASS fresh wizard offers install without LAN or USB");
        }else Welcome();
        if(step==7)Networks(new List<Lan>{new Lan{Label="Wi-Fi　 192.168.1.12",Ip="192.168.1.12"}});
        if(step==1)Installing(false);
        if(step==2)Done(true);
        if(step==3)NetworkProblem(null);
        if(step==4)Dependency();
        if(step==5)Existing();
        return window;
    }
#endif
}
