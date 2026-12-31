#!/bin/bash
# Personal, loopback-only installation. Also used by Install.command on macOS.
set -euo pipefail
umask 077
fail() {
    printf 'TANOKAMI: %s\n' "$*" >&2
    if [[ ${action:-} == --open ]]; then
        if [[ ${os:-} == Darwin ]]; then
            TANOKAMI_LAUNCH_ERROR="$*" osascript -e 'display alert "TANOKAMI" message (system attribute "TANOKAMI_LAUNCH_ERROR")' 2>/dev/null || :
        elif command -v notify-send >/dev/null; then notify-send TANOKAMI "$*" || :
        fi
    fi
    exit 1
}
usage() {
    echo 'CLI: ./install.sh check | install --accept-local-ca | open | shortcut | networks | lan [IPv4] --accept-local-ca | pc-only | status | upgrade | uninstall'
    echo '受信機の更新は upgrade（または update）。従来の --update は子機のUSB更新です。'
    echo 'Usage: ./install.sh [--install | --silent | --check | --trust | --upgrade | --lan [IPv4] | --lora | --update | --usb | --pc-only | --uninstall] [--accept-local-ca] [--no-open]'
    echo '初回はこのPCだけでHTTPSを使用。--lan は管理している自宅・農場のLANで実行してください。'
}
action= consent=0 launch=1 ip=
# Bare subcommands are terminal-only. Keep the existing flags and the macOS
# double-click path compatible, including --update for USB firmware.
case "${1:-}" in
    help|check|open|shortcut|networks|status|pc-only|upgrade|update|uninstall|install|lan)
        cmd=$1; shift
        launch=0
        if [[ $cmd == update ]]; then cmd=upgrade; fi
        case "$cmd" in
            install|lan)
                if [[ $cmd == lan && ${1:-} =~ ^[0-9.]+$ ]]; then ip=$1; shift; fi
                if [[ $# != 1 || $1 != --accept-local-ca ]]; then usage >&2; exit 2; fi
                consent=1; shift ;;
            *) if (( $# )); then usage >&2; exit 2; fi ;;
        esac
        set -- "--$cmd"
        ;;
esac
while (( $# )); do
    case "$1" in
        --help) usage; exit 0 ;;
        --accept-local-ca) consent=1 ;;
        --no-open) launch=0 ;;
        --check|--open|--shortcut|--status|--networks|--install|--silent|--uninstall|--trust|--upgrade|--lan|--lora|--update|--usb|--pc-only)
            if [[ -n $action ]]; then usage >&2; exit 2; fi
            action=$1
            if [[ $action == --lan && ${2:-} =~ ^[0-9.]+$ ]]; then ip=$2; shift; fi ;;
        *) usage >&2; exit 2 ;;
    esac
    shift
