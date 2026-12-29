#!/bin/bash
# TANOKAMI を Linux の systemd サービスとして登録する。
#
# 使い方:
#   sudo ./install-service.sh
#
# 解除:
#   sudo ./uninstall-service.sh
#
# ログ: journalctl -u tanokami -f

set -e

# 展開先（一般ユーザーが書き換えられる可能性がある）
SRC_DIR="$(cd "$(dirname "$0")" && pwd)"
UNIT_SRC="$SRC_DIR/tanokami.service"

# システムに配置する先（root 所有。一般ユーザーは書き換えられない）
# セキュリティレビュー指摘3: 展開先のバイナリをそのまま root で実行すると、
# 展開先を書き換えられる利用者が root 権限を得られてしまう。
INSTALL_DIR="/opt/tanokami"
SERVICE_USER="tanokami"
UNIT_DST="/etc/systemd/system/tanokami.service"

if [ "$(id -u)" -ne 0 ]; then
    echo "エラー: 管理者権限が必要です。sudo を付けて実行してください。" >&2
    echo "  sudo $0" >&2
    exit 1
fi

if [ ! -f "$SRC_DIR/tanokami" ]; then
    echo "エラー: tanokami が見つかりません。このスクリプトと同じフォルダに置いてください。" >&2
    exit 1
fi

# API キーが未設定なら、非ループバック待受は起動時に拒否される（指摘2）。
# ここで生成して /opt/tanokami/tanokami.env に root 所有で置く。
API_KEY_FILE="$INSTALL_DIR/tanokami.env"

# 専用ユーザー（指摘3）。既にあれば作らない。
if ! id -u "$SERVICE_USER" >/dev/null 2>&1; then
    useradd --system --no-create-home --shell /usr/sbin/nologin "$SERVICE_USER"
    echo "システムユーザー $SERVICE_USER を作成しました"
fi

# root 所有の場所へ配置する（展開先は使わない）
install -d -o root -g root -m 0755 "$INSTALL_DIR"
mkdir -p "$INSTALL_DIR/logs" "$INSTALL_DIR/data"
install -o root -g root -m 0755 "$SRC_DIR/tanokami" "$INSTALL_DIR/tanokami"
chown -R "$SERVICE_USER:$SERVICE_USER" "$INSTALL_DIR/data" "$INSTALL_DIR/logs"

# Create the credential file with its final permissions, including on upgrade.
umask 077
if [ -L "$API_KEY_FILE" ]; then
    echo "認証設定のシンボリックリンクは使用できません。" >&2
    exit 1
fi
if [ ! -e "$API_KEY_FILE" ]; then
    install -o root -g root -m 0600 /dev/null "$API_KEY_FILE"
fi
chown root:root "$API_KEY_FILE"
chmod 0600 "$API_KEY_FILE"
if ! grep -q '^TANOKAMI_ADMIN_KEY=.' "$API_KEY_FILE"; then
    GENERATED_KEY="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
    [ "${#GENERATED_KEY}" = 64 ] || exit 1
    printf '\nTANOKAMI_ADMIN_KEY=%s\n' "$GENERATED_KEY" >> "$API_KEY_FILE"
fi
echo "管理鍵と子機の設定ファイル: $API_KEY_FILE"

umask 022

# テンプレートのプレースホルダを置換
sed -e "s|__INSTALL_DIR__|$INSTALL_DIR|g" \
    -e "s|__SERVICE_USER__|$SERVICE_USER|g" "$UNIT_SRC" > "$UNIT_DST"

systemctl daemon-reload
systemctl enable tanokami.service
systemctl restart tanokami.service

echo "登録しました: $UNIT_DST"
echo "実行ファイル: $INSTALL_DIR/tanokami（root 所有）"
echo "実行ユーザー: $SERVICE_USER"
echo ""
echo "状態: systemctl status tanokami"
echo "ログ: journalctl -u tanokami -f"
echo "停止: sudo ./uninstall-service.sh"
echo ""
echo "ブラウザで http://localhost:8000/ を開いてください。"
