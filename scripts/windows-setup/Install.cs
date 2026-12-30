using System;
using System.IO;
using System.Linq;
using System.Net;
using System.Net.Sockets;
using System.Runtime.InteropServices;
using System.Text;

internal sealed partial class Setup {
    // Both callers hold InstallLock. Keep WPF and the CLI out of the install sequence.
    static void CheckNewInstall(Receiver r){
        if(Directory.Exists(r.Root) || File.Exists(r.Root))
            throw new SetupIssue(SetupCopy.InUse);
        var listener=new TcpListener(IPAddress.Loopback,Receiver.Port);
        try{listener.ExclusiveAddressUse=true;listener.Start();}
        catch(SocketException){throw new SetupIssue(SetupCopy.PortUnavailable.Format(Receiver.Port));}
        finally{listener.Stop();}
    }

    static bool InstallReceiver(Receiver r,bool startup,bool freshOnly,Action<Caption,int> progress,Action<Action> onMain,bool cli=false){
        if(!Receiver.HasShell())throw new SetupIssue(SetupCopy.ShellGui);
        if(!cli)Browser();
        if(freshOnly || !r.Installed){
            CheckNewInstall(r);
            r.Prepare(startup);
        }
        progress(SetupCopy.TrustProgress,2);
        r.Trust(r.TlsDir);
        // A resumed installation may already have a LAN endpoint.
        if(!r.PcOnly){
            var ip=r.Address();
            if(!Receiver.Networks().Any(x=>x.Ip==ip))return false;
            r.Firewall(ip);
        }
        progress(SetupCopy.VerifyProgress,4);
        r.Launch();
        onMain(r.Finish);
        return true;
    }

    [DllImport("kernel32.dll")]
    static extern bool AttachConsole(uint process);

    static void AttachTerminal(){
        // The same .exe runs as a GUI application on double-click.
        // Without a parent console .NET Framework falls back to the system
        // code page. PowerShell 7 and automation read our pipes as UTF-8.
        Encoding encoding=AttachConsole(UInt32.MaxValue) ? Console.OutputEncoding : new UTF8Encoding(false);
        if(encoding.CodePage==65001)encoding=new UTF8Encoding(false);
        Console.SetOut(new StreamWriter(Console.OpenStandardOutput(),encoding){AutoFlush=true});
        Console.SetError(new StreamWriter(Console.OpenStandardError(),encoding){AutoFlush=true});
    }

    static int CliHelp(bool error){
        var output=error?Console.Error:Console.Out;
#if FIELD_TEST
        output.WriteLine("TANOKAMI-FieldTest-x64.exe <command>");
#else
        output.WriteLine("TANOKAMI-Setup-x64.exe <command>");
#endif
        output.WriteLine("  check | install --accept-local-ca [--no-startup] | resume --accept-local-ca");
        output.WriteLine("  networks | lan [IPv4] --accept-local-ca | pc-only | status");
#if FIELD_TEST
        output.WriteLine("  uninstall");
        output.WriteLine(SetupCopy.TestCliHelp);
#else
        output.WriteLine("  upgrade | recover | uninstall");
        output.WriteLine(SetupCopy.UpdateCliHelp);
#endif
        output.WriteLine(SetupCopy.CommandHelp);
        output.WriteLine(SetupCopy.ConsentHelp);
        return error?2:0;
    }

    static int CliStatus(Receiver r){
        bool empty;
        bool online=r.Healthy(out empty);
        Console.WriteLine("{0}  {1}  {2}/",online?SetupCopy.Online:SetupCopy.Offline,r.PcOnly?SetupCopy.LocalOnly.ToString():"LAN",r.Origin);
        return online?0:1;
    }