done
action=${action:---install}
if [[ $action == --silent ]]; then launch=0; fi
(( EUID != 0 )) || fail 'sudo を使わず、ログイン中の一般ユーザーで実行してください。'
[[ ${HOME:-} == /* && $HOME != / && -d $HOME && -O $HOME ]] || fail 'ホームフォルダーを確認してください。'
src=$(cd -P "$(dirname "$0")" && pwd)
os=$(uname -s)
url=https://127.0.0.1:8443
case "$os" in
    Linux)
        base="$HOME/.local/share/TANOKAMI"
        name=tanokami-local.service
        units="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
        [[ $units == /* ]] || fail 'XDG_CONFIG_HOME は絶対パスで指定してください。'
        systemctl --user show --property=Version >/dev/null ||
            fail 'ユーザー用systemdへの接続を確認してください。'
        ;;
    Darwin)
        base="$HOME/Library/Application Support/TANOKAMI"
        name=com.tanokami.local.plist
        units="$HOME/Library/LaunchAgents"
        domain="gui/$EUID"
        launchctl print "$domain" >/dev/null || fail 'macOSのデスクトップにサインインしてください。'
        ;;
    *) fail 'Linux と macOS に対応しています。' ;;
esac
root="$base/Receiver"
unit="$units/$name"
exists() { [[ -e $1 || -L $1 ]]; }
running() {
    if [[ $os == Linux ]]; then
        systemctl --user is-active --quiet "$name"
    else
        launchctl print "$domain/com.tanokami.local" 2>/dev/null | grep 'state = running' >/dev/null
    fi
}
stop() {
    if [[ $os == Linux ]]; then
        systemctl --user disable --now "$name"
    elif launchctl print "$domain/com.tanokami.local" >/dev/null 2>&1; then
        launchctl bootout "$domain/com.tanokami.local"
    fi
}
same_unit() {
    [[ -f $unit && ! -L $unit && -O $unit && -f $root/service && ! -L $root/service ]] &&
        cmp -s "$unit" "$root/service"
}
owned() {
    [[ -d $root && -O $root && ! -L $root && ! -L $base ]] && same_unit
}
healthy() {
    curl -q --cacert "$root/pc/ca.pem" --noproxy '*' -fs --max-time 3 "$url/api/v1/health" |
        grep -E '"ok"[[:space:]]*:[[:space:]]*true' >/dev/null
}
wait_for_pc() {
    for attempt in {1..30}; do
        if [[ -s $root/data/tanokami.db ]] && running && healthy; then return 0; fi
        sleep 0.5
    done
    return 1
}
start() {
    if [[ $os == Linux ]]; then
        systemctl --user daemon-reload
        systemctl --user enable --now "$name"
    else
        launchctl bootstrap "$domain" "$unit"
    fi
}
generate() { (cd "$root" && ./tanokami -personal-setup "$@"); }
ca="$root/pc/ca.pem"
nss="$HOME/.local/share/pki/nssdb"
if [[ -e $HOME/.pki/nssdb/cert9.db ]]; then nss="$HOME/.pki/nssdb"; fi
trust() {
    [[ ! -f $root/trusted ]] || return 0
    if (( ! consent )) && [[ -t 0 && $action != --silent ]]; then
        printf 'このユーザーのブラウザーにTANOKAMIの専用CAを登録しますか？他の対応アプリにも適用されます。 [y/N] '
        read -r reply || reply=
        if [[ $reply == y || $reply == Y ]]; then consent=1; fi
    fi
    if (( ! consent )); then
        echo 'CA登録は保留しました。登録する場合は ./install.sh --trust --accept-local-ca を実行してください。'
        return 0
    fi
    if [[ $os == Darwin ]]; then
        security add-trusted-cert -r trustRoot -p ssl -s 127.0.0.1 -k "$HOME/Library/Keychains/login.keychain-db" "$ca"
    else
        command -v certutil >/dev/null || fail 'NSSのcertutilが必要です。Ubuntuではlibnss3-toolsを導入し、同じコマンドを再実行してください。'
        mkdir -p "$nss"
        if [[ ! -f $nss/cert9.db ]]; then certutil -N -d "sql:$nss" --empty-password; fi
        nick="TANOKAMI-$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')"
        printf '%s\n%s\n' "$nss" "$nick" > "$root/nss-info"
        certutil -A -d "sql:$nss" -t 'C,,' -n "$nick" -i "$ca"
    fi
    touch "$root/trusted"
}
untrust() {
    [[ -f $root/trusted ]] || return 0
    if [[ $os == Darwin ]]; then
        security remove-trusted-cert "$ca"
    else
        { read -r nss; read -r nick; } < "$root/nss-info"
        [[ $nick =~ ^TANOKAMI-[0-9a-f]{24}$ ]] || fail '証明書名を確認してください。'
        # Compare the DER payload before removing our uniquely named entry.
        pem=$(certutil -L -d "sql:$nss" -n "$nick" -a)
        [[ $(printf '%s' "$pem" | tr -d '\r\n') == $(tr -d '\r\n' < "$ca") ]] || fail '登録した証明書と一致しません。'
        certutil -D -d "sql:$nss" -n "$nick"
    fi
    rm "$root/trusted"
}
open_browser() {
    if [[ $os == Darwin ]]; then
        open -a 'Google Chrome' "$1" 2>/dev/null || open -a 'Microsoft Edge' "$1" 2>/dev/null || return 1
    else
        for app in google-chrome google-chrome-stable chromium chromium-browser microsoft-edge; do
            if command -v "$app" >/dev/null; then
                "$app" "$1" </dev/null >/dev/null 2>&1 &
                return 0
            fi
        done
        return 1
    fi
}
# The installed launchers use a private copy of this script, never the ZIP.
# Record only shortcuts created by this installation. Keep foreign files intact.
title='TANOKAMI ダッシュボード'
assets="$root/dashboard"
menu_name=com.tanokami.dashboard.desktop
desktop_folder() {
    local dir="$HOME/Desktop"
    if [[ $os == Linux ]] && command -v xdg-user-dir >/dev/null; then
        dir=$(xdg-user-dir DESKTOP) || return 1
    fi
    [[ $dir == /* && $dir != "$HOME" && -d $dir && -O $dir ]] || return 1
    printf '%s\n' "$dir"
}
install_entry() {
    local kind=$1 path=$2 record="$assets/$1.path"
    if exists "$path"; then
        if [[ -f $record && ! -L $record && $(cat "$record") == "$path" ]]; then return 0; fi
        echo "同名の項目を残しました: $path" >&2
        return 1
    fi
    if exists "$record" && [[ ! -f $record || -L $record || $(cat "$record") != "$path" ]]; then
        echo "以前のアイコンの保存先を確認してください。" >&2
        return 1
    fi
    case "$kind" in
        app)
            mkdir "$path" || return 1
            cp -R "$assets/Contents" "$path/" || return 1 ;;
        alias) ln -s "$HOME/Applications/$title.app" "$path" || return 1 ;;
        *)
            (set -C; cat "$assets/dashboard.desktop" > "$path") || return 1
            chmod 700 "$path" || return 1
            if [[ $kind == desktop ]] && command -v gio >/dev/null; then
                gio set -t boolean "$path" metadata::trusted true 2>/dev/null || :
            fi ;;
    esac
    if ! exists "$record"; then (set -C; printf '%s\n' "$path" > "$record"); fi
}
install_shortcuts() {
    local dir script directory icon
    if [[ $os == Linux ]]; then [[ -s $src/dashboard.png ]] || return 1
    else [[ -s $src/dashboard.icns ]] || return 1; fi
    if exists "$assets"; then
        [[ -d $assets && ! -L $assets && -O $assets && -f $assets/installed ]] || return 1
    else
        mkdir "$assets" || return 1
        touch "$assets/installed" || return 1
    fi
    # Do not follow a pre-existing link when refreshing the launch script.
    script=$(mktemp "$assets/.launcher.XXXXXXXX") || return 1
    cp "$0" "$script" && chmod 700 "$script" && mv -f "$script" "$assets/launch.sh" || return 1
    if [[ $os == Linux ]]; then
        directory="${XDG_DATA_HOME:-$HOME/.local/share}/applications"
        [[ $directory == /* && $assets != *$'\n'* && $assets != *$'\r'* ]] || return 1
        mkdir -p "$directory" || return 1
        if ! exists "$assets/dashboard.png"; then
            (set -C; cat "$src/dashboard.png" > "$assets/dashboard.png") || return 1
        fi
        if ! exists "$assets/dashboard.desktop"; then
            # Desktop entry string escaping precedes Exec quote/field expansion.
            script=$(printf '%s' "$assets/launch.sh" | sed 's/[\\"$`]/\\&/g; s/\\/\\\\/g; s/%/%%/g') || return 1
            icon=$(printf '%s' "$assets/dashboard.png" | sed 's/\\/\\\\/g') || return 1
            (set -C; cat > "$assets/dashboard.desktop" <<ENTRY
[Desktop Entry]
Type=Application
Name=$title
Exec=/bin/bash -p "$script" open
Icon=$icon
Terminal=false
Categories=Utility;
ENTRY
            ) || return 1
        fi
        install_entry menu "$directory/$menu_name" || return 1
        if dir=$(desktop_folder); then
            install_entry desktop "$dir/$menu_name" || echo 'アプリ一覧から開けます。' >&2
        fi
    else
        mkdir -p "$HOME/Applications" || return 1
        if ! exists "$assets/Contents"; then
            mkdir "$assets/Contents" "$assets/Contents/MacOS" "$assets/Contents/Resources" || return 1
            cp "$src/dashboard.icns" "$assets/Contents/Resources/" || return 1
            cat > "$assets/Contents/Info.plist" <<'PLIST' || return 1
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.tanokami.dashboard</string>
<key>CFBundleName</key><string>TANOKAMI ダッシュボード</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleExecutable</key><string>Dashboard</string>
<key>CFBundleIconFile</key><string>dashboard.icns</string>
<key>CFBundleVersion</key><string>1</string>
<key>LSUIElement</key><true/>
</dict></plist>
PLIST
            cat > "$assets/Contents/MacOS/Dashboard" <<'APP' || return 1
#!/bin/bash -p
exec /bin/bash -p "$HOME/Library/Application Support/TANOKAMI/Receiver/dashboard/launch.sh" open
APP
            chmod 700 "$assets/Contents/MacOS/Dashboard" || return 1
        fi
        /usr/bin/plutil -lint "$assets/Contents/Info.plist" >/dev/null || return 1
        install_entry app "$HOME/Applications/$title.app" || return 1
        if dir=$(desktop_folder); then
            install_entry alias "$dir/$title.app" || echo 'ホームのアプリケーションから開けます。' >&2
        fi
    fi
    echo "起動アイコン: $title"
}
remove_shortcuts() {
    local kind record path
    [[ -d $assets && ! -L $assets && -f $assets/installed ]] || return 0
    for kind in menu desktop alias app; do
        record="$assets/$kind.path"
        [[ -f $record && ! -L $record ]] || continue
        path=$(cat "$record") || continue
        exists "$path" || continue
        case "$kind" in
            menu|desktop)
                [[ $path == /*/"$menu_name" && -f $path && -O $path && ! -L $path ]] &&
                    cmp -s "$assets/dashboard.desktop" "$path" && rm "$path" && continue ;;
            alias)
                [[ $path == "$HOME/Desktop/$title.app" && -L $path &&
                   $(readlink "$path") == "$HOME/Applications/$title.app" ]] && rm "$path" && continue ;;
            app)
                [[ $path == "$HOME/Applications/$title.app" && -d $path && -O $path && ! -L $path &&
                   -z $(find "$path" ! -type d ! -type f -print -quit) ]] &&
                    diff -rq "$assets/Contents" "$path/Contents" >/dev/null &&
                    [[ -z $(find "$path" -mindepth 1 -maxdepth 1 ! -name Contents -print -quit) ]] &&
                    mv "$path" "$assets/removed-dashboard" && continue ;;
        esac
        echo "変更されたか削除できないため残しました: $path" >&2
    done
}

