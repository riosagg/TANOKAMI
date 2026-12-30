using System;
using System.Globalization;

// Keep both versions until presentation so an open dialog can change language
// without replaying a check, installation, update or recovery.
internal sealed class Caption {
    readonly string ja, en;
    internal Caption(string japanese, string english) { ja = japanese; en = english; }
    internal string In(bool english) { return english ? en : ja; }
    public override string ToString() { return In(SetupCopy.English); }

    internal Caption Format(params object[] args) {
        return new Caption(FormatFor(false, args), FormatFor(true, args));
    }
    string FormatFor(bool english, object[] args) {
        object[] values = Array.ConvertAll(args, arg => arg is Caption ? ((Caption)arg).In(english) : arg);
        return string.Format(CultureInfo.InvariantCulture, In(english), values);
    }
}

internal static class SetupCopy {
    internal static bool English = DefaultEnglish(CultureInfo.CurrentUICulture);
    internal static bool DefaultEnglish(CultureInfo ui) { return ui.TwoLetterISOLanguageName != "ja"; }
    internal static string Code { get { return English ? "en" : "ja"; } }
    internal static readonly Caption Empty = new Caption("", "");
    internal static readonly Caption Title = new Caption("TANOKAMI  |  受信機のセットアップ", "TANOKAMI  |  Receiver setup");
    internal static readonly Caption StartStep = new Caption("01　はじめに", "01    Get started");
    internal static readonly Caption InstallStep = new Caption("02　インストール", "02    Install");
    internal static readonly Caption DashboardStep = new Caption("03　ダッシュボード", "03    Dashboard");
    internal static readonly Caption NetworkLabel = new Caption("子機と同じネットワーク", "Network shared with your node");
    internal static readonly Caption NetworkHint = new Caption("自宅・農場など信頼できるプライベートネットワークを選んでください。", "Choose a trusted private network at home or on your farm.");
    internal static readonly Caption AutoStart = new Caption("Windowsへのサインイン時に受信機を起動する", "Start the receiver when I sign in to Windows");

