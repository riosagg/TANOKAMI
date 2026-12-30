using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.IO.Compression;
using System.Linq;
using System.Net;
using System.Net.NetworkInformation;
using System.Net.Sockets;
using System.Reflection;
using System.Security.AccessControl;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;
using System.Security.Principal;
using System.Text;
using System.Threading;
using System.Web.Script.Serialization;

internal class SetupIssue : Exception {
    internal readonly Caption Description;
    internal SetupIssue(Caption message) : base(message.ToString()) {Description=message;}
}

internal class Lan {
    public string Label {get;set;}
    public string Ip {get;set;}
}

internal sealed partial class Receiver {
#if SETUP_TEST
    internal const int Port = 18169;
#else
    internal const int Port = 8443;
#endif
    internal const string Manager = "TANOKAMI-Desktop.exe";
    // Shortcut names follow the installation, even if the current dialog switches language.
    bool installedEnglish;
    internal string Dashboard {get{return SetupCopy.DashboardName.In(installedEnglish);}}
    internal const string DashboardArg = "--dashboard";
    internal string Connect {get{return SetupCopy.NodeName.In(installedEnglish);}}
    string ReceiverName {get{return SetupCopy.ReceiverName.In(installedEnglish);}}
    internal const string ConnectArg = "--connect";
    internal const string Loopback = "127.0.0.1";
    internal const string Marker = "setup-v1.json";
    internal static readonly string Self = Assembly.GetExecutingAssembly().Location;
    internal static readonly string Shell = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), @"PowerShell\7\pwsh.exe");
    internal readonly string Root;
    internal string At(string leaf) { return Path.Combine(Root,leaf); }
    internal bool Installed { get { return File.Exists(At(Marker)); } }
    internal bool Existing { get { return Directory.Exists(Root) && !Installed; } }
    internal bool Ready { get { return Installed && File.Exists(At("setup.complete")); } }

    internal Receiver(string parent) { Root=Path.Combine(parent,"Receiver"); }

    internal void LoadLanguage(){
        if(!Installed)return;
        try{
            NoLink(Parent);NoLink(Root);NoLink(At(Marker));
            // Older installers always created Japanese shortcuts. A language
            // value can only select a built-in name, never supply a file path.
            object stored;
            var meta=Parse(File.ReadAllText(At(Marker)));
            if(meta==null || !meta.TryGetValue("language",out stored))return;
            if(Equals(stored,"ja") || Equals(stored,"en")){
                installedEnglish=Equals(stored,"en");
                SetupCopy.English=installedEnglish;
            }
        }catch(IOException){} // A running update can have the marker locked.
        catch(UnauthorizedAccessException){}
        catch(ArgumentException){}
        catch(InvalidOperationException){}
    }

    internal static bool ShellVersionSupported(int major,int minor) {
        return major > 7 || (major==7 && minor>=6);
    }
    internal static bool HasShell() {
        if (!File.Exists(Shell)) return false;
        var v=FileVersionInfo.GetVersionInfo(Shell);
        return ShellVersionSupported(v.FileMajorPart,v.FileMinorPart);
    }
    internal static byte[] Resource(string name) {
        using(var input=Assembly.GetExecutingAssembly().GetManifestResourceStream(name))
        using(var output=new MemoryStream()) {
            input.CopyTo(output);
            return output.ToArray();
        }
    }
    static string Json(object obj) { return new JavaScriptSerializer().Serialize(obj); }
    static Dictionary<string,object> Parse(string s) {
        return new JavaScriptSerializer().Deserialize<Dictionary<string,object>>(s);
    }
    static string Quote(string text) { return "\"" + text + "\""; }
    internal static ProcessStartInfo Hidden(string exe,string args) {
        var start=new ProcessStartInfo(exe,args){UseShellExecute=false,CreateNoWindow=true,WindowStyle=ProcessWindowStyle.Hidden};
        foreach(string k in start.EnvironmentVariables.Keys.Cast<string>().Where(k=>k.StartsWith("TANOKAMI_", StringComparison.OrdinalIgnoreCase)).ToList())
            start.EnvironmentVariables.Remove(k);
        return start;
    }
    static string PowerShell(string args) {
        var start=Hidden(Shell,"-NoProfile -NonInteractive -NoLogo "+args);
        start.RedirectStandardOutput=true;
        start.RedirectStandardError=true;
        using(var p=Process.Start(start)){
            p.BeginErrorReadLine();
            var output=p.StandardOutput.ReadToEndAsync();
            if(!p.WaitForExit(45000)){
                p.Kill();
                throw new SetupIssue(SetupCopy.WindowsBusy);
            }
            if(p.ExitCode!=0)throw new SetupIssue(SetupCopy.ShellBlocked);
            return output.Result.Trim();
        }
    }

    internal static bool LocalIP(IPAddress ip) {
#if SETUP_TEST
        if(ip.Equals(IPAddress.Loopback))return true;
#endif
        if(ip.AddressFamily!=AddressFamily.InterNetwork)return false;
        byte[] b=ip.GetAddressBytes();
        return b[0]==10 || (b[0]==172 && b[1]>=16 && b[1]<=31) || (b[0]==192 && b[1]==168);
    }
    internal static List<Lan> Networks() {
#if SETUP_TEST
        if(Smoke.AutoRun)return Smoke.FixtureNetworks();
#endif
        var indices=PowerShell("-Command \"Get-NetConnectionProfile -ErrorAction Stop | Where-Object NetworkCategory -eq Private | Select-Object -ExpandProperty InterfaceIndex\"")
            .Split(new[]{'\r','\n'},StringSplitOptions.RemoveEmptyEntries);
        var networks=new List<Lan>();
        foreach(var nic in NetworkInterface.GetAllNetworkInterfaces()){
            if(nic.OperationalStatus!=OperationalStatus.Up || !nic.Supports(NetworkInterfaceComponent.IPv4))continue;
            var props=nic.GetIPProperties();
            if(!indices.Contains(props.GetIPv4Properties().Index.ToString()))continue;
            foreach(var addr in props.UnicastAddresses.Where(a=>LocalIP(a.Address))){
                string ip=addr.Address.ToString();
                networks.Add(new Lan{Ip=ip,Label=nic.Name+"　 "+ip});
            }
        }
        return networks;
    }

    static void GenerateTLS(string dir,string ip){
        string prepare=Path.Combine(dir,"prepare.ps1");
        File.WriteAllBytes(prepare,Resource("prepare.ps1"));
        PowerShell("-File "+Quote(prepare)+" -Address "+IPAddress.Parse(ip));
        File.Delete(prepare);
    }
    // Files are prepared outside the live receiver. Never merge with a previous installation.
    internal void Prepare(bool autoStart) {
        if(Directory.Exists(Root))throw new SetupIssue(SetupCopy.ReceiverPresent);
        var parent=Directory.CreateDirectory(Path.GetDirectoryName(Root));
        if((parent.Attributes & FileAttributes.ReparsePoint)!=0)throw new SetupIssue(SetupCopy.LinkedFolder);
        string stage=Path.Combine(parent.FullName,"Setup-"+Guid.NewGuid().ToString("N"));
        var acl=new DirectorySecurity();
        acl.SetAccessRuleProtection(true,false);
        var sid=WindowsIdentity.GetCurrent().User;
        foreach(var id in new[]{sid,new SecurityIdentifier(WellKnownSidType.LocalSystemSid,null)})
            acl.AddAccessRule(new FileSystemAccessRule(id,FileSystemRights.FullControl,InheritanceFlags.ContainerInherit|InheritanceFlags.ObjectInherit,PropagationFlags.None,AccessControlType.Allow));
        Directory.CreateDirectory(stage,acl);
        try {
            using(var zip=new ZipArchive(new MemoryStream(Resource("receiver.zip")),ZipArchiveMode.Read)){
                foreach(var entry in zip.Entries){
                    string name=Path.GetFullPath(Path.Combine(stage,entry.FullName));
                    if(!name.StartsWith(stage+Path.DirectorySeparatorChar,StringComparison.OrdinalIgnoreCase) || entry.FullName.Contains(":"))throw new InvalidDataException();
                    Directory.CreateDirectory(Path.GetDirectoryName(name));
                    using(var dest=new FileStream(name,FileMode.CreateNew))
                    using(var data=entry.Open())data.CopyTo(dest);
                }
            }
            GenerateTLS(Directory.CreateDirectory(Path.Combine(stage,"pc")).FullName,Loopback);
            File.Copy(Self,Path.Combine(stage,Manager));
            var key=new byte[32];
            using(var random=RandomNumberGenerator.Create())random.GetBytes(key);
            File.WriteAllBytes(Path.Combine(stage,"admin.dpapi"),ProtectedData.Protect(key,null,DataProtectionScope.CurrentUser));
            Array.Clear(key,0,key.Length);
            File.WriteAllText(Path.Combine(stage,"receiver.json"),Json(new{address=Loopback,port=Port,pcOnly=true}));
            File.WriteAllText(Path.Combine(stage,"device-hashes.json"),"{}");
            File.WriteAllText(Path.Combine(stage,"windows-admin.sid"),sid.Value);
            File.WriteAllText(Path.Combine(stage,"usb-tools.json"),Json(new{Shell=Shell,Script=At(@"scripts\usb_dashboard.ps1")}));
            var ca=new X509Certificate2(Path.Combine(stage,@"pc\tls\authority.cer"));
            File.WriteAllText(Path.Combine(stage,Marker),Json(new{startup=autoStart,thumbprint=ca.Thumbprint,language=SetupCopy.Code}));
            Directory.Move(stage,Root);
            installedEnglish=SetupCopy.English;
        } finally {
            // Only our randomly named, private staging directory can be removed.
            if(Directory.Exists(stage) && (File.GetAttributes(stage)&FileAttributes.ReparsePoint)==0)
                Directory.Delete(stage,true);
        }
    }

    internal bool PcOnly { get {
        object value;
        return Parse(File.ReadAllText(At("receiver.json"))).TryGetValue("pcOnly",out value) && true.Equals(value);
    }}
    internal string TlsDir {get{return PcOnly ? @"pc\tls" : "tls";}}
    internal string Address() {
        var cfg=Parse(File.ReadAllText(At("receiver.json")));
        var ip=IPAddress.Parse((string)cfg["address"]);
        if(!(PcOnly ? ip.Equals(IPAddress.Loopback) : LocalIP(ip)) || (int)cfg["port"]!=Port)
            throw new SetupIssue(SetupCopy.InvalidSettings);
        return ip.ToString();
    }
    internal string Origin {get{return "https://"+Address()+":"+Port;}}
    const string LanRecord=@"tls\lan.json";
    X509Certificate2 Authority(string dir) {
        var ca=new X509Certificate2(At(Path.Combine(dir,"authority.cer")));
        var meta=Parse(File.ReadAllText(At(dir=="tls" && File.Exists(At(LanRecord)) ? LanRecord : Marker)));
        if((string)meta["thumbprint"]!=ca.Thumbprint || ca.HasPrivateKey || !ca.Subject.StartsWith("CN=TANOKAMI Local "))throw new InvalidDataException();
        return ca;
    }
    internal void Trust(string dir) {
        using(var ca=Authority(dir))
#if SETUP_TEST
        {File.WriteAllText(At(Path.Combine(dir,"trusted.test")),ca.Thumbprint);}
#else
        using(var store=new X509Store(StoreName.Root,StoreLocation.CurrentUser)){
            store.Open(OpenFlags.ReadWrite);
            if(!store.Certificates.Contains(ca))store.Add(ca);
            if(!store.Certificates.Contains(ca))throw new SetupIssue(SetupCopy.TrustRequired);
        }
#endif
    }
    internal string FirewallArgs(string ip,bool remove=false) {
        if(!LocalIP(IPAddress.Parse(ip)) || IPAddress.Parse(ip).ToString()!=ip)throw new InvalidDataException();
        return "advfirewall firewall "+(remove?"delete":"add")+" rule name="+Quote("TANOKAMI Receiver "+ip)+
               " dir=in protocol=TCP localport="+Port+" localip="+ip+
               " remoteip=LocalSubnet profile=private program="+Quote(At("tanokami.exe"))+
               (remove?"":" action=allow enable=yes");
    }
    internal void Firewall(string ip){
        if(File.Exists(At("lan.enabled")))return;
#if SETUP_TEST
        if(ip!=Loopback)throw new InvalidDataException();
#else
        var start=new ProcessStartInfo(Path.Combine(Environment.SystemDirectory,"netsh.exe"),FirewallArgs(ip)){
            UseShellExecute=true,Verb="runas",WindowStyle=ProcessWindowStyle.Hidden
        };
        using(var p=Process.Start(start)){
            p.WaitForExit();
            if(p.ExitCode!=0)throw new SetupIssue(SetupCopy.LanBlocked);
        }
#endif
        File.WriteAllText(At("lan.enabled"),"private");
    }

    internal string LanAddress(){
        if(!File.Exists(At(LanRecord)))return PcOnly ? null : Address();
        var ip=(string)Parse(File.ReadAllText(At(LanRecord)))["address"];
        if(!LocalIP(IPAddress.Parse(ip)) || IPAddress.Parse(ip).ToString()!=ip || (!PcOnly && ip!=Address()))
            throw new InvalidDataException();
        return ip;
    }
    // An external setup may manage this user's matching installation. Upgrades
    // and recovery have their own, stricter previous-build/publisher checks.
    internal void CheckCliInstallation(){
        ValidateInstallation();
        CheckPath(At("windows-admin.sid"));
        if(File.ReadAllText(At("windows-admin.sid"))!=WindowsIdentity.GetCurrent().User.Value ||
           (External && Hash(Self)!=Hash(At(Manager))))
            throw new SetupIssue(SetupCopy.MatchInstall);
        if(Ready)CheckOwner();
    }

    internal void DisconnectLan(){
        if(!PcOnly){
            if(!File.Exists(At(@"pc\tls\authority.cer")))
                throw new SetupIssue(SetupCopy.MissingLocalCertificate);
            Trust(@"pc\tls");
            SwitchEndpoint(Json(new{address=Loopback,port=Port,pcOnly=true}));
        }else Launch();
        // If elevation was cancelled the listener is already local. Retrying
        // pc-only still removes the old rule and trust entry.
        RemoveLanSettings();
    }

    void SwitchEndpoint(string json){
        var original=File.ReadAllText(At("receiver.json"));
        // Release the lease before launching: normal health requests also read the marker.
        using(UpdateLease()){StopReceiver();}
        try{
            SaveEndpoint(json);
            Launch();
        }catch{
            StopReceiver();
            SaveEndpoint(original);
            Launch();
            throw;
        }
    }
    void SaveEndpoint(string json){
        string temp=At("endpoint-"+Guid.NewGuid().ToString("N")+".tmp");
        File.WriteAllText(temp,json);
        File.Replace(temp,At("receiver.json"),null);
    }
    // Only the listening endpoint changes. Keep the database, user, keys and app in place.
    internal void ConnectLan(string ip){
        if(!Ready || !PcOnly || !LocalIP(IPAddress.Parse(ip)) || ip!=IPAddress.Parse(ip).ToString())
            throw new InvalidDataException();
        ValidateInstallation();
        // A previous cancelled Windows prompt may have left an unused certificate.
        if(LanAddress()!=null && LanAddress()!=ip){
            RemoveLanSettings();
            Directory.Move(At("tls"),At("unused-tls-"+Guid.NewGuid().ToString("N")));
        }
        if(!File.Exists(At(LanRecord))){
            string stage=Directory.CreateDirectory(At("Lan-"+Guid.NewGuid().ToString("N"))).FullName;
            try{
                GenerateTLS(stage,ip);
                using(var ca=new X509Certificate2(Path.Combine(stage,@"tls\authority.cer")))
                    File.WriteAllText(Path.Combine(stage,LanRecord),Json(new{address=ip,thumbprint=ca.Thumbprint}));
                Directory.Move(Path.Combine(stage,"tls"),At("tls"));
            }finally{
                if(Directory.Exists(stage) && (File.GetAttributes(stage)&FileAttributes.ReparsePoint)==0)
                    Directory.Delete(stage,true);
            }
        }
        if(!Networks().Any(n=>n.Ip==ip))throw new SetupIssue(SetupCopy.Reconnect);
        Trust("tls");
        Firewall(ip);
        try{SwitchEndpoint(Json(new{address=ip,port=Port}));}
        catch{
            if(PcOnly)RemoveLanSettings();
            throw;
        }
    }

    internal ProcessStartInfo Command(){
        var dir=TlsDir;
        var start=Hidden(At("tanokami.exe"),"-addr "+Address()+":"+Port+" -tls-cert "+dir+@"\receiver.pem -tls-key "+dir+@"\receiver.key");
        start.WorkingDirectory=Root;
        var env=start.EnvironmentVariables;
        env["TANOKAMI_DESKTOP"]="1";
        env["TANOKAMI_UPDATE_LOCK"]=At("setup-v1.json");
        if(PcOnly)env["TANOKAMI_PC_ONLY"]="1";
        env["TANOKAMI_SEED_DEMO"]="0";
        env["TANOKAMI_DATA_DIR"]=At("data");
        env["TANOKAMI_DEVICE_KEY_HASHES"]=File.ReadAllText(At("device-hashes.json"));
        var bytes=ProtectedData.Unprotect(File.ReadAllBytes(At("admin.dpapi")),null,DataProtectionScope.CurrentUser);
        env["TANOKAMI_ADMIN_KEY"]=Convert.ToBase64String(bytes);
        Array.Clear(bytes,0,bytes.Length);
        return start;
    }
    internal bool Healthy(out bool empty,string probe=null,bool page=false){
        empty=false;
        try{
            var req=(HttpWebRequest)WebRequest.Create(Origin+(page?"/":"/api/v1/health"));
            req.Proxy=null;req.AllowAutoRedirect=false;req.Timeout=1900;req.ReadWriteTimeout=1900;
            var expected=new X509Certificate2(At(Path.Combine(TlsDir,"server.cer")));
            req.ServerCertificateValidationCallback=(sender,cert,chain,errors)=>
#if SETUP_TEST
                req.RequestUri.IsLoopback && errors==System.Net.Security.SslPolicyErrors.RemoteCertificateChainErrors &&
#else
                errors==System.Net.Security.SslPolicyErrors.None &&
#endif
                cert!=null && expected.RawData.SequenceEqual(cert.GetRawCertData());
            using(var response=req.GetResponse())
            using(var reader=new StreamReader(response.GetResponseStream())){
                if(response.Headers["X-Tanokami-Probe"]!=probe)return false;
                if(page)return ((HttpWebResponse)response).StatusCode==HttpStatusCode.OK && reader.ReadToEnd().Contains("TANOKAMI");
                var health=Parse(reader.ReadToEnd());
                empty=Convert.ToInt32(health["devices"])==0 || Convert.ToInt32(health["readings"])==0;
                return true.Equals(health["ok"]);
            }
        }catch(WebException){return false;}
    }
    internal bool Launch(){
        bool empty;
        if(Healthy(out empty))return empty;
        using(var p=Process.Start(Command())){
#if SETUP_TEST
            File.WriteAllText(At("smoke.pid"),p.Id.ToString());
#endif
            for(int i=0;i<24;i++){
                if(p.WaitForExit(400))throw new SetupIssue(SetupCopy.PortBusy);
                if(Healthy(out empty))return empty;
            }
        }
        throw new SetupIssue(SetupCopy.Unreachable);
    }
    internal void Finish(){
        var meta=Parse(File.ReadAllText(At(Marker)));
        installedEnglish=meta.ContainsKey("language") && Equals(meta["language"],"en");
        RegisterUninstaller();
        Shortcut(Environment.SpecialFolder.Programs,"TANOKAMI","");
        Shortcut(Environment.SpecialFolder.Programs,Connect,ConnectArg);
        // The desktop may be redirected or protected. Never replace the user's shortcut.
        try{
            var desktop=Environment.SpecialFolder.DesktopDirectory;
            var path=ShortcutPath(desktop,Dashboard);
            if(Path.IsPathRooted(path) && !File.Exists(path) && Directory.Exists(Path.GetDirectoryName(path)))
                Shortcut(desktop,Dashboard,DashboardArg);
        }catch(UnauthorizedAccessException){}
        catch(IOException){}
        catch(System.Runtime.InteropServices.COMException){}
        if((bool)meta["startup"])Shortcut(Environment.SpecialFolder.Startup,ReceiverName,"--auto");
        File.WriteAllText(At("setup.complete"),"1");
    }
    string ShortcutPath(Environment.SpecialFolder folder,string title){
#if SETUP_TEST
        string destination=Directory.CreateDirectory(At(folder.ToString())).FullName;
#else
        string destination=Environment.GetFolderPath(folder);
#endif
        return Path.Combine(destination,title+".lnk");
    }
    void Shortcut(Environment.SpecialFolder folder,string title,string arguments){
        var shell=Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
        dynamic link=((dynamic)shell).CreateShortcut(ShortcutPath(folder,title));
        link.TargetPath=At(Manager);
        link.IconLocation=At(Manager)+",0";
        link.WorkingDirectory=Root;
        link.Arguments=arguments;
        link.Save();
    }
}