connect_lan() {
    [[ -f $root/trusted ]] || fail 'LANの開始には、このPCの専用CAの登録が必要です。'
    if [[ $action == --usb && ! -f $root/lan/enabled ]]; then fail '先に ./install.sh --lan を実行してください。'; fi
    host=$(generate lan -lan-ip "$ip")
    local created=0
    if [[ $action == --lan && ! -f $root/lan/enabled ]]; then
        touch "$root/lan/enabled"
        created=1
    fi
    [[ -f $root/lan/enabled ]] || fail '先に ./install.sh --lan を実行してください。'
    for attempt in {1..12}; do
        if [[ $(curl -q --cacert "$root/lan/ca.pem" --noproxy '*' -fs --max-time 2 "https://$host:8443/health") == ready ]]; then
            echo "子機からの受信先 https://$host:8443/ （同じサブネットの測定送信のみ）"
            if (( launch )); then
                generate usb
                open_browser "$root/usb-launch.html" || fail 'ChromeまたはEdgeで保存先の usb-launch.html を30分以内に開いてください。'
            fi
            return 0
        fi
        sleep 0.5
    done
    if (( created )); then rm "$root/lan/enabled"; fi
    fail 'LAN受信を確認できません。接続先とTCP 8443の使用状況を確認してください。'
}
finish() {
    echo "TANOKAMI  $url/"
    echo "管理鍵の保存先: $root/admin.key"
    trust
    if [[ $action == --lan || $action == --usb ]]; then
        connect_lan
    elif [[ $action == --lora || $action == --update ]]; then
        [[ -f $root/trusted ]] || fail '先にこのPCの専用CAを登録してください。'
        if (( launch )); then
            generate "${action#--}"
            open_browser "$root/usb-launch.html" || fail '保存先の usb-launch.html を30分以内にChromeまたはEdgeで開いてください。'
        fi
    elif (( launch )) && [[ -f $root/trusted ]]; then
        open_browser "$url/" || echo 'ブラウザーで上記のURLを開いてください。'
    fi
}
prepare_https() {
    if ! exists "$root/pc"; then generate pc; fi
    if ! exists "$root/device-hashes.json"; then (set -C; echo '{}' > "$root/device-hashes.json"); fi
cat > "$root/start.sh" <<'RUN'
#!/bin/bash -p
set -eu
umask 077
cd -P "$(dirname "$0")"
for name in "${!TANOKAMI_@}"; do unset "$name"; done
[[ -f admin.key && -O admin.key && ! -L admin.key ]] || exit 1
IFS= read -r TANOKAMI_ADMIN_KEY < admin.key
[[ $TANOKAMI_ADMIN_KEY =~ ^[0-9a-f]{64}$ ]] || exit 1
export TANOKAMI_ADMIN_KEY TANOKAMI_SEED_DEMO=0 TANOKAMI_DATA_DIR="$PWD/data"
export TANOKAMI_PERSONAL="$PWD"
TANOKAMI_DEVICE_KEY_HASHES=$(cat device-hashes.json)
export TANOKAMI_DEVICE_KEY_HASHES
exec "$PWD/tanokami" -addr 127.0.0.1:8443 -tls-cert pc/server.pem -tls-key pc/server.key -db "$PWD/data/tanokami.db"
RUN
chmod 700 "$root/start.sh"
}
if [[ $action == --open ]]; then
    owned || fail '受信機の登録とインストール先を確認してください。'
    [[ -f $root/trusted ]] || fail '展開先で ./install.sh --trust を実行して専用CAを登録してください。'
    if ! running; then
        if [[ $os == Linux ]]; then
            systemctl --user start "$name" || running || fail '受信機を起動できませんでした。'
        elif launchctl print "$domain/com.tanokami.local" >/dev/null 2>&1; then
            launchctl kickstart "$domain/com.tanokami.local" || running || fail '受信機を起動できませんでした。'
        else
            launchctl bootstrap "$domain" "$unit" || running || fail '受信機を起動できませんでした。'
        fi
    fi
    wait_for_pc || fail '受信機の応答を確認できません。展開先で ./install.sh status を実行してください。'
    if ! open_browser "$url/"; then
        if [[ $os == Darwin ]]; then open "$url/" || fail "ブラウザーで $url/ を開いてください。"
        else xdg-open "$url/" || fail "ブラウザーで $url/ を開いてください。"; fi
    fi
    exit 0