    internal static int InstallCli(Receiver r,string[] args){
        if(args.Length==0)return CliHelp(true);
        var command=args[0].StartsWith("--",StringComparison.Ordinal)?args[0].Substring(2):args[0];
        if(command=="silent")command="install";
        if(command=="update")command="upgrade";
        var options=args.Skip(1).ToList();
        bool consent=options.Remove("--accept-local-ca");
        bool startup=!options.Remove("--no-startup");
        string ip=null;
        if(command=="lan" && options.Count==1){
            IPAddress parsed;
            ip=options[0];
            if(!IPAddress.TryParse(ip,out parsed) || parsed.ToString()!=ip || !Receiver.LocalIP(parsed))
                return CliHelp(true);
            options.Clear();
        }
        if(options.Count!=0 || (!startup && command!="install") ||
           consent!=(command=="install" || command=="resume" || command=="lan"))return CliHelp(true);
        switch(command){
        case "help":return CliHelp(false);
        case "check":
            if(!Receiver.HasShell())throw new SetupIssue(SetupCopy.ShellRequired);
            CheckNewInstall(r);
            Console.WriteLine(SetupCopy.Preflight);
            return 0;
        case "networks":
            var lans=Receiver.Networks();
            foreach(var lan in lans)Console.WriteLine(lan.Label);
            if(lans.Count==0)throw new SetupIssue(SetupCopy.NoLan);
            return 0;
        case "install":case "resume":case "lan":case "pc-only":case "status":
        case "upgrade":case "recover":case "uninstall":break;
        default:return CliHelp(true);
        }
        Action<Caption,int> progress=(title,step)=>Console.WriteLine(title);
        using(r.InstallLock()){
            if(command=="install"){
                InstallReceiver(r,startup,true,progress,action=>action(),true);
                Console.WriteLine(r.Origin+"/");
                return 0;
            }
            if(command=="recover"){
                if(!r.External || !r.Updating)throw new SetupIssue(SetupCopy.SameInstaller);
                r.Recover();
                return CliStatus(r);
            }
            if(r.Updating)throw new SetupIssue(SetupCopy.RecoverCommand);
            if(command=="upgrade"){
#if FIELD_TEST
                throw new SetupIssue(SetupCopy.FieldUpgrade);
#else
                if(!r.External)throw new SetupIssue(SetupCopy.NewVersionFolder);
                bool upgrade=r.CanUpdate();
                r.CleanupUpdate();
                if(upgrade)r.Update(progress);
                else{Console.WriteLine(SetupCopy.AlreadyCurrent);r.Launch();}
                return CliStatus(r);
#endif
            }
            r.CheckCliInstallation();
            if(command=="resume"){
                if(r.Ready)throw new SetupIssue(SetupCopy.AlreadyInstalled);
                if(!InstallReceiver(r,false,false,progress,action=>action(),true))
                    throw new SetupIssue(SetupCopy.PreviousLan);
                return CliStatus(r);
            }
            if(command=="uninstall"){
                if(!r.External)throw new SetupIssue(SetupCopy.UninstallFolder);
                r.CleanupUpdate();
                string saved=r.Uninstall();
                Console.WriteLine(SetupCopy.SavedLocation.Format(saved));
                if(r.CleanupIncomplete)throw new SetupIssue(SetupCopy.CleanupWarning);
                return 0;
            }
            if(!r.Ready)throw new SetupIssue(SetupCopy.ResumeCommand);
            if(command=="status")return CliStatus(r);
            if(command=="pc-only"){
                r.DisconnectLan();
                return CliStatus(r);
            }
            var candidates=Receiver.Networks();
            if(ip==null && !r.PcOnly)ip=r.Address();
            if(ip==null && candidates.Count==1)ip=candidates[0].Ip;
            if(ip==null || !candidates.Any(x=>x.Ip==ip))
                throw new SetupIssue(SetupCopy.NetworkCommand);
            if(!r.PcOnly && r.Address()!=ip)
                throw new SetupIssue(SetupCopy.SwitchLan);
            if(r.PcOnly)r.ConnectLan(ip);
            else{r.Trust(r.TlsDir);r.Firewall(ip);r.Launch();}
            return CliStatus(r);
        }
    }
}
