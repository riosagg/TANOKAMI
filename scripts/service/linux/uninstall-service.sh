#!/bin/bash
# TANOKAMI の systemd サービスを解除する。

set -e

if [ "$(id -u)" -ne 0 ]; then
    echo "エラー: 管理者権限が必要です。sudo を付けて実行してください。" >&2
    exit 1
fi

if [ ! -f /etc/systemd/system/tanokami.service ]; then
    echo "サービス 'tanokami' は登録されていません"
    exit 0
fi

systemctl stop tanokami.service || true
systemctl disable tanokami.service || true
rm -f /etc/systemd/system/tanokami.service
systemctl daemon-reload

echo "解除しました: tanokami"
echo "データ（data/tanokami.db）は残っています。不要なら手動で削除してください。"