fi
if [[ $action == --shortcut ]]; then
    owned && [[ -s $root/pc/ca.pem ]] || fail '導入済みのHTTPS受信機を確認してください。'
    install_shortcuts || fail 'アイコンを追加できません。展開先と書き込み権限を確認してください。'
    exit 0
fi
if [[ $action == --networks ]]; then
    [[ -x $src/tanokami && ! -L $src/tanokami ]] || fail '展開した受信機本体を確認してください。'
    exec "$src/tanokami" -personal-setup networks
fi
if [[ $action == --status ]]; then
    owned && running && healthy || fail '導入状態と受信機の起動を確認してください。'
    echo "稼働中  $url/"
    if [[ -f $root/lan/enabled ]]; then
        host=$(generate lan)
        [[ $(curl -q --cacert "$root/lan/ca.pem" --noproxy '*' -fs --max-time 3 "https://$host:8443/health") == ready ]] ||
            fail 'LAN受信を確認できません。'
        echo "LAN  https://$host:8443/"
    else
        curl -q --cacert "$ca" --noproxy '*' -fsD - -o /dev/null --max-time 3 "$url/api/v1/health" |
            grep -i '^X-Tanokami-Scope: pc' >/dev/null || fail 'PC専用への切り替えを確認してください。'
        echo 'PCのみ'
    fi
    exit 0