    // Setup
    internal static readonly Caption FieldTitle = new Caption(
        "TANOKAMI  |  実機試験用・未署名  |  ビルド {0}",
        "TANOKAMI  |  Unsigned field test  |  Build {0}");
    internal static readonly Caption BrowserMissing = new Caption(
        "このPCにMicrosoft EdgeまたはGoogle Chromeをインストールしてください。",
        "Install Microsoft Edge or Google Chrome on this PC.");
    internal static readonly Caption OpenInBrowser = new Caption(
        "EdgeまたはChromeで次のページを開いてください。 {0}",
        "Open this address in Edge or Chrome. {0}");
    internal static readonly Caption OpenFailed = new Caption(
        "開けませんでした。 {0}",
        "Could not open {0}");
    internal static readonly Caption Dependencies = new Caption(
        "ダッシュボードの準備",
        "Prepare the dashboard");
    internal static readonly Caption RequiresShell = new Caption(
        "このPCで安全にダッシュボードを開くために、MicrosoftのPowerShell 7.6 LTS以上が必要です。",
        "TANOKAMI needs Microsoft PowerShell 7.6 LTS or later to set up the dashboard on this PC.");
    internal static readonly Caption GetWithWinget = new Caption(
        "Windowsのアプリ配布機能を使います",
        "Install through Windows");
    internal static readonly Caption WingetInfo = new Caption(
        "WinGetでMicrosoftの公式パッケージを取得します。インストールの確認が表示されたら許可してください。",
        "WinGet will download the official Microsoft package. Review and approve the Windows prompt to continue.");
    internal static readonly Caption UpdateShell = new Caption(
        "PowerShellを更新",
        "Update PowerShell");
    internal static readonly Caption InstallShell = new Caption(
        "PowerShellをインストール",
        "Install PowerShell");
    internal static readonly Caption CheckAgain = new Caption(
        "再確認",
        "Check again");
    internal static readonly Caption ShellProgress = new Caption(
        "PowerShellの準備が終わるまでお待ちください。",
        "Preparing PowerShell…");
    internal static readonly Caption ShellManual = new Caption(
        "PowerShellを準備してください",
        "Install PowerShell manually");
    internal static readonly Caption ShellFailed = new Caption(
        "Windowsの自動インストールを完了できませんでした。",
        "Windows could not finish installing PowerShell.");
    internal static readonly Caption MicrosoftDownload = new Caption(
        "Microsoftの配布ページから入手",
        "Download from Microsoft");
    internal static readonly Caption MsiInfo = new Caption(
        "PowerShell 7.6 LTS以上のWindows x64用MSIを標準の場所にインストールし、再確認を押してください。",
        "Install the Windows x64 MSI for PowerShell 7.6 LTS or later in the default location. Then select Check again.");
    internal static readonly Caption OpenMicrosoft = new Caption(
        "Microsoftの配布ページへ",
        "Open Microsoft downloads");
    internal static readonly Caption FirstRun = new Caption(
        "はじめての設定",
        "First-time setup");
    internal static readonly Caption Welcome = new Caption(
        "ダッシュボードをインストール",
        "Install the dashboard");
    internal static readonly Caption StartLocal = new Caption(
        "このPCだけで始められます。子機やセンサーは後から追加できます。",
        "Start on this PC. You can add a node and sensors later.");
    internal static readonly Caption LocalNotice = new Caption(
        "このPCで安全に開くために",
        "Access on this PC");
    internal static readonly Caption LocalConsent = new Caption(
        "このWindowsユーザーにTANOKAMIの管理権限を付与し、専用のルート証明書を登録します。証明書はほかのアプリにも適用されます。LANからの接続は許可しません。",
        "This Windows account will have administrator access to TANOKAMI. Setup adds a trusted root certificate for this account, which also applies to other apps. LAN access stays off.");
    internal static readonly Caption AcceptInstall = new Caption(
        "同意してインストール",
        "Agree and install");
    internal static readonly Caption Close = new Caption(
        "閉じる",
        "Close");
    internal static readonly Caption NetworkSetup = new Caption(
        "子機の接続設定",
        "Node connection");
    internal static readonly Caption ChooseNetworkStep = new Caption(
        "01　接続先の選択",
        "01    Choose a network");
    internal static readonly Caption AllowLanStep = new Caption(
        "02　通信の許可",
        "02    Allow access");
    internal static readonly Caption NodeStep = new Caption(
        "03　子機の設定",
        "03    Set up a node");
    internal static readonly Caption NetworkHeading = new Caption(
        "子機からの受信を有効にする",
        "Receive readings from nodes");
    internal static readonly Caption NewAddress = new Caption(
        "設定後は新しいアドレスで開きます。保存したデータは引き継ぎます。",
        "The dashboard will open at a new address. Your saved readings and settings will carry over.");
    internal static readonly Caption NetworkNotice = new Caption(
        "証明書と通信の許可",
        "Certificate and network access");
    internal static readonly Caption NetworkConsent = new Caption(
        "LAN用のルート証明書をこのユーザーに追加し、同じネットワークの端末から測定値を閲覧できるようにします。",
        "Setup adds a trusted root certificate for LAN access to this Windows account. Other devices on the same network will be able to view readings.");
    internal static readonly Caption AcceptLan = new Caption(
        "同意して受信を有効にする",
        "Agree and enable LAN");
    internal static readonly Caption Cancel = new Caption(
        "キャンセル",
        "Cancel");
    internal static readonly Caption WindowsPrompt = new Caption(
        "Windowsの確認が完了しませんでした。もう一度許可してください。",
        "Windows did not finish confirming the request. Review the prompt and try again.");
    internal static readonly Caption CertificateIssue = new Caption(
        "証明書または保存した鍵を確認できませんでした。設定したWindowsユーザーで再試行してください。",
        "Could not verify the certificate or saved key. Try again with the Windows account used for setup.");
    internal static readonly Caption DiskIssue = new Caption(
        "インストール先の空き容量と書き込み権限、PowerShellの設定を確認してください。",
        "Check free space, write permissions for the installation folder and PowerShell settings.");
    internal static readonly Caption SetupFailed = new Caption(
        "準備を完了できませんでした",
        "Setup could not finish");
    internal static readonly Caption RetryHeading = new Caption(
        "もう一度試すには",
        "Try again");
    internal static readonly Caption RetryInfo = new Caption(
        "この画面から再試行できます。すでにある測定履歴と子機の登録は残ります。",
        "You can retry here. Your existing readings and registered nodes will be kept.");
    internal static readonly Caption Retry = new Caption(
        "再試行",
        "Retry");
    internal static readonly Caption CheckLan = new Caption(
        "子機を受信するLANを確認してください",
        "Check the network for your nodes");
    internal static readonly Caption PrivateNetwork = new Caption(
        "PCを子機と同じ自宅・農場のLANに接続してください。接続先のプロパティで「プライベート」を選びます。",
        "Connect this PC to the same home or farm network as the node. In Windows network properties, select Private.");
    internal static readonly Caption MissingIp = new Caption(
        "設定時のアドレス {0} がありません。元のネットワークに接続し、ルーターの設定でこのPCのアドレスを元に戻してください。",
        "The saved address {0} is unavailable. Reconnect to the original network and restore this PC’s address in your router settings.");
    internal static readonly Caption LocalAvailable = new Caption(
        "ダッシュボードはこのまま使えます",
        "You can still use the dashboard");
    internal static readonly Caption UseLan = new Caption(
        "自宅・農場のLANで受信します",
        "Use your home or farm network");
    internal static readonly Caption PrivateOnly = new Caption(
        "自分で管理しているネットワークだけをプライベートにしてください。接続を変更したら、再確認を押してください。",
        "Only mark networks you manage as private. After changing the connection, select Check again.");
    internal static readonly Caption NetworkSettings = new Caption(
        "ネットワーク設定",
        "Network settings");
    internal static readonly Caption Existing = new Caption(
        "設定済みの受信機があります",
        "A receiver is already set up");
    internal static readonly Caption ExistingInfo = new Caption(
        "インストール先に以前のファイルがあるため、上書きを止めました。",
        "Setup found files in the installation folder and stopped before overwriting them.");
    internal static readonly Caption ExistingNotice = new Caption(
        "測定履歴と子機の設定を保持しています",
        "Readings and node settings are intact");
    internal static readonly Caption ExistingAction = new Caption(
        "すでに受信機が動いている場合は、そのダッシュボードを開けます。停止中は従来の方法で起動してください。",
        "If the receiver is running, open its dashboard. Otherwise, start the receiver as you normally do.");
    internal static readonly Caption OpenDashboard = new Caption(
        "ダッシュボードを開く",
        "Open dashboard");
    internal static readonly Caption CheckExisting = new Caption(
        "既存の受信機の設定を確認してください。",
        "Check the settings of the existing receiver.");
    internal static readonly Caption DashboardSetup = new Caption(
        "ダッシュボードの設定",
        "Dashboard setup");
    internal static readonly Caption PreparingPc = new Caption(
        "このPCを準備しています",
        "Setting up this PC");
    internal static readonly Caption KeepOpen = new Caption(
        "この画面を開いたままお待ちください。",
        "Leave this window open until setup finishes.");
    internal static readonly Caption PreparingReceiver = new Caption(
        "受信機を準備しています",
        "Preparing the receiver");
    internal static readonly Caption LanProgress = new Caption(
        "Windowsで証明書と通信の許可を確認してください。切り替え中は受信機が一度停止します。",
        "Confirm the certificate and network permissions in Windows. The receiver will stop briefly during the switch.");
    internal static readonly Caption LocalProgress = new Caption(
        "「TANOKAMI Local」で始まる証明書の確認が表示されたら、内容を確認して許可してください。",
        "When Windows prompts you to trust a certificate starting with “TANOKAMI Local”, review the details before approving.");
    internal static readonly Caption Working = new Caption(
        "設定中",
        "Setting up…");
    internal static readonly Caption Ready = new Caption(
        "準備完了",
        "Setup complete");
    internal static readonly Caption DashboardReady = new Caption(
        "ダッシュボードを開けます",
        "Your dashboard is ready");
    internal static readonly Caption FirstOpen = new Caption(
        "初回はブラウザーで管理パスワードを設定できます。次回からはデスクトップの［{0}］を開いてください。",
        "You can set an administrator password in your browser. Next time, use the {0} desktop shortcut.");
    internal static readonly Caption AddLater = new Caption(
        "子機を追加するときは",
        "To add a node");
    internal static readonly Caption OpenNode = new Caption(
        "Windowsのスタートメニューで［{0}］を開きます。",
        "Open {0} from the Windows Start menu.");
    internal static readonly Caption AddNode = new Caption(
        "［子機とセンサー］で［＋ 子機を追加］を選びます。",
        "In Nodes, select Add node.");
    internal static readonly Caption Recovered = new Caption(
        "前の版に戻しました",
        "Previous version restored");
    internal static readonly Caption Restarted = new Caption(
        "受信機を再起動しました。",
        "The receiver has restarted.");
    internal static readonly Caption HistoryKept = new Caption(
        "測定履歴を引き継ぎました",
        "Your readings are intact");
    internal static readonly Caption CheckLatest = new Caption(
        "ダッシュボードで最終受信時刻を確認してください。",
        "Check the last reading time on the dashboard.");
    internal static readonly Caption CheckingLan = new Caption(
        "使用できるネットワークを確認しています…",
        "Checking available networks…");
    internal static readonly Caption Resume = new Caption(
        "受信機の準備を再開します",
        "Resume receiver setup");
    internal static readonly Caption ResumeInfo = new Caption(
        "前回の設定を使います。",
        "Setup will use your previous choices.");
    internal static readonly Caption ConfirmWindows = new Caption(
        "Windowsの確認を許可してください",
        "Review the Windows prompts");
    internal static readonly Caption ResumeLocal = new Caption(
        "このユーザーに専用の証明書と管理権限を設定します。LANからの接続は許可しません。",
        "This account will get a trusted root certificate and administrator access to TANOKAMI. LAN access stays off.");
    internal static readonly Caption ResumeLan = new Caption(
        "専用の証明書を登録し、同じLANの端末から測定値を閲覧できるようにします。",
        "Setup will register a certificate and allow devices on the same LAN to view readings.");
    internal static readonly Caption AcceptResume = new Caption(
        "同意して再開",
        "Agree and resume");
    internal static readonly Caption ConnectingProgress = new Caption(
        "受信機に接続しています…",
        "Connecting to the receiver…");
    internal static readonly Caption SelectLan = new Caption(
        "使うネットワークを選んでください。",
        "Choose a network to continue.");
    internal static readonly Caption NodeReady = new Caption(
        "子機を追加できます",
        "You can now add a node");
    internal static readonly Caption NewTab = new Caption(
        "新しいダッシュボードで測定値を確認できます。以前のタブは閉じてください。",
        "Use the new dashboard to check readings. Close the previous tab.");
    internal static readonly Caption UsbLater = new Caption(
        "USBの接続はあとで行います",
        "Wait before connecting the USB cable");
    internal static readonly Caption UsbItems = new Caption(
        "子機とデータ転送用USBケーブルを準備してください。",
        "Have the node and a USB data cable ready.");
    internal static readonly Caption SetUpNode = new Caption(
        "子機の設定へ",
        "Set up a node");
    internal static readonly Caption Dashboard = new Caption(
        "ダッシュボード",
        "Dashboard");
    internal static readonly Caption Connecting = new Caption(
        "受信機に接続しています",
        "Connecting to the receiver");
    internal static readonly Caption WaitForLan = new Caption(
        "ネットワークの準備ができるまでお待ちください。",
        "Waiting for the network to become available.");
    internal static readonly Caption LoadingHistory = new Caption(
        "前回の測定履歴を読み込みます",
        "Loading saved readings");
    internal static readonly Caption Backfill = new Caption(
        "子機に残っている未送信の記録は、再接続後に順次反映されます。",
        "The node will send any readings it has stored once it reconnects.");
    internal static readonly Caption CheckingPc = new Caption(
        "このPCを確認しています",
        "Checking this PC");
    internal static readonly Caption CheckingWindows = new Caption(
        "Windowsの設定を確認しています。",
        "Checking Windows settings.");
    internal static readonly Caption AddNodesLater = new Caption(
        "子機は後から追加できます",
        "You can add nodes later");
    internal static readonly Caption NoUsb = new Caption(
        "USBの接続は不要です。",
        "No USB connection is needed yet.");
    internal static readonly Caption AnotherSetup = new Caption(
        "別のセットアップが進行中です。",
        "Another setup is already running.");
    internal static readonly Caption CloseSetup = new Caption(
        "開いているTANOKAMIの設定画面を閉じてから、もう一度お試しください。",
        "Close the other TANOKAMI setup window and try again.");
    internal static readonly Caption RepairFirst = new Caption(
        "先に更新用のセットアップを開いて修復してください。",
        "Open the update installer to repair the previous update first.");
    internal static readonly Caption OperationFailed = new Caption(
        "処理を完了できませんでした。証明書・通信の許可と保存先を確認してください。",
        "Could not complete the operation. Check the certificate, network permissions and storage folder.");
    internal static readonly Caption CannotStart = new Caption(
        "TANOKAMIを開始できませんでした。Windows 11 x64 の一般ユーザーで開いてください。",
        "Could not start TANOKAMI. Open it as a standard user on Windows 11 x64.");

