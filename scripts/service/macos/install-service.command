#!/bin/bash
# TANOKAMI を macOS のログオン時に自動起動するよう登録する。
#
# 使い方: このファイルをダブルクリックするか、ターミナルで
#   ./install-service.command
#
# 解除: uninstall-service.command

set -e
if [ "$(id -u)" -eq 0 ]; then
    echo "ログイン中の一般ユーザーで登録してください。" >&2
    exit 1
fi


# このスクリプトがあるディレクトリ（= tanokami と同じ場所）を絶対パスで得る
INSTALL_DIR="$(cd "$(dirname "$0")" && pwd)"
LABEL="com.tanokami.agent"
PLIST_SRC="$INSTALL_DIR/$LABEL.plist"
PLIST_DST="$HOME/Library/LaunchAgents/$LABEL.plist"

if [ ! -f "$INSTALL_DIR/tanokami" ]; then
    echo "エラー: tanokami が見つかりません。このスクリプトと同じフォルダに置いてください。" >&2
    exit 1
fi

# 実行権限を付ける（ダウンロード直後は付いていないことがある）
chmod +x "$INSTALL_DIR/tanokami"

umask 077
mkdir -p "$INSTALL_DIR/logs" "$INSTALL_DIR/data" "$HOME/Library/LaunchAgents"
stage="$(mktemp "$HOME/Library/LaunchAgents/.tanokami.XXXXXXXX")"
trap 'rm -f "$stage"' EXIT
if [ -f "$PLIST_DST" ]; then
    cp "$PLIST_DST" "$stage"
else
    cp "$PLIST_SRC" "$stage"
    /usr/bin/plutil -replace EnvironmentVariables.TANOKAMI_DATA_DIR -string "$INSTALL_DIR/data" "$stage"
fi
/usr/bin/plutil -replace ProgramArguments.0 -string "$INSTALL_DIR/tanokami" "$stage"
/usr/bin/plutil -replace WorkingDirectory -string "$INSTALL_DIR" "$stage"
/usr/bin/plutil -replace StandardOutPath -string "$INSTALL_DIR/logs/tanokami.out.log" "$stage"
/usr/bin/plutil -replace StandardErrorPath -string "$INSTALL_DIR/logs/tanokami.err.log" "$stage"
chmod 600 "$stage"

launchctl unload "$PLIST_DST" 2>/dev/null || true
mv -f "$stage" "$PLIST_DST"
launchctl load "$PLIST_DST"

echo "登録しました: $PLIST_DST"
echo "実行ファイル: $INSTALL_DIR/tanokami"
echo ""
echo "状態: launchctl list | grep $LABEL"
echo "停止: uninstall-service.command"
echo ""
echo "ブラウザで http://localhost:8000/ を開いてください。"