fi

if [[ $action == --uninstall ]]; then
    [[ -d $root && -O $root && ! -L $root && ! -L $base ]] && same_unit ||
        fail 'このインストーラーの登録を確認できません。ファイルは変更していません。'
    saved="$base/Saved-$(date +%Y%m%d-%H%M%S)-$$"
    if exists "$saved"; then fail '退避先を確認してください。'; fi
    untrust
    stop
    if running; then fail '受信機がまだ動いています。'; fi
    rm -f "$root/usb-session" "$root/usb-launch.html" "$root/lan/enabled"
    mv "$root" "$saved"
    if ! rm "$unit"; then mv "$saved" "$root"; exit 1; fi
    assets="$saved/dashboard"
    remove_shortcuts
    if [[ $os == Linux ]]; then systemctl --user daemon-reload; fi
    echo "自動起動を解除しました。測定履歴と鍵を含む保存先: $saved"
    exit 0
fi

if [[ $action == --pc-only ]]; then
    owned || fail '導入済みの受信機を確認してください。'
    rm -f "$root/lan/enabled" "$root/usb-session" "$root/usb-launch.html"
    for attempt in {1..12}; do
        if curl -q --cacert "$ca" --noproxy '*' -fsD - -o /dev/null --max-time 2 "$url/api/v1/health" | grep -i '^X-Tanokami-Scope: pc' >/dev/null; then
            echo 'LAN受信を停止しました。'
            exit 0
        fi
        sleep 0.5
    done
    fail 'LANの停止状態を確認してください。'
