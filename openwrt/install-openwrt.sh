#!/bin/sh
# NekoBox OpenWrt One-Click Installer & Updater
# Usage: sh -c "$(curl -fsSL https://raw.githubusercontent.com/whypuss/nekobox/main/openwrt/install-openwrt.sh)"
set -eu

REPO="${REPO:-whypuss/nekobox}"
VERSION="${1:-latest}"

echo "=========================================="
echo "  NekoBox OpenWrt 一鍵安裝 / 升級腳本"
echo "=========================================="

UNAME_M="$(uname -m)"
case "$UNAME_M" in
  x86_64|amd64)
    GO_ARCH="amd64"
    OPKG_ARCH="x86_64"
    ;;
  aarch64|arm64)
    GO_ARCH="arm64"
    OPKG_ARCH="aarch64_generic"
    ;;
  armv7l|armv7*)
    GO_ARCH="armv7"
    OPKG_ARCH="arm_cortex-a7"
    ;;
  *)
    echo "錯誤: 不支援的路由器架構 ($UNAME_M)，目前支援 x86_64 / aarch64 / armv7l。" >&2
    exit 1
    ;;
esac

if [ "$VERSION" = "latest" ]; then
  TAG="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
else
  TAG="$VERSION"
fi
[ -n "$TAG" ] || { echo "錯誤: 無法取得最新版本號" >&2; exit 1; }
VER="${TAG#v}"

echo "[1/4] 目標版本: ${TAG} (架構: ${GO_ARCH} / ${OPKG_ARCH})"

# Ensure kmod-tun & ca-bundle are present on OpenWrt
if command -v opkg >/dev/null 2>&1; then
  if ! opkg list-installed 2>/dev/null | grep -q '^kmod-tun '; then
    echo "[2/4] 安裝 kmod-tun 與 ca-bundle..."
    opkg update >/dev/null 2>&1 || true
    opkg install kmod-tun ca-bundle >/dev/null 2>&1 || true
  fi
elif command -v apk >/dev/null 2>&1; then
  apk add --no-cache kmod-tun ca-bundle >/dev/null 2>&1 || true
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

TAR_NAME="nekobox-openwrt-${VER}-linux-${GO_ARCH}.tar.gz"
DL_URL="https://github.com/${REPO}/releases/download/${TAG}/${TAR_NAME}"
SUMS_URL="https://github.com/${REPO}/releases/download/${TAG}/SHA256SUMS.txt"

echo "[3/4] 下載 ${TAR_NAME} ..."
curl -fL --progress-bar "$DL_URL" -o "${TMP_DIR}/${TAR_NAME}"

if curl -fsSL "$SUMS_URL" -o "${TMP_DIR}/SHA256SUMS.txt" 2>/dev/null && command -v sha256sum >/dev/null 2>&1; then
  WANT_SHA="$(grep " ${TAR_NAME}\$" "${TMP_DIR}/SHA256SUMS.txt" | awk '{print $1}' | head -n 1)"
  if [ -n "$WANT_SHA" ]; then
    GOT_SHA="$(sha256sum "${TMP_DIR}/${TAR_NAME}" | awk '{print $1}')"
    if [ "$WANT_SHA" != "$GOT_SHA" ]; then
      echo "錯誤: SHA-256 校驗失敗! 預期=$WANT_SHA 實際=$GOT_SHA" >&2
      exit 1
    fi
    echo "SHA-256 校驗通過: ${GOT_SHA}"
  fi
fi

echo "[4/4] 安裝並啟動 procd 服務..."
[ -x /etc/init.d/nekobox ] && /etc/init.d/nekobox stop 2>/dev/null || true

tar -xzf "${TMP_DIR}/${TAR_NAME}" -C "$TMP_DIR"
mkdir -p /usr/bin /etc/init.d /etc/nekobox /usr/share/nekobox \
         /usr/share/luci/menu.d /usr/share/rpcd/acl.d /www/luci-static/resources/view

cp "${TMP_DIR}/nekobox" /usr/bin/nekobox
chmod 0755 /usr/bin/nekobox
cp "${TMP_DIR}/nekobox.init" /etc/init.d/nekobox
chmod 0755 /etc/init.d/nekobox
[ -f "${TMP_DIR}/yacd.zip" ] && cp "${TMP_DIR}/yacd.zip" /usr/share/nekobox/yacd.zip
[ -f "${TMP_DIR}/luci-app-nekobox.json" ] && cp "${TMP_DIR}/luci-app-nekobox.json" /usr/share/luci/menu.d/luci-app-nekobox.json
[ -f "${TMP_DIR}/luci-app-nekobox-acl.json" ] && cp "${TMP_DIR}/luci-app-nekobox-acl.json" /usr/share/rpcd/acl.d/luci-app-nekobox.json
[ -f "${TMP_DIR}/nekobox-luci.js" ] && cp "${TMP_DIR}/nekobox-luci.js" /www/luci-static/resources/view/nekobox.js

rm -rf /tmp/luci-indexcache /tmp/luci-modulecache 2>/dev/null || true
/etc/init.d/nekobox enable
/etc/init.d/nekobox restart

LAN_IP="$(uci get network.lan.ipaddr 2>/dev/null || ip -4 addr show br-lan 2>/dev/null | awk '/inet /{print $2}' | cut -d/ -f1 | head -n 1 || echo "192.168.1.1")"
echo ""
echo "=========================================="
echo "  NekoBox ${TAG} 安裝完成！"
echo "  網頁管理介面: http://${LAN_IP}:19850"
echo "  LuCI 選單路徑: 服務 (Services) -> NekoBox"
echo "  設定檔目錄:   /etc/nekobox"
echo "=========================================="
