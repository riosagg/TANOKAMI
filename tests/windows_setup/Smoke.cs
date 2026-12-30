using System;
using System.IO;
using System.Linq;
using System.Security.Cryptography.X509Certificates;
using System.Windows;
using System.Windows.Controls;
using System.Globalization;
using System.Windows.Media;
using System.Windows.Media.Imaging;
using System.Net;
using System.Diagnostics;
using System.Threading;
using System.Web.Script.Serialization;
using System.Collections.Generic;
using System.Text.RegularExpressions;

internal static class Smoke {
    internal static bool AutoRun;
    internal static bool InterruptUpdate;
    static int networkChecks;
    internal static string ManagerParent(){
        var parent=Directory.GetParent(Path.GetDirectoryName(Receiver.Self)).FullName;
        if(!Regex.IsMatch(Path.GetFileName(parent),@"^setup-test-[a-f0-9]{32}$") ||
           !String.Equals(Receiver.Self,Path.Combine(parent,"Receiver",Receiver.Manager),StringComparison.OrdinalIgnoreCase))
            throw new InvalidOperationException("not a fixture");
        AutoRun=true;
        return parent;
    }
    internal static List<Lan> FixtureNetworks(){
        if(Interlocked.Increment(ref networkChecks)==1)return new List<Lan>();
        return new List<Lan>{new Lan{Label="Fixture",Ip="127.0.0.1"}};
    }
    static string Fetch(Receiver receiver,string path){
        var cert=new X509Certificate2(receiver.At(Path.Combine(receiver.TlsDir,"server.cer")));
        var req=(HttpWebRequest)WebRequest.Create(receiver.Origin+path);
        req.Proxy=null;req.Timeout=8000;req.AllowAutoRedirect=false;
        req.ServerCertificateValidationCallback=(sender,c,chain,err)=>c!=null && cert.RawData.SequenceEqual(c.GetRawCertData()) && err==System.Net.Security.SslPolicyErrors.RemoteCertificateChainErrors;
        using(var response=req.GetResponse())
        using(var reader=new StreamReader(response.GetResponseStream()))return reader.ReadToEnd();
    }
    static void CountReadings(Receiver receiver,int count){
        dynamic health=new JavaScriptSerializer().DeserializeObject(Fetch(receiver,"/api/v1/health"));
        Assert(health["ok"] && health["devices"]==1 && health["readings"]==count,"one registered node, readings="+count);
    }
    static void Restart(Receiver receiver){
        receiver.Finish();
        var launcher=receiver.At(@"Startup\TANOKAMI 受信機.lnk");
        Assert(receiver.Ready && File.Exists(launcher) && File.Exists(receiver.At(@"Programs\TANOKAMI.lnk")),"isolated sign-in and start menu shortcuts");
        dynamic shell=Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
        dynamic shortcut=shell.CreateShortcut(launcher);
        string target=shortcut.TargetPath, arguments=shortcut.Arguments, cwd=shortcut.WorkingDirectory;
        Assert(target==receiver.At(Receiver.Manager) && arguments=="--auto" && cwd==receiver.Root,"startup target and arguments");
        var command=Receiver.Hidden(target,arguments);
        command.WorkingDirectory=cwd;
        dynamic desktop=shell.CreateShortcut(receiver.At(@"DesktopDirectory\TANOKAMI ダッシュボード.lnk"));
        Assert(desktop.TargetPath==target && desktop.Arguments=="--dashboard" && desktop.WorkingDirectory==cwd,"desktop launcher targets the installed manager");
        var click=Receiver.Hidden((string)desktop.TargetPath,(string)desktop.Arguments);
        click.WorkingDirectory=cwd;
        var opened=receiver.At("opened.test");
        var pidFile=receiver.At("smoke.pid");
        try{
            for(int i=0;i<2;i++){
                using(var manager=Process.Start(i==0?command:click)){
                    if(!manager.WaitForExit(35000)){manager.Kill();throw new Exception("sign-in timed out");}
                    Assert(manager.ExitCode==0 && (i==0?!File.Exists(opened):File.ReadAllText(opened)==receiver.Origin+"/"),
                        i==0?"automatic launch stays in background":"desktop opens dashboard after sign-in");
                }
                bool empty;
                Assert(receiver.Healthy(out empty) && !empty,"receiver ready for dashboard");
                CountReadings(receiver,1);
                if(i==0)File.Copy(pidFile,receiver.At("first.pid"));
                else Assert(File.ReadAllText(pidFile)==File.ReadAllText(receiver.At("first.pid")),"reopen reuses running receiver");
            }
            var send=Receiver.Hidden(Receiver.Shell,"-NoProfile -NonInteractive -File \""+Path.GetFullPath(@"tests\windows_setup\usb_dashboard.ps1")+"\"");
            send.WorkingDirectory=receiver.Root;
            send.RedirectStandardInput=send.RedirectStandardOutput=send.RedirectStandardError=true;
            using(var node=Process.Start(send)){
                node.BeginErrorReadLine();
                node.StandardInput.WriteLine("{\"Action\":\"restart\"}");
                node.StandardInput.Close();
                if(!node.WaitForExit(20000)){node.Kill();throw new Exception("fixture node timed out");}
                Assert(node.ExitCode==0 && node.StandardOutput.ReadToEnd().Trim()=="done","original node can send without pairing again");
            }
            CountReadings(receiver,4);
            var history=Fetch(receiver,"/api/v1/history.csv?hours=24");
            Assert(history.Contains(",23.4,") && history.Contains(",24.7,") && history.Contains(",22.1,") &&
                history.Contains(",23.1,"),"live and replayed history retained exactly once");
            Assert(Fetch(receiver,"/api/v1/data.js").Contains("\"moist\":24.7"),"late batch keeps the latest measurement");
            receiver.StopReceiver();
            File.Delete(opened);
            using(var manager=Process.Start(click)){
                if(!manager.WaitForExit(35000)){manager.Kill();throw new Exception("desktop timed out");}
                Assert(manager.ExitCode==0 && File.ReadAllText(opened)==receiver.Origin+"/","desktop starts a stopped receiver and opens dashboard");
            }
            CountReadings(receiver,4);
            File.Delete(opened);
            using(var login=Process.Start(command)){
                // Start the desktop launcher while sign-in is waiting for the LAN.
                string guard=@"Local\TANOKAMI.Test."+Directory.GetParent(receiver.Root).Name;
                Mutex active;
                for(int i=0;i<100;i++){
                    if(Mutex.TryOpenExisting(guard,out active)){active.Dispose();break;}
                    Thread.Sleep(50);
                }
                using(var manual=Process.Start(click)){
                    if(!login.WaitForExit(30000) || !manual.WaitForExit(30000)){
                        if(!login.HasExited)login.Kill();
                        if(!manual.HasExited)manual.Kill();
                        throw new Exception("concurrent launch timed out");
                    }
                    Assert(login.ExitCode==0 && manual.ExitCode==0 && File.ReadAllText(opened)==receiver.Origin+"/",
                        "desktop click during automatic startup opens dashboard");
                }
            }
        }finally{
            if(File.Exists(pidFile)){
                using(var p=Process.GetProcessById(Int32.Parse(File.ReadAllText(pidFile)))){
                    if(!String.Equals(p.MainModule.FileName,receiver.At("tanokami.exe"),StringComparison.OrdinalIgnoreCase))
                        throw new Exception("unexpected fixture process");
                    p.Kill();p.WaitForExit();
                }
            }
        }
    }
    static void Assert(bool ok,string desc){
        if(!ok)throw new Exception(desc);
        Console.WriteLine("PASS "+desc);
    }
    static void CheckRemoval(Receiver r,string folder){
        var test=new Receiver(Path.Combine(folder,"manual"));
        Directory.CreateDirectory(test.Root);
        File.WriteAllText(test.At("tanokami.exe"),"outside installer");
        bool blocked=false;
        try{test.Uninstall();}catch(SetupIssue){blocked=true;}
        Assert(blocked && File.Exists(test.At("tanokami.exe")),"manual receiver protected");
        var original=File.ReadAllText(r.At(Receiver.Marker));
        File.WriteAllText(r.At(Receiver.Marker),"{\"startup\":true,\"thumbprint\":\"wrong\"}");
        blocked=false;
        try{r.Uninstall();}catch(InvalidDataException){blocked=true;}
        Assert(blocked && r.Ready,"mismatched certificate blocked before removal");
        File.WriteAllText(r.At(Receiver.Marker),original);
        var rule=r.FirewallArgs(r.Address(),true);
        Assert(rule.Contains("delete rule") && rule.Contains("localport="+Receiver.Port+" localip=127.0.0.1") &&
            rule.Contains("remoteip=LocalSubnet profile=private program=\""+r.At("tanokami.exe")+"\""),"only this receiver firewall rule");
        var tool=Path.Combine(folder,"TANOKAMI-Uninstall-x64.exe");
        Assert(File.ReadAllText(r.At("registered.test"))=="\""+tool+"\"","registered per-user uninstaller");
        var modified=r.At("README.txt");
        File.WriteAllText(modified,"personal notes");
        File.WriteAllText(r.At("cancel.test"),"1");
        blocked=false;
        try{r.Uninstall();}catch(SetupIssue){blocked=true;}
        Assert(blocked && r.Ready && File.Exists(r.At("registered.test")),"interrupted cleanup can be retried");
        File.Delete(r.At("cancel.test"));
        dynamic shell=Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
        dynamic link=shell.CreateShortcut(r.At(@"Programs\TANOKAMI.lnk"));
        link.TargetPath=Receiver.Self;
        link.Save();
        var db=r.At(@"data\tanokami.db");
        Assert(File.Exists(db),"database exists before uninstall");
        var bytes=File.ReadAllBytes(db);
        var settings=File.ReadAllBytes(r.At("device-hashes.json"));
        var ui=new Setup(r,false);
        var preview=ui.RemovalPreview();
        Render(preview,folder,6);
        Assert((string)((Button)preview.FindName("Next")).Content=="アンインストール","removal language restored");
        Assert(File.Exists(db) && r.Ready,"preview does not modify installation");
        string saved;
        using(var p=Process.Start(r.Command())){
            try{
                bool empty=true;
                for(int i=0;i<25 && !r.Healthy(out empty);i++)Thread.Sleep(300);
                Assert(!empty,"fixture running before uninstall");
                saved=r.Uninstall();
                Assert(p.HasExited && p.ExitCode==0,"receiver finished gracefully");
            }finally{if(!p.HasExited){p.Kill();p.WaitForExit();}}
        }
        ui.RemovalDone(saved);
        Render(preview,folder,8);
        Assert(!File.Exists(Path.Combine(saved,@"Programs\TANOKAMI 子機の接続設定.lnk")) &&
            !File.Exists(Path.Combine(saved,@"pc\tls\trusted.test")) && !File.Exists(Path.Combine(saved,@"tls\trusted.test")),"both scopes removed");
        Assert(!r.CleanupIncomplete && !Directory.Exists(r.Root) && !File.Exists(tool) &&
            !File.Exists(Path.Combine(saved,"registered.test")) && !File.Exists(Path.Combine(saved,"tanokami.exe")) &&
            !File.Exists(Path.Combine(saved,Receiver.Manager)) && !File.Exists(Path.Combine(saved,@"Startup\TANOKAMI 受信機.lnk")) &&
            !File.Exists(Path.Combine(saved,@"DesktopDirectory\TANOKAMI ダッシュボード.lnk")),"program and shortcuts removed");
        Assert(File.Exists(Path.Combine(saved,@"Programs\TANOKAMI.lnk")) &&
            File.ReadAllText(Path.Combine(saved,"README.txt"))=="personal notes","foreign shortcut and edited file kept");
        Assert(File.ReadAllBytes(Path.Combine(saved,@"data\tanokami.db")).SequenceEqual(bytes) &&
            File.ReadAllBytes(Path.Combine(saved,"device-hashes.json")).SequenceEqual(settings) &&
            File.Exists(Path.Combine(saved,"admin.dpapi")),"database and pairing retained");
        r.Prepare(false);
        Assert(r.Installed && !File.Exists(r.At(@"data\tanokami.db")) && File.Exists(Path.Combine(saved,@"data\tanokami.db")),"fresh reinstall leaves saved history untouched");
        r.Trust(r.TlsDir);
        r.Finish();
        var localSaved=r.Uninstall();
        Assert(!File.Exists(Path.Combine(localSaved,@"pc\tls\trusted.test")) && !Directory.Exists(r.Root),"uninstall before adding any nodes");
    }
    static void Render(Window view,string folder,int i){
        var action=(Button)view.FindName("Next");
        var handler=action.Tag;
        var original=SetupCopy.English;
        foreach(bool en in new[]{false,true}){
            ((RadioButton)view.FindName(en?"English":"Japanese")).IsChecked=true;
            Assert(SetupCopy.English==en && action.Tag==handler,"language changes only captions");
            var heading=((TextBlock)view.FindName("Heading")).Text;
            Assert(heading.Length>0 && Regex.IsMatch(heading,"[ぁ-んァ-ヶ一-龥]")!=en,"localized heading "+i);
            var output=Path.Combine(folder,(en?"screen-en-":"screen-")+i+".png");
            Draw(view,output);
        }
        ((RadioButton)view.FindName(original?"English":"Japanese")).IsChecked=true;
    }
    static void Draw(Window view,string file){
        var root=(FrameworkElement)view.Content;
        var size=new Size(858,550);
        root.Measure(size);root.Arrange(new Rect(size));root.UpdateLayout();
        var bitmap=new RenderTargetBitmap(1287,825,144,144,PixelFormats.Pbgra32);
        bitmap.Render(root);
        var png=new PngBitmapEncoder();
        png.Frames.Add(BitmapFrame.Create(bitmap));
        using(var output=File.Create(file))png.Save(output);
    }
    static void LanguageChoices(Receiver receiver){
        Assert(!SetupCopy.DefaultEnglish(new CultureInfo("ja-JP")) &&
            SetupCopy.DefaultEnglish(new CultureInfo("en-GB")) && SetupCopy.DefaultEnglish(new CultureInfo("fr-FR")),
            "Windows UI language defaults");
        foreach(var field in typeof(SetupCopy).GetFields(System.Reflection.BindingFlags.Static|System.Reflection.BindingFlags.NonPublic)){
            if(field.FieldType!=typeof(Caption) || field.Name=="Empty")continue;
            var label=(Caption)field.GetValue(null);
            if(label.In(false).Length==0 || label.In(true).Length==0 || Regex.IsMatch(label.In(true),"[ぁ-んァ-ヶ一-龥]"))
                throw new Exception("Missing translation: "+field.Name);
        }
        var ui=new Setup(receiver,false);
        var view=ui.Preview(0);
        var startup=(CheckBox)view.FindName("Startup");
        startup.IsChecked=false;
        ((RadioButton)view.FindName("English")).IsChecked=true;
        Assert(!startup.IsChecked.Value && (string)((Button)view.FindName("Next")).Content=="Agree and install" &&
            ((TextBlock)view.FindName("Note")).Text.Contains("other apps"),"English consent and startup");
        ui.Preview(7);
        var address=(ComboBox)view.FindName("Address");
        var chosen=address.SelectedItem;
        ((RadioButton)view.FindName("Japanese")).IsChecked=true;
        Assert(chosen!=null && address.SelectedItem==chosen && !receiver.Installed &&
            (string)((Button)view.FindName("Next")).Content=="同意して受信を有効にする","preserve LAN selection before consent");
        var error=SetupCopy.RolledBack.Format(SetupCopy.FileConflict.Format("sample.txt"));
        Assert(error.In(true).Contains("sample.txt") && error.In(true).Contains("previous version") &&
            error.In(false).Contains("前の版"),"localized update error with file name");
        Console.WriteLine("PASS setup language switching, consent and retained choices");
    }
    static void BrowserTest(Receiver receiver,string folder,bool local){
        var script=Path.GetFullPath(@"tests\windows_setup\first.cjs");
        var test=Receiver.Hidden("node.exe","\""+script+"\" \""+folder+"\""+(local?" local":""));
        test.RedirectStandardError=test.RedirectStandardOutput=true;
        test.EnvironmentVariables["TEMP"]=test.EnvironmentVariables["TMP"]=folder;
        using(var run=Process.Start(test)){
            var stdout=run.StandardOutput.ReadToEndAsync();
            var errors=run.StandardError.ReadToEndAsync();
            if(!run.WaitForExit(115000)){run.Kill();throw new Exception("browser test timed out");}
            Console.WriteLine(stdout.Result+errors.Result);
            Assert(run.ExitCode==0,"fresh browser walkthrough");
            if(!local)Assert(receiver.Command().EnvironmentVariables["TANOKAMI_DEVICE_KEY_HASHES"]!="{}","device registration persists");
        }
    }
    static void TestLocal(Receiver r,string folder){
        r.Trust(r.TlsDir);
        r.Finish();
        var before=File.ReadAllBytes(r.At("admin.dpapi"));
        dynamic shell=Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
        dynamic link=shell.CreateShortcut(r.At(@"Programs\TANOKAMI 子機の接続設定.lnk"));
        Assert(link.TargetPath==r.At(Receiver.Manager) && link.Arguments==Receiver.ConnectArg,"deferred LAN settings shortcut");
        try{
            using(var manager=Process.Start(Receiver.Hidden(r.At(Receiver.Manager),Receiver.DashboardArg))){
                if(!manager.WaitForExit(25000)){manager.Kill();throw new Exception("empty launch timeout");}
                Assert(manager.ExitCode==0 && File.ReadAllText(r.At("opened.test"))==r.Origin+"/","zero nodes open dashboard, not USB");
            }
            Assert(r.PcOnly && r.Address()==Receiver.Loopback && !File.Exists(r.At("lan.enabled")) &&
                r.Command().Arguments.StartsWith("-addr 127.0.0.1:"),"loopback only without firewall");
            BrowserTest(r,folder,true);
            bool blocked=false;
            try{r.ConnectLan("8.8.8.8");}catch(InvalidDataException){blocked=true;}
            Assert(blocked && r.PcOnly,"public interface rejected");
            AutoRun=true;
            try{
                try{r.ConnectLan(Receiver.Loopback);}catch(SetupIssue){}
                bool empty;
                Assert(r.PcOnly && !File.Exists(r.At("lan.enabled")) && r.Healthy(out empty) && empty,"network loss leaves dashboard running");
                r.ConnectLan(Receiver.Loopback);
                Assert(!r.PcOnly && File.Exists(r.At("lan.enabled")) && r.Healthy(out empty) && empty &&
                    before.SequenceEqual(File.ReadAllBytes(r.At("admin.dpapi"))),"switch to private receiver without resetting user");
            }finally{AutoRun=false;}
        }finally{r.StopReceiver();}
        File.Delete(r.At("opened.test"));
    }
    static void TestCleanup(Receiver r){
        var id=Guid.NewGuid().ToString("N");
        var stage=Directory.CreateDirectory(r.At(".prepare-"+id)).FullName;
        File.WriteAllText(Path.Combine(stage,".tanokami-work"),id);
        var db=Path.Combine(Directory.CreateDirectory(Path.Combine(stage,@"new\data")).FullName,"tanokami.db");
        File.WriteAllText(db,"fixture");
        var unrelated=Directory.CreateDirectory(r.At(".prepare-"+Guid.NewGuid().ToString("N"))).FullName;
        File.WriteAllText(Path.Combine(unrelated,"source"),"keep");
        var other=Guid.NewGuid().ToString("N");
        var retired=Directory.CreateDirectory(r.At(".retired-"+other)).FullName;
        File.WriteAllText(Path.Combine(retired,".tanokami-work"),other);
        File.WriteAllText(Path.Combine(retired,"personal.txt"),"keep");
        File.WriteAllText(Path.Combine(retired,"database"),"old");
        using(File.Open(db,FileMode.Open,FileAccess.Read,FileShare.None)){
            r.CleanupUpdate();
            Assert(File.Exists(db) && File.Exists(Path.Combine(stage,".tanokami-work")),"locked staging copy kept for retry");
        }
        r.CleanupUpdate();
        Assert(!Directory.Exists(stage) && !File.Exists(Path.Combine(retired,"database")) &&
            File.Exists(Path.Combine(retired,"personal.txt")) && File.Exists(Path.Combine(unrelated,"source")),"retry cleanup preserves unowned data");
    }
    static void TestUpdate(Receiver r,string folder,string legacy,int count){
        var raw=File.ReadAllBytes(legacy);
        var spec=System.Text.Encoding.UTF8.GetString(Receiver.Resource("previous.txt")).Split('\n')[0].Trim().Split('|');
        using(var sha=System.Security.Cryptography.SHA256.Create())
            Assert(BitConverter.ToString(sha.ComputeHash(raw)).Replace("-","")==spec[1],"verified earlier installer");
        var old=System.Reflection.Assembly.Load(raw);
        using(var zip=new System.IO.Compression.ZipArchive(old.GetManifestResourceStream("receiver.zip"),System.IO.Compression.ZipArchiveMode.Read)){
            foreach(var entry in zip.Entries){
                var dest=Path.GetFullPath(r.At(entry.FullName));
                if(!dest.StartsWith(r.Root+Path.DirectorySeparatorChar,StringComparison.OrdinalIgnoreCase))throw new InvalidDataException();
                using(var input=entry.Open())using(var output=File.Create(dest))input.CopyTo(output);
            }
        }
        using(var input=old.GetManifestResourceStream("uninstall.exe"))
        using(var output=File.Create(Path.Combine(folder,"TANOKAMI-Uninstall-x64.exe")))input.CopyTo(output);
        File.WriteAllText(r.At("uninstall.sha256"),spec[2]);
        File.WriteAllBytes(r.At(Receiver.Manager),raw);
        var key=File.ReadAllBytes(r.At("admin.dpapi"));
        var pairs=File.ReadAllBytes(r.At("device-hashes.json"));
        var cert=File.ReadAllBytes(r.At(Path.Combine(r.TlsDir,"server.cer")));
        var config=File.ReadAllBytes(r.At("receiver.json"));
        var db=r.At(@"data\tanokami.db");
        Action<Caption,int> silent=(title,step)=>{};
        try{
            var radioKit=r.At("radio-source.zip");
            if(Receiver.OldBuild==1){
                // This fixture starts with all additions already present.
                foreach(var name in Receiver.BuildOneAdditions){
                    bool rejected=false;
                    try{r.CanUpdate();}catch(SetupIssue){rejected=true;}
                    Assert(rejected && File.Exists(r.At(name)),"existing path protected: "+name);
                    File.Delete(r.At(name));
                }
            }
            Assert(r.CanUpdate(),"recognized previous file set");
            r.Launch();
            bool blocked=false;
            bool empty;
            if(Receiver.OldBuild==1){
                try{r.Update(silent);}catch(SetupIssue){blocked=true;}
                Assert(blocked && r.Healthy(out empty),"legacy in use stays online");
            }else{
                using(File.OpenRead(r.At(Receiver.Marker))){
                    try{r.Update(silent);}catch(SetupIssue){blocked=true;}
                }
                Assert(blocked && r.Healthy(out empty),"busy lease keeps the receiver online");
            }
            r.StopReceiver();
            var before=File.ReadAllBytes(db);
            var readme=r.At("README.txt");
            var original=File.ReadAllBytes(readme);
            File.AppendAllText(readme,"modified");
            blocked=false;
            try{r.CanUpdate();}catch(SetupIssue){blocked=true;}
            Assert(blocked,"modified payload rejected");
            File.WriteAllBytes(readme,original);
            blocked=false;
            if(count==0){
                using(var child=Process.Start(Receiver.Hidden(Receiver.Self,"\""+folder+"\" --interrupt-update"))){
                    if(!child.WaitForExit(90000)){child.Kill();throw new Exception("interrupt fixture timeout");}
                    Assert(child.ExitCode==73 && r.Updating,"interrupted during file replacement");
                }
                Assert(Setup.InstallCli(new Receiver(folder),new[]{"recover"})==0,"CLI recovery after interruption");
                blocked=true;
            }else{
                try{r.Update((title,step)=>{if(step==4)throw new IOException("test failure");});}
                catch(SetupIssue){blocked=true;}
            }
            Assert(blocked && !r.Updating && r.CanUpdate() && r.Healthy(out empty),"rollback after file replacement");
            r.StopReceiver();
            foreach(var name in Receiver.BuildOneAdditions)
                Assert(File.Exists(r.At(name))==(Receiver.OldBuild!=1),"restored inventory: "+name);
            Assert(before.SequenceEqual(File.ReadAllBytes(db)),"original sqlite database restored");
            if(Receiver.OldBuild>1)r.Launch();
            Assert(Setup.InstallCli(r,new[]{"upgrade"})==0,"CLI upgrade");
            if(Receiver.OldBuild>1)Assert(r.Healthy(out empty),"idle receiver updated without manual stop");
            Assert(!r.CanUpdate() && r.Healthy(out empty) && empty==(count==0),"update successful, repeat is a no-op");
            Assert(File.Exists(radioKit),"radio source kit installed");
            if(count>0)CountReadings(r,count);
            Assert(key.SequenceEqual(File.ReadAllBytes(r.At("admin.dpapi"))) && pairs.SequenceEqual(File.ReadAllBytes(r.At("device-hashes.json"))) &&
                cert.SequenceEqual(File.ReadAllBytes(r.At(Path.Combine(r.TlsDir,"server.cer")))) && config.SequenceEqual(File.ReadAllBytes(r.At("receiver.json"))),"credentials, scope and pairing retained");
        }finally{r.StopReceiver();}
    }
    static void TestCli(string folder){
        var r=new Receiver(Path.Combine(folder,"cli"));
        Assert(Setup.InstallCli(r,new[]{"--silent"})==2 &&
               Setup.InstallCli(r,new[]{"--install","--accept-local-ca","--unknown"})==2,"CLI requires consent and known flags");
        Assert(Setup.InstallCli(r,new[]{"--check"})==0 && !Directory.Exists(r.Root),"CLI preflight makes no installation");
        try{
            Assert(Setup.InstallCli(r,new[]{"--silent","--accept-local-ca","--no-startup"})==0,"CLI fresh install");
            bool empty;
            Assert(r.Ready && r.PcOnly && r.Healthy(out empty) && empty &&
                !File.Exists(r.At(@"Startup\TANOKAMI Receiver.lnk")) &&
                File.Exists(r.At(@"DesktopDirectory\TANOKAMI Dashboard.lnk")) &&
                File.Exists(r.At(@"Programs\TANOKAMI Node Setup.lnk")),"English shortcuts and optional startup");
            SetupCopy.English=false;
            var reopened=new Receiver(Path.GetDirectoryName(r.Root));
            reopened.LoadLanguage();
            Assert(SetupCopy.English && reopened.Connect=="TANOKAMI Node Setup","English retained across launches");
            var completion=new Setup(reopened,false).Preview(2);
            Assert(((TextBlock)completion.FindName("Intro")).Text.Contains("TANOKAMI Dashboard") &&
                ((TextBlock)completion.FindName("Note")).Text.Contains("TANOKAMI Node Setup"),"completion refers to actual shortcuts");
            byte[] key=File.ReadAllBytes(r.At("admin.dpapi"));
            bool blocked=false;
            try{Setup.InstallCli(r,new[]{"--install","--accept-local-ca"});}catch(SetupIssue){blocked=true;}
            Assert(blocked && key.SequenceEqual(File.ReadAllBytes(r.At("admin.dpapi"))),"CLI protects existing installation");
            Assert(Setup.InstallCli(r,new[]{"status"})==0 &&
                   Setup.InstallCli(r,new[]{"lan"})==2 &&
                   Setup.InstallCli(r,new[]{"lan","8.8.8.8","--accept-local-ca"})==2 &&
                   Setup.InstallCli(r,new[]{"uninstall","--no-startup"})==2,"CLI rejects unsafe options");
            File.Delete(r.At("setup.complete"));
            Assert(Setup.InstallCli(r,new[]{"resume","--accept-local-ca"})==0 && r.Ready,"CLI resume with existing keys");
            AutoRun=true;
            try{
                networkChecks=1;
                Assert(Setup.InstallCli(r,new[]{"networks"})==0,"CLI list networks");
                Assert(Setup.InstallCli(r,new[]{"lan",Receiver.Loopback,"--accept-local-ca"})==0 &&
                       !r.PcOnly && File.Exists(r.At("lan.enabled")),"CLI LAN via fixture");
                var ca=File.ReadAllBytes(r.At(@"tls\authority.cer"));
                Assert(Setup.InstallCli(r,new[]{"--pc-only"})==0 && r.PcOnly &&
                       !File.Exists(r.At("lan.enabled")) && !File.Exists(r.At(@"tls\trusted.test")),"CLI PC only");
                Assert(Setup.InstallCli(r,new[]{"--lan","--accept-local-ca"})==0 &&
                       ca.SequenceEqual(File.ReadAllBytes(r.At(@"tls\authority.cer"))) &&
                       key.SequenceEqual(File.ReadAllBytes(r.At("admin.dpapi"))),"CLI retains LAN certificate and keys");
                SetupCopy.English=false;
                Assert(Setup.InstallCli(r,new[]{"uninstall"})==0 && !Directory.Exists(r.Root) &&
                    Directory.GetDirectories(Path.GetDirectoryName(r.Root),"Saved-*").Any(d=>File.Exists(Path.Combine(d,@"data\tanokami.db")) &&
                    !File.Exists(Path.Combine(d,@"Programs\TANOKAMI Node Setup.lnk")) &&
                    !File.Exists(Path.Combine(d,@"DesktopDirectory\TANOKAMI Dashboard.lnk"))),"CLI uninstall retains data and removes English links");
            }finally{AutoRun=false;networkChecks=0;}
        }finally{if(r.Installed)r.StopReceiver();}
    }
    public static int Run(string[] args){
        try{
            var folder=args[0];
            if(!Regex.IsMatch(Path.GetFileName(folder),@"^setup-test-[a-f0-9]{32}$"))throw new Exception("not a test directory");
            var receiver=new Receiver(folder);
            if(args.Length==2 && args[1]=="--interrupt-update"){
                InterruptUpdate=true;
                receiver.Update((title,step)=>{});
                return 1;
            }
            SetupCopy.English=false;
            LanguageChoices(receiver);
            Render(new Setup(receiver,false).UpdatePreview(),folder,9);
            for(int i=0;i<8;i++){
                if(i==6)continue;
                var view=new Setup(receiver,false).Preview(i);
                Render(view,folder,i);
            }
            Assert(!Receiver.ShellVersionSupported(7,4) && !Receiver.ShellVersionSupported(7,5),"reject PowerShell 7.4 and 7.5");
            Assert(Receiver.ShellVersionSupported(7,6) && Receiver.ShellVersionSupported(7,7),"accept PowerShell 7.6 and later");
            Assert(Receiver.HasShell(),"PowerShell 7.6+ available");
            SetupCopy.English=true;
            TestCli(folder);
            SetupCopy.English=false;
            var list="PowerShell [Microsoft.PowerShell]\r\n7.7.1.0\r\n7.6.9.0\r\n7.6.11.0\r\n7.6.12-preview.1\r\n7.6.0.0";
            var install=Setup.ShellInstallArgs(list,false);
            Assert(install.StartsWith("install ") && install.Contains("--version 7.6.11.0 --installer-type wix --scope machine"),"latest 7.6 machine MSI");
            Assert(Setup.ShellInstallArgs(list,true).StartsWith("upgrade "),"upgrade older MSI");
            Assert(Setup.ShellInstallArgs("7.7.0\n7.5.9",false)==null,"manual setup without LTS MSI");
            Assert(!Receiver.LocalIP(IPAddress.Parse("8.8.8.8")) && Receiver.LocalIP(IPAddress.Parse("172.16.1.1")) && !Receiver.LocalIP(IPAddress.Parse("172.32.1.1")),"private range");
            Console.WriteLine("Private networks: "+Receiver.Networks().Count);
            receiver.Prepare(true);
            Assert(receiver.Installed && !receiver.Ready,"prepared without OS integration");
            bool blocked=false;
            try{receiver.Prepare(false);}catch(SetupIssue){blocked=true;}
            Assert(blocked,"existing install protected");
            if(args.Length==2){
                receiver.Trust(receiver.TlsDir);
                receiver.Finish();
                TestCleanup(receiver);
                receiver.Launch();
                receiver.StopReceiver();
                TestUpdate(receiver,folder,args[1],0);
            }
            TestLocal(receiver,folder);
            var rule=receiver.FirewallArgs(receiver.Address());
            Assert(rule.Contains("localport="+Receiver.Port) && rule.Contains("remoteip=LocalSubnet profile=private program="),"scoped firewall");
            var ca=new X509Certificate2(receiver.At(@"tls\authority.cer"));
            var cert=new X509Certificate2(receiver.At(Path.Combine(receiver.TlsDir,"server.cer")));
            Assert(!ca.HasPrivateKey && ca.Subject==cert.Issuer && File.ReadAllBytes(receiver.At(@"tls\receiver-ca.pem")).Length<2048,"public CA and USB size");
            using(var chain=new X509Chain()){
                chain.ChainPolicy.ExtraStore.Add(ca);
                chain.ChainPolicy.RevocationMode=X509RevocationMode.NoCheck;
                chain.ChainPolicy.VerificationFlags=X509VerificationFlags.AllowUnknownCertificateAuthority;
                Assert(chain.Build(cert) && chain.ChainElements.Count==2 && chain.ChainElements[1].Certificate.Equals(ca),"isolated certificate chain");
            }
            var start=receiver.Command();
            Assert(!start.Arguments.Contains(start.EnvironmentVariables["TANOKAMI_ADMIN_KEY"]) && start.EnvironmentVariables["TANOKAMI_DEVICE_KEY_HASHES"]=="{}","no key in command line, empty registry");
            using(var p=Process.Start(start)){
                try{
                    if(p.WaitForExit(2200))throw new Exception("early exit");
                    foreach(var path in new[]{"api/v1/health","usb-setup.html?first=1","sensor-setup.html","xiao-wifi.js"}){
                        var response=Fetch(receiver,"/"+path);
                        if(path.Contains("health")){
                            dynamic result=new JavaScriptSerializer().DeserializeObject(response);
                            Assert(result["ok"] && result["devices"]==0 && result["readings"]==0,"fresh database, no demo nodes");
                        }else Assert(response.Length>0,path);
                    }
                    BrowserTest(receiver,folder,false);
                }finally{if(!p.HasExited){p.Kill();p.WaitForExit();}}
            }
            if(args.Length==2)TestUpdate(receiver,folder,args[1],1);
            Restart(receiver);
            CheckRemoval(receiver,folder);
            return 0;
        }catch(Exception ex){Console.Error.WriteLine(ex.ToString());return 1;}
    }
}