fi
# Old local HTTP installations need the same staged DB checks as HTTPS.
legacy_http=0
if [[ $action == --upgrade || $action == --lan || $action == --lora ]] &&
    owned && ! exists "$root/pc" && [[ -f $root/start.sh && -O $root/start.sh && ! -L $root/start.sh ]] &&
    grep -Fq '127.0.0.1:8000' "$root/start.sh"; then
    legacy_http=1
fi
if [[ $action == --upgrade || $legacy_http == 1 ]]; then
    pending="$root/.db-pending"
    if exists "$pending"; then fail '前回の更新が未確定です。DBと退避先を確認してください。'; fi
    if (( legacy_http )); then
        healthy_http() {
            running && curl -q --noproxy '*' -fs --max-time 3 http://127.0.0.1:8000/api/v1/health |
                grep -E '"ok"[[:space:]]*:[[:space:]]*true' >/dev/null
        }
        healthy_http || fail '旧版のHTTP受信機の起動状態を確認してください。'
        if (exec 3<>/dev/tcp/127.0.0.1/8443) 2>/dev/null; then fail 'ポート8443は使用中です。'; fi
        had_hashes=0
        if exists "$root/device-hashes.json"; then
            [[ -f $root/device-hashes.json && -O $root/device-hashes.json && ! -L $root/device-hashes.json ]] ||
                fail '子機の鍵の保存先を確認してください。'
            had_hashes=1
        fi
    else
        owned && healthy || fail 'このインストーラーで導入したHTTPS受信機を確認してください。'
    fi
    [[ -f $root/tanokami && ! -L $root/tanokami && -x $src/tanokami && ! -L $src/tanokami ]] || fail '本体を確認してください。'
    "$src/tanokami" -version >/dev/null
    if (( ! legacy_http )) && cmp -s "$src/tanokami" "$root/tanokami"; then
        install_shortcuts || fail 'アイコンを追加できません。展開先を確認してください。'
        echo '同じ版が導入済みです。'; exit 0
    fi
    db="$root/data/tanokami.db"
    [[ -d $root/data && ! -L $root/data && -O $root/data && -f $db && ! -L $db && -O $db && -s $db ]] ||
        fail '現在の測定DBを確認してください。'
    archive=$(mktemp -d "$root/receiver-backup.XXXXXXXX")
    marker=$(basename "$archive")
    [[ $marker =~ ^receiver-backup\.[a-zA-Z0-9]{8}$ ]] || fail '退避先を確認してください。'
    cp "$src/tanokami" "$archive/new"
    chmod 700 "$archive/new"
    cp "$root/tanokami" "$archive/old"
    if (( legacy_http )); then cp "$root/start.sh" "$archive/start.sh"; fi
    # Keep the original DB and executable together, and never undo a
    # promoted DB after reception starts.
    space=$(df -Pk "$root" | awk 'END {print $4}')
    size=$(wc -c < "$db")
    [[ $space =~ ^[0-9]+$ ]] && (( space > 3 * (size / 1024 + 1) + 131072 )) ||
        fail 'DBを移行するための空き容量を確認してください。'
    [[ $(df -Pk "$root" | awk 'END {print $1}') == "$(df -Pk "$root/data" | awk 'END {print $1}')" ]] ||
        fail '測定DBと退避先を同じドライブに置いてください。'
    no_journal() {
        ! exists "$db-wal" && ! exists "$db-shm" && ! exists "$db-journal"
    }
    stop
    restore_previous() {
        trap - EXIT
        if exists "$archive/committed"; then
            fail '更新は確定済みです。新しいDBを保持したまま受信機の起動状態を確認してください。'
        fi
        if exists "$pending" && [[ $(cat "$pending") == "$marker" ]]; then
            if running; then stop || fail '受信機を停止できません。DBは退避先に残っています。'; fi
            no_journal || fail 'DBの書き込み状態を確認してください。退避先はそのままです。'
            mv "$archive/old.db" "$db"
            mv "$archive/old" "$root/tanokami"
            if (( legacy_http )); then
                cp "$archive/start.sh" "$root/start.sh"
                if exists "$root/pc"; then mv "$root/pc" "$archive/pc"; fi
                if (( ! had_hashes )) && exists "$root/device-hashes.json"; then
                    mv "$root/device-hashes.json" "$archive/device-hashes.json"
                fi
            fi
            mv "$pending" "$archive/rolled-back"
        fi
        start
        if (( legacy_http )); then
            for attempt in {1..30}; do
                if healthy_http; then break; fi
                sleep 0.5
            done
            healthy_http || fail '旧版のHTTP受信機を再起動できません。退避先を確認してください。'
        else
            wait_for_pc || fail '旧版の再起動を確認できません。'
        fi
        fail '移行または起動の確認に失敗したため、旧版と元のDBで再開しました。'
    }
    trap restore_previous EXIT
    no_journal || fail 'DBの書き込みが残っています。停止状態を確認してください。'
    cp "$db" "$archive/old.db"
    "$archive/new" -db "$db" -migrate-db-to "$archive/new.db"
    no_journal
    cmp -s "$db" "$archive/old.db"
    (set -C; printf '%s' "$marker" > "$pending")
    mv "$archive/new" "$root/tanokami"
    mv "$archive/new.db" "$db"
    if (( legacy_http )); then prepare_https; fi
    start
    wait_for_pc
    # Confirm the maintenance process, not a previous server on the same port.
    curl -q --cacert "$root/pc/ca.pem" --noproxy '*' -fs --max-time 5 -D "$archive/headers" -o /dev/null "$url/"
    tr -d '\r' < "$archive/headers" | grep -Fxi "X-Tanokami-Probe: $marker" >/dev/null
    mv "$pending" "$archive/committed"
    trap - EXIT
    resumed=0
    for attempt in {1..30}; do
        if curl -q --cacert "$root/pc/ca.pem" --noproxy '*' -fs --max-time 3 -o /dev/null "$url/api/v1/settings"; then resumed=1; break; fi
        sleep 0.5
    done
    (( resumed )) || fail '更新は確定済みです。新しいDBを保持したまま起動状態を確認してください。'
    echo "HTTPS受信機を更新しました。旧版とDBの保存先: $archive"
    install_shortcuts || echo "起動アイコンを作成できませんでした。./install.sh shortcut で再試行してください。" >&2
    if [[ $action == --upgrade ]]; then exit 0; fi