    // Installation and command line
    internal static readonly Caption InUse = new Caption(
        "導入先は使用中です。status で確認するか、初回設定の中断時は resume --accept-local-ca で再開してください。",
        "The installation folder is in use. Run status to check it, or resume --accept-local-ca to finish an interrupted setup.");
    internal static readonly Caption PortUnavailable = new Caption(
        "ポート{0}は使用できません。",
        "Port {0} is unavailable.");
    internal static readonly Caption ShellGui = new Caption(
        "PowerShell 7.6 LTS以上のx64版が必要です。GUIから導入できます。",
        "PowerShell 7.6 LTS or later (x64) is required. You can install it from the setup window.");
    internal static readonly Caption TrustProgress = new Caption(
        "このユーザーに証明書を登録しています",
        "Registering the certificate for this account");
    internal static readonly Caption VerifyProgress = new Caption(
        "受信機と保存先を確認しています",
        "Checking the receiver and storage folder");
    internal static readonly Caption TestCliHelp = new Caption(
        "試験版は更新できません。削除時は履歴と設定を退避します。",
        "The field test version cannot be updated. Uninstalling preserves history and settings in a separate folder.");
    internal static readonly Caption UpdateCliHelp = new Caption(
        "更新は新版の展開先から実行します。削除時は履歴と設定を退避します。",
        "Run updates from the extracted new version. Uninstalling preserves history and settings in a separate folder.");
    internal static readonly Caption CommandHelp = new Caption(
        "コマンドは --install などの形式でも指定できます。--silent は install と同じです。",
        "Commands also accept a double dash, such as --install. The --silent command is an alias for install.");
    internal static readonly Caption ConsentHelp = new Caption(
        "CA登録は現在のユーザーに適用します。LANでは同じネットワークの端末から測定値を閲覧できます。",
        "The CA is trusted for the current Windows account. LAN access allows other devices on the network to view readings.");
    internal static readonly Caption Online = new Caption(
        "稼働中",
        "Running");
    internal static readonly Caption Offline = new Caption(
        "接続を確認できません",
        "Connection not confirmed");
    internal static readonly Caption LocalOnly = new Caption(
        "PCのみ",
        "This PC only");
    internal static readonly Caption ShellRequired = new Caption(
        "PowerShell 7.6 LTS以上のx64版が必要です。",
        "PowerShell 7.6 LTS or later (x64) is required.");
    internal static readonly Caption Preflight = new Caption(
        "新規導入の前提条件を確認しました。",
        "Installation prerequisites verified.");
    internal static readonly Caption NoLan = new Caption(
        "利用できるプライベートLANがありません。",
        "No private LAN is available.");
    internal static readonly Caption SameInstaller = new Caption(
        "中断した更新と同じ配布セットアップから実行してください。",
        "Run the same installer that started the interrupted update.");
    internal static readonly Caption RecoverCommand = new Caption(
        "同じ更新用セットアップで recover を実行してください。",
        "Run recover with the same update installer.");
    internal static readonly Caption FieldUpgrade = new Caption(
        "実機試験版は既存環境の更新に使えません。",
        "The field test installer cannot upgrade an existing receiver.");
    internal static readonly Caption NewVersionFolder = new Caption(
        "新版の展開先から実行してください。",
        "Run this command from the extracted new version.");
    internal static readonly Caption AlreadyCurrent = new Caption(
        "同じ版が導入済みです。",
        "This version is already installed.");
    internal static readonly Caption AlreadyInstalled = new Caption(
        "導入は完了しています。status で確認してください。",
        "Installation is complete. Run status to check the receiver.");
    internal static readonly Caption PreviousLan = new Caption(
        "前回指定したプライベートLANに接続してください。",
        "Connect to the previously selected private LAN.");
    internal static readonly Caption UninstallFolder = new Caption(
        "ZIPの展開先から uninstall を実行してください。",
        "Run uninstall from the extracted ZIP folder.");
    internal static readonly Caption SavedLocation = new Caption(
        "測定履歴と鍵を含む保存先: {0}",
        "Readings and keys saved in {0}");
    internal static readonly Caption CleanupWarning = new Caption(
        "受信機は削除されましたが、一部のファイルまたは登録が残りました。",
        "The receiver was removed, but some files or registrations remain.");
    internal static readonly Caption ResumeCommand = new Caption(
        "resume --accept-local-ca で初回設定を完了してください。",
        "Run resume --accept-local-ca to complete setup.");
    internal static readonly Caption NetworkCommand = new Caption(
        "networks で候補を確認し、lan IPv4 --accept-local-ca で1つ指定してください。",
        "Run networks to list addresses, then choose one with lan IPv4 --accept-local-ca.");
    internal static readonly Caption SwitchLan = new Caption(
        "別のLANに切り替えるには先に pc-only を実行してください。子機の再設定が必要になります。",
        "Run pc-only before switching to another LAN. You will need to reconfigure the nodes.");

