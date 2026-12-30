using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.IO.Compression;
using System.Linq;
using System.Security.Cryptography;
using System.Security.Principal;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;

internal sealed partial class Receiver {
    const string Db = @"data\tanokami.db";
    const string Pending = ".update-pending";
    const string Completed = ".update-completed";
    const string RolledBack = ".update-restored";
    const string WorkMarker = ".tanokami-work";
    const string Preparing = ".prepare-";
    const string Retired = ".retired-";
    const string ToolKey = "@uninstaller";
    // Only these new entries are allowed on top of the pinned build 1 payload.
    internal static readonly string[] BuildOneAdditions = {
        "radio-source.zip", "firmware/soil_node/wifi_ota.h", "firmware/soil_node/ota_public_key.h"
    };
    internal FileStream InstallLock(){
        Directory.CreateDirectory(Parent);
        string path=Path.Combine(Parent,"setup.guard");
        CheckPath(path);
        try{return File.Open(path,FileMode.OpenOrCreate,FileAccess.ReadWrite,FileShare.None);}
        catch(IOException){throw new SetupIssue(SetupCopy.SetupInProgress);}
    }
    internal bool Updating {get {return Directory.Exists(At(Pending));}}
    internal bool External {get {return !Same(Self,At(Manager));}}
#if FIELD_TEST
    // No upgrades or repairs of other installations from the private test kit.
    // Allow resuming an interrupted first install only with the exact same setup.
    internal void CheckFieldInstall(){
        CheckPath(Root);
        if(!Directory.Exists(Root))return;
        CheckPath(At(Manager));
        if(Updating || !File.Exists(At(Manager)) || (External && Hash(Self)!=Hash(At(Manager))))
            throw new SetupIssue(SetupCopy.FreshAccount);
        if(External && Ready)
            throw new SetupIssue(SetupCopy.FieldInstalled);
    }
#endif
    static string[] Build {get{return Encoding.UTF8.GetString(Resource("build.txt")).Trim().Split('|');}}
    internal static int BuildNumber {get{return Int32.Parse(Build[0]);}}
    static string[] Previous {get{return Encoding.UTF8.GetString(Resource("previous.txt")).Trim().Split('\n');}}
    internal static int OldBuild {get{return Int32.Parse(Previous[0].Split('|')[0]);}}
    string Live(string name){return name==ToolKey?Uninstaller:At(name);}
    static string Staged(string dir,string name){return Path.Combine(dir,name==ToolKey?Tool:name);}
    static string Digest(byte[] bytes){
        using(var sha=SHA256.Create())return BitConverter.ToString(sha.ComputeHash(bytes)).Replace("-","");
    }
    static Dictionary<string,string> Inventory(IEnumerable<string> rows){
        var result=new Dictionary<string,string>(StringComparer.OrdinalIgnoreCase);
        foreach(string row in rows){
            if(row.Trim()=="")continue;
            var item=row.Trim().Split('|');
            if(item.Length!=2 || item[0].Length!=64)throw new InvalidDataException();
            foreach(string part in item[1].Split('/'))
                if(part=="" || part=="." || part==".." || part.IndexOfAny(Path.GetInvalidFileNameChars())>=0)
                    throw new InvalidDataException();
            result.Add(item[1],item[0]);
        }
        return result;
    }
    static Dictionary<string,string> SourceFiles(){
        var prior=Previous;
        var id=prior[0].Trim().Split('|');
        var files=Inventory(prior.Skip(1));
        files.Add(Manager,id[1]);
        files.Add(ToolKey,id[2]);
        files.Add("uninstall.sha256",Digest(Encoding.UTF8.GetBytes(id[2])));
        return files;
    }
    static Dictionary<string,string> TargetFiles(){
        var files=Inventory(Encoding.UTF8.GetString(Resource("payload.txt")).Split('\n'));
        files.Add(Manager,Hash(Self));
        files.Add(ToolKey,Digest(Resource("uninstall.exe")));
        files.Add("uninstall.sha256",Digest(Encoding.UTF8.GetBytes(files[ToolKey])));
        return files;
    }
    static void VerifyPublisher(string path){
#if !SETUP_TEST
        var start=Hidden(Shell,"-NoProfile -NonInteractive -Command \""+
            "$s=Get-AuthenticodeSignature -LiteralPath $env:TK_SIGNED; "+
            "if($s.Status -ne 'Valid' -or $s.SignerCertificate.Thumbprint -ne $env:TK_SIGNER){exit 1};exit 0\"");
        start.EnvironmentVariables["TK_SIGNED"]=path;
        start.EnvironmentVariables["TK_SIGNER"]=Build[1];
        using(var p=Process.Start(start)){
            if(!p.WaitForExit(45000) || p.ExitCode!=0)
                throw new SetupIssue(SetupCopy.UnknownPublisher);
        }
#endif
    }
    static void CheckPath(string path){
        for(string p=path;p!=null;p=Path.GetDirectoryName(p)){
            NoLink(p);
            if(Path.GetPathRoot(p)==p)break;
        }
    }
    void Match(Dictionary<string,string> files,string dir=null){
        foreach(var item in files){
            var path=dir==null?Live(item.Key):Staged(dir,item.Key);
            CheckPath(path);
            if(!File.Exists(path) || Hash(path)!=item.Value)
                throw new SetupIssue(SetupCopy.UnknownVersion);
        }
    }
    void CheckOwner(){
        CheckPath(Root);
        foreach(string f in new[]{"windows-admin.sid","device-hashes.json","admin.dpapi","setup.complete",Db})CheckPath(At(f));
        if(!Ready || File.ReadAllText(At("windows-admin.sid"))!=WindowsIdentity.GetCurrent().User.Value ||
           File.ReadAllText(At("setup.complete"))!="1" || !File.Exists(At(Db)))
            throw new SetupIssue(SetupCopy.CheckAccount);
        if(!Directory.GetAccessControl(Root).GetOwner(typeof(SecurityIdentifier)).Equals(WindowsIdentity.GetCurrent().User))
            throw new SetupIssue(SetupCopy.OriginalUser);
    }
    internal bool CanUpdate(){
        if(!External)return false;
        CheckOwner();
        ValidateInstallation();
        VerifyPublisher(Self);
        if(Hash(At(Manager))==Hash(Self)){
            Match(TargetFiles());
            return false;
        }
        if(OldBuild>=BuildNumber)throw new SetupIssue(SetupCopy.OlderBuild);
        var old=SourceFiles();
        var expected=new HashSet<string>(old.Keys);
        if(OldBuild==1)foreach(var name in BuildOneAdditions){
            if(!expected.Add(name))continue;
            CheckPath(At(name));
            if(File.Exists(At(name)) || Directory.Exists(At(name)))
                throw new SetupIssue(SetupCopy.FileConflict.Format(name));
        }
        if(!expected.SetEquals(TargetFiles().Keys))throw new SetupIssue(SetupCopy.UnsupportedLayout);
        Match(old);
        return true;
    }