fi
if [[ $action == --trust || $action == --usb || $action == --update || ( ( $action == --lan || $action == --lora ) && -d $root ) ]]; then
    owned || fail '導入済みの受信機を確認してください。'
    healthy || fail 'HTTPSで受信機を確認できません。'
    if [[ $action == --lora || $action == --update ]]; then
        cmp -s "$src/tanokami" "$root/tanokami" || fail '配布版が異なります。先に新しいZIPの展開先で ./install.sh --upgrade を実行してください。'
    fi
    finish
    exit 0
fi

for tool in curl od tr; do command -v "$tool" >/dev/null || fail "$tool が必要です。"; done
[[ -x $src/tanokami && -f $src/tanokami && ! -L $src/tanokami ]] ||
    fail '同じフォルダーの tanokami 本体と実行権限を確認してください。'
"$src/tanokami" -version >/dev/null || fail 'このOS・CPU用の受信機を確認してください。'
[[ ! -L $base ]] || fail '保存先のリンクは使用できません。'
if exists "$root" || exists "$unit"; then fail '既存の受信機または自動起動設定があります。上書きしません。'; fi
if [[ $os == Linux ]]; then
    if systemctl --user cat "$name" >/dev/null 2>&1 || exists /etc/systemd/system/tanokami.service; then
        fail '既存のサービスを確認してください。'
    fi