    // Receiver and Windows shortcuts
    internal static readonly Caption DashboardName = new Caption(
        "TANOKAMI ダッシュボード",
        "TANOKAMI Dashboard");
    internal static readonly Caption NodeName = new Caption(
        "TANOKAMI 子機の接続設定",
        "TANOKAMI Node Setup");
    internal static readonly Caption WindowsBusy = new Caption(
        "Windowsの応答を待っています。少し待ってから再試行してください。",
        "Waiting for Windows. Please try again shortly.");
    internal static readonly Caption ShellBlocked = new Caption(
        "PowerShell 7.6 LTS以上で設定を実行できませんでした。組織の制限やセキュリティ設定を確認してください。",
        "PowerShell could not run setup. Check your organization’s policies and security settings.");
    internal static readonly Caption ReceiverPresent = new Caption(
        "このPCには受信機があります。既存の設定とデータを残しました。",
        "This PC already has a receiver. Existing settings and data were preserved.");
    internal static readonly Caption LinkedFolder = new Caption(
        "保存先がリンクになっています。通常のフォルダーを使用してください。",
        "The storage path is a link. Use a regular folder.");
    internal static readonly Caption InvalidSettings = new Caption(
        "既存の受信機設定を確認してください。保存内容は変更していません。",
        "Check the existing receiver settings. No saved data was changed.");
    internal static readonly Caption TrustRequired = new Caption(
        "証明書の許可が必要です。もう一度お試しください。",
        "You need to approve the certificate. Try again.");
    internal static readonly Caption LanBlocked = new Caption(
        "LANからの受信を許可できませんでした。Windowsの確認画面で許可してください。",
        "Could not enable LAN access. Approve the Windows prompt to continue.");
    internal static readonly Caption MatchInstall = new Caption(
        "導入したWindowsユーザーで、現在の版と同じセットアップから実行してください。",
        "Use the Windows account and installer version used for this installation.");
    internal static readonly Caption MissingLocalCertificate = new Caption(
        "この旧版にはPC専用の証明書がありません。設定は変更していません。",
        "This earlier version has no certificate for local access. Settings were left unchanged.");
    internal static readonly Caption Reconnect = new Caption(
        "選んだプライベートLANに接続し直してください。",
        "Reconnect to the selected private LAN.");
    internal static readonly Caption PortBusy = new Caption(
        "受信機を起動できません。ほかのアプリが通信ポート8443を使用していないか確認してください。",
        "The receiver could not start. Check whether another app is using port 8443.");
    internal static readonly Caption Unreachable = new Caption(
        "受信機に接続できません。ネットワークと証明書の許可を確認して再試行してください。",
        "Cannot reach the receiver. Check the network and certificate permissions, then try again.");
    internal static readonly Caption ReceiverName = new Caption(
        "TANOKAMI 受信機",
        "TANOKAMI Receiver");

