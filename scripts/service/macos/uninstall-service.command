#!/bin/bash
# TANOKAMI の macOS 自動起動を解除する。

set -e

LABEL="com.tanokami.agent"
PLIST_DST="$HOME/Library/LaunchAgents/$LABEL.plist"

if [ ! -f "$PLIST_DST" ]; then
    echo "タスク '$LABEL' は登録されていません"
    exit 0
fi

launchctl unload "$PLIST_DST" 2>/dev/null || true
rm -f "$PLIST_DST"
echo "解除しました: $LABEL"
echo "データ（data/tanokami.db）は残っています。不要なら手動で削除してください。"
