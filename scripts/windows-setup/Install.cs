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
            throw new SetupIssue("導入先は使用中です。status で確認するか、初回設定の中断時は resume --accept-local-ca で再開してください。");
        var listener=new TcpListener(IPAddress.Loopback,Receiver.Port);
        try{listener.ExclusiveAddressUse=true;listener.Start();}
        catch(SocketException){throw new SetupIssue("ポート"+Receiver.Port+"は使用できません。");}
        finally{listener.Stop();}
    }

    static bool InstallReceiver(Receiver r,bool startup,bool freshOnly,Action<string,int> progress,Action<Action> onMain,bool cli=false){
        if(!Receiver.HasShell())throw new SetupIssue("PowerShell 7.6 LTS以上のx64版が必要です。GUIから導入できます。");
        if(!cli)Browser();
        if(freshOnly || !r.Installed){
            CheckNewInstall(r);
            r.Prepare(startup);
        }
        progress("このユーザーに証明書を登録しています",2);
        r.Trust(r.TlsDir);
        // A resumed installation may already have a LAN endpoint.
        if(!r.PcOnly){
            var ip=r.Address();
            if(!Receiver.Networks().Any(x=>x.Ip==ip))return false;
            r.Firewall(ip);
        }
        progress("受信機と保存先を確認しています",4);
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
        output.WriteLine("試験版は更新できません。削除時は履歴と設定を退避します。");
#else
        output.WriteLine("  upgrade | recover | uninstall");
        output.WriteLine("更新は新版の展開先から実行します。削除時は履歴と設定を退避します。");
#endif
        output.WriteLine("コマンドは --install などの形式でも指定できます。--silent は install と同じです。");
        output.WriteLine("CA登録は現在のユーザーに適用します。LANでは同じネットワークの端末から測定値を閲覧できます。");
        return error?2:0;
    }

    static int CliStatus(Receiver r){
        bool empty;
        bool online=r.Healthy(out empty);
        Console.WriteLine("{0}  {1}  {2}/",online?"稼働中":"接続を確認できません",r.PcOnly?"PCのみ":"LAN",r.Origin);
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
            if(!Receiver.HasShell())throw new SetupIssue("PowerShell 7.6 LTS以上のx64版が必要です。");
            CheckNewInstall(r);
            Console.WriteLine("新規導入の前提条件を確認しました。");
            return 0;
        case "networks":
            var lans=Receiver.Networks();
            foreach(var lan in lans)Console.WriteLine(lan.Label);
            if(lans.Count==0)throw new SetupIssue("利用できるプライベートLANがありません。");
            return 0;
        case "install":case "resume":case "lan":case "pc-only":case "status":
        case "upgrade":case "recover":case "uninstall":break;
        default:return CliHelp(true);
        }
        Action<string,int> progress=(title,step)=>Console.WriteLine(title);
        using(r.InstallLock()){
            if(command=="install"){
                InstallReceiver(r,startup,true,progress,action=>action(),true);
                Console.WriteLine(r.Origin+"/");
                return 0;
            }
            if(command=="recover"){
                if(!r.External || !r.Updating)throw new SetupIssue("中断した更新と同じ配布セットアップから実行してください。");
                r.Recover();
                return CliStatus(r);
            }
            if(r.Updating)throw new SetupIssue("同じ更新用セットアップで recover を実行してください。");
            if(command=="upgrade"){
#if FIELD_TEST
                throw new SetupIssue("実機試験版は既存環境の更新に使えません。");
#else
                if(!r.External)throw new SetupIssue("新版の展開先から実行してください。");
                bool upgrade=r.CanUpdate();
                r.CleanupUpdate();
                if(upgrade)r.Update(progress);
                else{Console.WriteLine("同じ版が導入済みです。");r.Launch();}
                return CliStatus(r);
#endif
            }
            r.CheckCliInstallation();
            if(command=="resume"){
                if(r.Ready)throw new SetupIssue("導入は完了しています。status で確認してください。");
                if(!InstallReceiver(r,false,false,progress,action=>action(),true))
                    throw new SetupIssue("前回指定したプライベートLANに接続してください。");
                return CliStatus(r);
            }
            if(command=="uninstall"){
                if(!r.External)throw new SetupIssue("ZIPの展開先から uninstall を実行してください。");
                r.CleanupUpdate();
                string saved=r.Uninstall();
                Console.WriteLine("測定履歴と鍵を含む保存先: "+saved);
                if(r.CleanupIncomplete)throw new SetupIssue("受信機は削除されましたが、一部のファイルまたは登録が残りました。");
                return 0;
            }
            if(!r.Ready)throw new SetupIssue("resume --accept-local-ca で初回設定を完了してください。");
            if(command=="status")return CliStatus(r);
            if(command=="pc-only"){
                r.DisconnectLan();
                return CliStatus(r);
            }
            var candidates=Receiver.Networks();
            if(ip==null && !r.PcOnly)ip=r.Address();
            if(ip==null && candidates.Count==1)ip=candidates[0].Ip;
            if(ip==null || !candidates.Any(x=>x.Ip==ip))
                throw new SetupIssue("networks で候補を確認し、lan IPv4 --accept-local-ca で1つ指定してください。");
            if(!r.PcOnly && r.Address()!=ip)
                throw new SetupIssue("別のLANに切り替えるには先に pc-only を実行してください。子機の再設定が必要になります。");
            if(r.PcOnly)r.ConnectLan(ip);
            else{r.Trust(r.TlsDir);r.Firewall(ip);r.Launch();}
            return CliStatus(r);
        }
    }
}