else
    if exists "$units/com.tanokami.agent.plist" || launchctl print "$domain/com.tanokami.local" >/dev/null 2>&1; then
        fail '既存のLaunchAgentを確認してください。'
    fi
    [[ -f $src/com.tanokami.agent.plist && ! -L $src/com.tanokami.agent.plist ]] || fail 'plist がありません。'
fi
if (exec 3<>/dev/tcp/127.0.0.1/8443) 2>/dev/null; then fail 'ポート8443は使用中です。'; fi
if [[ $action == --check ]]; then echo '新規導入の前提条件を確認しました。'; exit 0; fi

mkdir -p "$base" "$units"
mkdir "$root" || fail '保存先を作成できません。'
registered=0
rollback() {
    local result=$?
    trap - EXIT
    if (( registered )); then
        same_unit && stop && rm "$unit" || { echo '自動起動の登録と保存先を確認してください。' >&2; exit 1; }
        if [[ $os == Linux ]]; then systemctl --user daemon-reload; fi
    fi
    local saved="$base/Incomplete-$(date +%Y%m%d-%H%M%S)-$$"
    if ! exists "$saved"; then mv "$root" "$saved"; fi
    echo "導入できませんでした。保存先とログを確認してください: $base" >&2
    exit "$result"
}
trap rollback EXIT
mkdir "$root/data" "$root/logs"
cp "$src/tanokami" "$root/tanokami"
chmod 700 "$root/tanokami"
key=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
[[ $key =~ ^[0-9a-f]{64}$ ]] || fail '管理鍵を作成できません。'
printf '%s\n' "$key" > "$root/admin.key"
unset key
prepare_https
if [[ $os == Linux ]]; then
    cat > "$root/service" <<'UNIT'
[Unit]
Description=TANOKAMI local receiver

[Service]
ExecStart="%h/.local/share/TANOKAMI/Receiver/start.sh"
Restart=on-failure
RestartSec=10
UMask=0077
NoNewPrivileges=true

[Install]
WantedBy=default.target
UNIT
else
    cp "$src/com.tanokami.agent.plist" "$root/service"
    change() { /usr/bin/plutil -replace "$1" -string "$2" "$root/service"; }
    change Label com.tanokami.local
    change ProgramArguments.0 "$root/start.sh"
    change WorkingDirectory "$root"
    change StandardOutPath "$root/logs/tanokami.out.log"
    change StandardErrorPath "$root/logs/tanokami.err.log"
    change EnvironmentVariables.TANOKAMI_DATA_DIR "$root/data"
    /usr/bin/plutil -lint "$root/service" >/dev/null
fi
# Do not replace an existing registration, even if another setup raced us.
(set -C; cat "$root/service" > "$unit")
registered=1
start
wait_for_pc || fail 'HTTPS起動を確認できません。'
trap - EXIT
install_shortcuts || echo "起動アイコンを作成できませんでした。./install.sh shortcut で再試行してください。" >&2
finish