    // No WAL or journal may be detached from the database. Stop and require a
    // clean SQLite shutdown rather than trying to interpret a sidecar here.
    static void NoJournal(string db){
        foreach(var suffix in new[]{"-wal","-shm","-journal"}){
            NoLink(db+suffix);
            if(File.Exists(db+suffix))throw new SetupIssue(SetupCopy.DatabaseBusy);
        }
    }
    static void WriteCopy(Stream input,string path){
        Directory.CreateDirectory(Path.GetDirectoryName(path));
        using(var dest=new FileStream(path,FileMode.CreateNew,FileAccess.Write,FileShare.None)){
            input.CopyTo(dest);
            dest.Flush(true);
        }
    }
    static void Copy(string source,string dest){
        using(var input=File.OpenRead(source))WriteCopy(input,dest);
    }
    static void Save(string name,string text){
        using(var input=new MemoryStream(Encoding.UTF8.GetBytes(text)))WriteCopy(input,name);
    }
    static string WorkID(string dir){
        CheckPath(dir);
        string marker=Path.Combine(dir,WorkMarker);
        NoLink(marker);
        if(!File.Exists(marker))return null;
        string id=File.ReadAllText(marker);
        Guid value;
        return Guid.TryParseExact(id,"N",out value)?id:null;
    }
    static HashSet<string> WorkFiles(){
        var names=new HashSet<string>(StringComparer.OrdinalIgnoreCase){"target","source","database"};
        var files=Inventory(Encoding.UTF8.GetString(Resource("payload.txt")).Split('\n')).Keys;
        foreach(string category in new[]{"new","old"}){
            foreach(string file in files.Concat(new[]{Manager,Tool,"uninstall.sha256",Db,Db+"-wal",Db+"-shm",Db+"-journal"}))
                names.Add(Path.Combine(category,file.Replace('/','\\')));
        }
        return names;
    }
    // Keep the marker until all known files are gone. A locked file is retried
    // on the next launch. Never purge a directory just because its name matches.
    static void CleanWork(string root,string dir,HashSet<string> known){
        NoLink(dir);
        foreach(var path in Directory.GetFileSystemEntries(dir)){
            var rel=path.Substring(root.Length+1);
            if(rel==WorkMarker)continue;
            NoLink(path);
            if(Directory.Exists(path)){
                if(known.Any(n=>n.StartsWith(rel+@"\",StringComparison.OrdinalIgnoreCase)))
                    CleanWork(root,path,known);
            }else if(known.Contains(rel))File.Delete(path);
        }
        if(dir==root){
            if(Directory.GetFileSystemEntries(root).Length!=1)return;
            File.Delete(Path.Combine(root,WorkMarker));
        }
        Directory.Delete(dir);
    }
    static void TryCleanWork(string dir){
        try{
            var name=Path.GetFileName(dir);
            var prefix=name.StartsWith(Preparing,StringComparison.Ordinal)?Preparing:Retired;
            var id=name.Substring(prefix.Length);
            Guid parsed;
            if(!Guid.TryParseExact(id,"N",out parsed) || WorkID(dir)!=id)return;
            CleanWork(dir,dir,WorkFiles());
        }catch(IOException){}catch(UnauthorizedAccessException){}catch(SetupIssue){}
    }
    static void Unpack(string stage,Dictionary<string,string> files){
        using(var zip=new ZipArchive(new MemoryStream(Resource("receiver.zip")),ZipArchiveMode.Read)){
            foreach(var entry in zip.Entries){
                if(!files.ContainsKey(entry.FullName))throw new InvalidDataException();
                using(var data=entry.Open())WriteCopy(data,Staged(stage,entry.FullName));
            }
        }
        Copy(Self,Staged(stage,Manager));
        using(var bytes=new MemoryStream(Resource("uninstall.exe")))WriteCopy(bytes,Staged(stage,ToolKey));
        Save(Staged(stage,"uninstall.sha256"),files[ToolKey]);
        VerifyPublisher(Staged(stage,ToolKey));
        VerifyPublisher(Staged(stage,"tanokami.exe"));
    }
    void PrepareDB(string dest){
        var db=At(Db);
        NoJournal(db);
        using(var stream=File.Open(db,FileMode.Open,FileAccess.Read,FileShare.None)){
            WriteCopy(stream,Staged(dest,Db));
        }
        NoJournal(db);
        var start=Hidden(Staged(dest,"tanokami.exe"),"-db "+Quote(Staged(dest,Db)));
        start.WorkingDirectory=dest;
        start.EnvironmentVariables["TANOKAMI_DESKTOP"]="1";
        start.EnvironmentVariables["TANOKAMI_UPDATE_COPY"]="1";
        start.EnvironmentVariables["TANOKAMI_SEED_DEMO"]="0";
        start.EnvironmentVariables["TANOKAMI_DATA_DIR"]=Staged(dest,"data");
        using(var p=Process.Start(start)){
            if(!p.WaitForExit(300000)){
                p.Kill();p.WaitForExit();
                throw new SetupIssue(SetupCopy.VerifyTimeout);
            }
            if(p.ExitCode!=0)throw new SetupIssue(SetupCopy.IntegrityCheck);
        }
        NoJournal(Staged(dest,Db));
    }
    // Keep the verified process. It only accepts health/page GETs until the
    // installer commits and writes to the child's private stdin pipe.
    Process Probe(){
        var start=Command();
        start.RedirectStandardInput=true;
        string token=Guid.NewGuid().ToString("N");
        start.EnvironmentVariables["TANOKAMI_UPDATE_PROBE"]=token;
        var process=Process.Start(start);
        try{
            bool empty;
            for(int i=0;i<25;i++){
                if(process.WaitForExit(400))break;
                if(Healthy(out empty,token) && Healthy(out empty,token,true))return process;
            }
            throw new SetupIssue(SetupCopy.UpdateLaunchFailed);
        }catch{
            AbortProbe(process);
            throw;
        }
    }
    static void AbortProbe(Process process){
        using(process){
            process.StandardInput.BaseStream.Close();
            process.WaitForExit(20000);
        }
    }
    void Activate(Process process){
        using(process){
            if(!process.HasExited){
                using(var pipe=process.StandardInput.BaseStream){
                    pipe.WriteByte(1);
                    pipe.Flush();
                }
                bool empty;
                for(int i=0;i<25;i++){
                    if(process.WaitForExit(400))break;
                    if(Healthy(out empty))return;
                }
            }
            throw new SetupIssue(SetupCopy.UpdateCommitted);
        }
    }
    void ExclusiveSource(){
        // Build 1 did not take a lease for USB operations. Never stop it blindly.
        if(OldBuild==1){
            foreach(var p in Process.GetProcessesByName("tanokami")){
                using(p){
                    try{
                        if(Same(p.MainModule.FileName,At("tanokami.exe")))
                            throw new SetupIssue(SetupCopy.OldReceiverRunning);
                    }catch(InvalidOperationException){}catch(System.ComponentModel.Win32Exception){}
                }
            }
            try{using(File.Open(At("tanokami.exe"),FileMode.Open,FileAccess.Read,FileShare.None)){}}
            catch(IOException){throw new SetupIssue(SetupCopy.SignInAgain);}
        }else StopReceiver();
    }
    FileStream UpdateLease(){
        try{return File.Open(At(Marker),FileMode.Open,FileAccess.Read,FileShare.None);}
        catch(IOException){throw new SetupIssue(SetupCopy.OtherOperation);}
    }
    internal void Update(Action<Caption,int> progress){
        if(!CanUpdate() || Updating)throw new SetupIssue(SetupCopy.CheckVersion);
        var files=TargetFiles();
        var old=SourceFiles();
        long size=old.Keys.Sum(n=>new FileInfo(Live(n)).Length);
        long incoming=new FileInfo(Self).Length+Resource("uninstall.exe").LongLength+64;
        using(var zip=new ZipArchive(new MemoryStream(Resource("receiver.zip")),ZipArchiveMode.Read))
            incoming+=zip.Entries.Sum(entry=>entry.Length);
        long needed=size+incoming+3*new FileInfo(At(Db)).Length+128L*1024*1024;
        long free=new DriveInfo(Path.GetPathRoot(Root)).AvailableFreeSpace;
        if(free<needed)throw new SetupIssue(SetupCopy.FreeSpace.Format((needed-free)/1048576+1));
        string id=Guid.NewGuid().ToString("N");
        string stage=At(Preparing+id);
        var pending=At(Pending);
        var completed=At(Completed);
        string next=Path.Combine(stage,"new");
        string prior=Path.Combine(stage,"old");
        bool stopped=false;
        Process probe=null;
        try{
            progress(SetupCopy.CheckingUpdate,1);
            Save(Path.Combine(stage,WorkMarker),id);
            Unpack(next,files);
            Match(files,next);
            using(UpdateLease()){
                ExclusiveSource();
                stopped=true;
                progress(SetupCopy.ProtectingData,2);
                PrepareDB(next);
                var migrated=Hash(Staged(next,Db));
                foreach(var name in old.Keys)Copy(Live(name),Staged(prior,name));
                Match(old,prior);
                Copy(At(Db),Staged(prior,Db));
                Save(Path.Combine(stage,"database"),Hash(Staged(prior,Db)));
                Save(Path.Combine(stage,"target"),Hash(Self));
                Save(Path.Combine(stage,"source"),Hash(At(Manager)));
                Directory.Move(stage,pending);
                next=Path.Combine(pending,"new");
                progress(SetupCopy.ReplacingFiles,3);
                // The first replacement installs the recovery-aware startup entry.
                foreach(var name in new[]{Manager,ToolKey}.Concat(files.Keys.Where(n=>n!=Manager && n!=ToolKey)).Concat(new[]{Db})){
                    if(!old.ContainsKey(name) && name!=Db)
                        File.Move(Staged(next,name),Live(name)); // never overwrite a late collision
                    else File.Replace(Staged(next,name),Live(name),null);
#if SETUP_TEST
                    if(Smoke.InterruptUpdate && name==(OldBuild==1?BuildOneAdditions.Last():"tanokami.exe"))Environment.Exit(73);
#endif
                }
                Match(files);
                if(Hash(At(Db))!=migrated)throw new InvalidDataException();
                progress(SetupCopy.CheckingStartup,4);
                probe=Probe();
                if(probe.HasExited)throw new SetupIssue(SetupCopy.ReceiverStopped);
                Directory.Move(pending,completed);
                stopped=false;
            }
        }catch(Exception failure){
            if(probe!=null)AbortProbe(probe);
            if(Updating){
#if SETUP_TEST
                Console.WriteLine("Rollback: "+failure);
#endif
                Recover();
                var cause=failure is SetupIssue?((SetupIssue)failure).Description:SetupCopy.UpdateFailed;
                throw new SetupIssue(SetupCopy.RolledBack.Format(cause));
            }
            if(stopped && OldBuild!=1)Launch();
            throw;
        }finally{
            if(Directory.Exists(stage))TryCleanWork(stage);
        }
        try{
            Activate(probe);
            progress(SetupCopy.Resuming,5);
        }
        catch{throw new SetupIssue(SetupCopy.RestartFailed);}
        CleanupUpdate();
    }

    internal void CleanupUpdate(){
        if(!Ready)return;
        CheckPath(Root);
        foreach(var path in Directory.GetDirectories(Root)){
            var name=Path.GetFileName(path);
            if(name.StartsWith(Preparing,StringComparison.Ordinal) || name.StartsWith(Retired,StringComparison.Ordinal))
                TryCleanWork(path);
        }
        foreach(var dir in new[]{Completed,RolledBack}){
            var completed=At(dir);
            if(!Directory.Exists(completed))continue;
            CheckPath(completed);
            var identity=Path.Combine(completed,dir==Completed?"target":"source");
            NoLink(identity);
            if(!File.Exists(identity) || File.ReadAllText(identity)!=Hash(At(Manager)))throw new InvalidDataException();
            // Once renamed, interrupted cleanup cannot change the recovery decision.
            var id=WorkID(completed);
            if(id==null)throw new InvalidDataException();
            var garbage=At(Retired+id);
            try{Directory.Move(completed,garbage);}
            catch(IOException){continue;}
            catch(UnauthorizedAccessException){continue;}
            TryCleanWork(garbage);
        }
    }
    internal void Recover(){
        var pending=At(Pending);
        CheckOwner();
        CheckPath(pending);
        if(!Updating || File.ReadAllText(Path.Combine(pending,"target"))!=Hash(Self))
            throw new SetupIssue(SetupCopy.InterruptedInstaller);
        VerifyPublisher(Self);
        var old=SourceFiles();
        old.Add(Db,File.ReadAllText(Path.Combine(pending,"database")));
        var prior=Path.Combine(pending,"old");
        Match(old,prior);
        // The manager is replaced first and restored last. If the old one
        // already runs, it might have accepted newer data since interruption.
        if(File.Exists(At(Manager)) && Hash(At(Manager))==old[Manager]){
            Match(SourceFiles());
            Directory.Move(pending,At(RolledBack));
            Launch();
            CleanupUpdate();
            return;
        }
        using(UpdateLease()){
            StopReceiver();
            NoJournal(At(Db));
            if(OldBuild==1)foreach(var name in BuildOneAdditions){
                if(old.ContainsKey(name))continue;
                // A missing staged file records a completed atomic move. Only
                // undo it if the installed file still matches this exact kit.
                var stagedKit=Staged(Path.Combine(pending,"new"),name);
                var liveKit=At(name);
                CheckPath(stagedKit);
                CheckPath(liveKit);
                if(!File.Exists(stagedKit) && File.Exists(liveKit) && Hash(liveKit)==TargetFiles()[name])
                    File.Move(liveKit,stagedKit);
            }
            foreach(var item in old.OrderBy(x=>x.Key==Manager?1:0)){
                var dest=Live(item.Key);
                CheckPath(dest);
                if(File.Exists(dest) && Hash(dest)==item.Value)continue;
                string temp=Staged(Path.Combine(pending,"new"),item.Key);
                CheckPath(temp);
                if(File.Exists(temp))File.Delete(temp);
                Copy(Staged(prior,item.Key),temp);
                if(File.Exists(dest))File.Replace(temp,dest,null);
                else File.Move(temp,dest);
            }
            Match(old);
            Directory.Move(pending,At(RolledBack));
        }
        Launch();
        CleanupUpdate();
    }

    internal bool DispatchRecovery(){
        if(!Updating || External)return false;
        // Run from outside the installation so rollback can replace the launcher itself.
        var helper=Path.Combine(Parent,"TANOKAMI-Repair-"+Hash(Self)+".exe");
        CheckPath(helper);
        if(!File.Exists(helper))Copy(Self,helper);
        if(Hash(helper)!=Hash(Self))throw new InvalidDataException();
        VerifyPublisher(helper);
        Process.Start(new ProcessStartInfo(helper,"--repair"){UseShellExecute=false,WorkingDirectory=Parent}).Dispose();
        return true;
    }
}

internal sealed partial class Setup {
    void UpdateSteps(){
        Title(SetupCopy.UpdateTitle);
        Text("Kicker",SetupCopy.Windows);
        Text("Step0",SetupCopy.CheckUpdateStep);
        Text("Step1",SetupCopy.UpdateStep);
        Text("Step2",SetupCopy.ResumeStep);
        Step(0);
    }
    internal Window UpdatePreview(){
        UpdateSteps();
        Content(SetupCopy.ConfirmUpdate,SetupCopy.BuildChange.Format(Receiver.OldBuild,Receiver.BuildNumber),
            SetupCopy.UpdateNotice,SetupCopy.UpdateInfo);
        Actions(SetupCopy.Update,ApplyUpdate,SetupCopy.Later,window.Close);
        return window;
    }
    void UpdateProblem(Exception error){
        UpdateSteps();
        var msg=error is SetupIssue?((SetupIssue)error).Description:SetupCopy.ReopenInstaller;
        Content(receiver.Updating?SetupCopy.RepairRequired:SetupCopy.UpdateIncomplete,msg,
            SetupCopy.ProtectHistory,SetupCopy.KeepStorage);
        Actions(SetupCopy.CheckAgain,Check,SetupCopy.Close,window.Close);
    }
    async void ApplyUpdate(){
        if(busy)return;
        Lock(true);
        Step(1);
        Content(SetupCopy.UpdatingApp,SetupCopy.KeepOpen,
            SetupCopy.CheckingUpdate,SetupCopy.StayPowered);
        Show("Progress",true);
        Actions(SetupCopy.Updating,null,SetupCopy.Close,null);
        try{
            await Task.Run(()=>receiver.Update((title,value)=>window.Dispatcher.Invoke(()=>Progress(title,value))));
            Step(2);
            Content(SetupCopy.Updated,SetupCopy.BuildStarted.Format(Receiver.BuildNumber),
                SetupCopy.ReopenDashboard,SetupCopy.CheckAfterUpdate);
            Actions(SetupCopy.OpenDashboard,()=>Open(receiver.Origin+"/"),SetupCopy.Close,window.Close);
        }catch(Exception ex){UpdateProblem(ex);}
        finally{Lock(false);}
    }
}