    // Removal
    internal static readonly Caption LinkedPath = new Caption(
        "リンク先は変更できません。保存先を確認してください。",
        "Cannot change a linked location. Check the storage folder.");
    internal static readonly Caption OtherUninstaller = new Caption(
        "別のアンインストーラーがあります。保存先を確認してください。",
        "A different uninstaller is already present. Check the storage folder.");
    internal static readonly Caption ManualInstall = new Caption(
        "手動で設置した受信機は対象外です。",
        "This tool cannot remove a manually installed receiver.");
    internal static readonly Caption MissingReceiver = new Caption(
        "このユーザーの受信機は見つかりません。",
        "No receiver was found for this Windows account.");
    internal static readonly Caption MissingFiles = new Caption(
        "受信機のファイルがそろっていません。",
        "Some receiver files are missing.");
    internal static readonly Caption StopFailed = new Caption(
        "受信機を停止できません。自動起動を解除してサインインし直し、受信機を開かずに再試行してください。",
        "Could not stop the receiver. Disable automatic startup, sign in again and retry before opening the receiver.");
    internal static readonly Caption WaitForStop = new Caption(
        "受信機の終了を確認できません。少し待ってから再試行してください。",
        "Could not confirm the receiver has stopped. Wait a moment and try again.");
    internal static readonly Caption FirewallCancelled = new Caption(
        "通信許可の解除を中断しました。",
        "Removal of the network permission was interrupted.");
    internal static readonly Caption FirewallFailed = new Caption(
        "通信許可を解除できませんでした。Windowsの確認で許可して再試行してください。",
        "Could not remove the network permission. Approve the Windows prompt and try again.");
    internal static readonly Caption RemoveTrust = new Caption(
        "証明書の解除が必要です。確認画面で許可して再試行してください。",
        "Approve removal of the certificate in Windows and try again.");
    internal static readonly Caption UninstallerRemains = new Caption(
        "アンインストーラーが残りました。",
        "The uninstaller could not be removed.");
    internal static readonly Caption RemoveTitle = new Caption(
        "TANOKAMI  |  アンインストール",
        "TANOKAMI  |  Uninstall");
    internal static readonly Caption Windows = new Caption(
        "Windows 版",
        "Windows");
    internal static readonly Caption ReviewRemovalStep = new Caption(
        "01　内容の確認",
        "01    Review");
    internal static readonly Caption RemoveStep = new Caption(
        "02　受信機の削除",
        "02    Remove receiver");
    internal static readonly Caption CheckFilesStep = new Caption(
        "03　履歴の確認",
        "03    Saved files");
    internal static readonly Caption ConfirmRemoval = new Caption(
        "受信機をアンインストールしますか？",
        "Uninstall the receiver?");
    internal static readonly Caption RemovalInfo = new Caption(
        "子機からの受信を停止し、アプリと自動起動、専用の通信許可と証明書を削除します。",
        "This will stop receiving readings and remove the app, automatic startup, network permission and certificates created by TANOKAMI.");
    internal static readonly Caption RemovalNotice = new Caption(
        "測定履歴と子機の設定は残ります",
        "Readings and node settings will be kept");
    internal static readonly Caption RemovalDetails = new Caption(
        "完了後に保存先を開けます。再インストールすると新しい受信機として始まります。子機への書き込みが終わってから進めてください。",
        "You can open the saved folder afterwards. Reinstalling starts a new receiver. Wait for any USB flashing to finish before continuing.");
    internal static readonly Caption Uninstall = new Caption(
        "アンインストール",
        "Uninstall");
    internal static readonly Caption NothingToRemove = new Caption(
        "削除できる受信機がありません",
        "No receiver available to uninstall");
    internal static readonly Caption CheckCertificate = new Caption(
        "インストールの記録と専用証明書が一致するか確認してください。",
        "Check that the installation record matches the certificate.");
    internal static readonly Caption NoChanges = new Caption(
        "変更はありません",
        "No changes made");
    internal static readonly Caption UseAccount = new Caption(
        "受信機を設定したWindowsユーザーで開いてください。",
        "Open this tool with the Windows account used for setup.");
    internal static readonly Caption CleanupIncomplete = new Caption(
        "一部のファイルや登録が残りました",
        "Some files or registrations remain");
    internal static readonly Caption Removed = new Caption(
        "アンインストールが完了しました",
        "Uninstall complete");
    internal static readonly Caption Stopped = new Caption(
        "受信を停止しました。測定履歴と設定は次の場所に保存されています。",
        "The receiver has stopped. Your readings and settings are saved in the folder below.");
    internal static readonly Caption ProtectKeys = new Caption(
        "保存先には鍵が含まれます。共有しないでください。",
        "This folder contains keys. Keep it private.");
    internal static readonly Caption OpenFolder = new Caption(
        "保存先を開く",
        "Open folder");
    internal static readonly Caption Removing = new Caption(
        "受信機を取り外しています",
        "Uninstalling the receiver");
    internal static readonly Caption RemovalPrompt = new Caption(
        "Windowsの確認が表示されたら",
        "When Windows asks for confirmation");
    internal static readonly Caption RemovePermissions = new Caption(
        "通信許可と証明書の解除を確認してください。",
        "Confirm removal of the network permission and certificates.");
    internal static readonly Caption RemovalInterrupted = new Caption(
        "アンインストールを中断しました",
        "Uninstall interrupted");
    internal static readonly Caption CloseFiles = new Caption(
        "Windowsの許可と、受信機のファイルを開いているアプリがないか確認してください。",
        "Check Windows permissions and close any apps using the receiver files.");
    internal static readonly Caption ReadingsKept = new Caption(
        "測定履歴は残っています",
        "Your readings are still saved");
    internal static readonly Caption MayHaveStopped = new Caption(
        "受信が停止している場合があります。もう一度お試しください。",
        "The receiver may have stopped. Please try again.");

    // Updates
    internal static readonly Caption SetupInProgress = new Caption(
        "別の画面でセットアップが進行中です。",
        "Setup is already running in another window.");
    internal static readonly Caption FreshAccount = new Caption(
        "このユーザーにはすでに受信機があります。実機試験には未導入のWindowsユーザーを使用してください。",
        "This account already has a receiver. Use a Windows account without an existing installation for field testing.");
    internal static readonly Caption FieldInstalled = new Caption(
        "実機試験版は導入済みです。スタートメニューの［TANOKAMI］を開いてください。",
        "The field test version is already installed. Open TANOKAMI from the Start menu.");
    internal static readonly Caption UnknownPublisher = new Caption(
        "発行元を確認できません。公式の更新ファイルを再取得してください。",
        "Cannot verify the publisher. Download the official update again.");
    internal static readonly Caption UnknownVersion = new Caption(
        "更新元の版またはファイルを確認できません。保存先を削除せず、導入した配布版を確認してください。",
        "Could not verify the installed version or files. Keep the storage folder and check the original installer.");
    internal static readonly Caption CheckAccount = new Caption(
        "導入したWindowsユーザーと保存先を確認してください。",
        "Check the Windows account and installation folder.");
    internal static readonly Caption OriginalUser = new Caption(
        "この受信機を導入したユーザーで開いてください。",
        "Sign in with the Windows account used to install this receiver.");
    internal static readonly Caption OlderBuild = new Caption(
        "以前の版には更新できません。",
        "You cannot update to an earlier version.");
    internal static readonly Caption FileConflict = new Caption(
        "保存先に同名の {0} があります。別の場所に移してから更新してください。",
        "A file named {0} already exists in the destination. Move it elsewhere before updating.");
    internal static readonly Caption UnsupportedLayout = new Caption(
        "この版のファイル構成には対応していません。",
        "This version has an unsupported file layout.");
    internal static readonly Caption DatabaseBusy = new Caption(
        "データベースの終了を確認できません。元の受信機を起動し、正常に終了してから再試行してください。",
        "Could not confirm the database was closed. Start the original receiver, close it normally and try again.");
    internal static readonly Caption VerifyTimeout = new Caption(
        "データの確認が時間内に終わりませんでした。",
        "The data check timed out.");
    internal static readonly Caption IntegrityCheck = new Caption(
        "履歴の整合性を確認できないため、更新を中止しました。",
        "The update stopped because the saved readings could not be verified.");
    internal static readonly Caption UpdateLaunchFailed = new Caption(
        "更新した受信機の起動を確認できません。",
        "Could not verify that the updated receiver started.");
    internal static readonly Caption UpdateCommitted = new Caption(
        "更新は確定しました。ダッシュボードを開き直し、受信を確認してください。",
        "The update is installed. Reopen the dashboard and check for new readings.");
    internal static readonly Caption OldReceiverRunning = new Caption(
        "旧版が動いています。「はじめに.txt」の初回更新の手順で自動起動を一時的に外し、サインインし直してください。",
        "The previous version is running. Follow the first-update instructions in the bundled setup guide to temporarily disable automatic startup and sign in again.");
    internal static readonly Caption SignInAgain = new Caption(
        "旧版が動いています。自動起動を一時的に外してサインインし直し、受信機を開かずに再試行してください。",
        "The previous version is running. Temporarily disable automatic startup, sign in again and retry before opening the receiver.");
    internal static readonly Caption OtherOperation = new Caption(
        "ほかの操作が進行中です。USB書き込みや復元などが終わってから再試行してください。",
        "Wait for other operations, such as USB flashing or data recovery, to finish before retrying.");
    internal static readonly Caption CheckVersion = new Caption(
        "更新元をもう一度確認してください。",
        "Check the installed version and try again.");
    internal static readonly Caption FreeSpace = new Caption(
        "空き容量があと {0} MB 必要です。",
        "Free up another {0} MB to continue.");
    internal static readonly Caption CheckingUpdate = new Caption(
        "更新ファイルを確認しています",
        "Checking update files");
    internal static readonly Caption ProtectingData = new Caption(
        "データを保護しています",
        "Protecting saved data");
    internal static readonly Caption ReplacingFiles = new Caption(
        "アプリを入れ替えています",
        "Replacing application files");
    internal static readonly Caption CheckingStartup = new Caption(
        "起動を確認しています",
        "Checking startup");
    internal static readonly Caption ReceiverStopped = new Caption(
        "受信機が停止したため更新を中止しました。",
        "The receiver stopped. The update was cancelled.");
    internal static readonly Caption UpdateFailed = new Caption(
        "更新できませんでした。",
        "Could not update the receiver.");
    internal static readonly Caption RolledBack = new Caption(
        "{0} 前の版で受信を再開しました。",
        "{0} The previous version is receiving readings again.");
    internal static readonly Caption Resuming = new Caption(
        "受信を再開しています",
        "Resuming data collection");
    internal static readonly Caption RestartFailed = new Caption(
        "更新は確定しました。受信機の起動を確認できません。ダッシュボードを開き直してください。",
        "The update is installed, but startup could not be verified. Reopen the dashboard.");
    internal static readonly Caption InterruptedInstaller = new Caption(
        "中断した更新と同じセットアップを開いてください。",
        "Open the same installer that started the interrupted update.");
    internal static readonly Caption UpdateTitle = new Caption(
        "TANOKAMI  |  アプリの更新",
        "TANOKAMI  |  Update");
    internal static readonly Caption CheckUpdateStep = new Caption(
        "01　更新内容の確認",
        "01    Review");
    internal static readonly Caption UpdateStep = new Caption(
        "02　アプリの更新",
        "02    Update app");
    internal static readonly Caption ResumeStep = new Caption(
        "03　受信の再開",
        "03    Resume reception");
    internal static readonly Caption ConfirmUpdate = new Caption(
        "現在の環境を更新しますか？",
        "Update this installation?");
    internal static readonly Caption BuildChange = new Caption(
        "ビルド {0}  →  {1}　測定履歴と設定を引き継ぎます。",
        "Build {0} → {1}. Your readings and settings will be kept.");
    internal static readonly Caption UpdateNotice = new Caption(
        "更新中は受信が一時停止します",
        "Readings will pause during the update");
    internal static readonly Caption UpdateInfo = new Caption(
        "子機の電源は入れたままにしてください。USB書き込みやデータ復元が終わってから進めます。",
        "Leave nodes powered on. Wait for USB flashing or data restoration to finish before continuing.");
    internal static readonly Caption Update = new Caption(
        "現在の環境を更新",
        "Update now");
    internal static readonly Caption Later = new Caption(
        "あとで",
        "Later");
    internal static readonly Caption ReopenInstaller = new Caption(
        "保存先と空き容量を確認し、同じセットアップを開き直してください。",
        "Check the storage folder and available disk space, then reopen the same installer.");
    internal static readonly Caption RepairRequired = new Caption(
        "更新の修復が必要です",
        "The update needs repair");
    internal static readonly Caption UpdateIncomplete = new Caption(
        "更新を完了できませんでした",
        "The update could not finish");
    internal static readonly Caption ProtectHistory = new Caption(
        "測定履歴を保護するために",
        "Protect your readings");
    internal static readonly Caption KeepStorage = new Caption(
        "保存先を削除したり、アンインストールしたりしないでください。",
        "Do not delete the storage folder or uninstall the app.");
    internal static readonly Caption UpdatingApp = new Caption(
        "アプリを更新しています",
        "Updating the app");
    internal static readonly Caption StayPowered = new Caption(
        "更新が終わるまでPCの電源を切らないでください。",
        "Keep the PC on until the update finishes.");
    internal static readonly Caption Updating = new Caption(
        "更新中",
        "Updating…");
    internal static readonly Caption Updated = new Caption(
        "更新が完了しました",
        "Update complete");
    internal static readonly Caption BuildStarted = new Caption(
        "ビルド {0} で受信機を起動しました。",
        "The receiver is running build {0}.");
    internal static readonly Caption ReopenDashboard = new Caption(
        "ダッシュボードを開き直してください",
        "Reopen the dashboard");
    internal static readonly Caption CheckAfterUpdate = new Caption(
        "古いタブを閉じ、新しい画面で最終受信時刻を確認してください。子機の再登録は不要です。",
        "Close the old tab and check the latest reading time in the new dashboard. You do not need to register the nodes again.");
}
