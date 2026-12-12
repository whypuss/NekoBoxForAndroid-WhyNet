#!/usr/bin/env bash
# Builds a standard OpenWrt opkg-compatible .ipk package without requiring the OpenWrt SDK.
# Usage: bash openwrt/build-ipk.sh <version> <opkg_arch> <binary_path> <yacd_zip> <output_ipk>
set -euo pipefail

VER="$1"
ARCH="$2"
BIN_PATH="$3"
YACD_ZIP="$4"
OUT_IPK="$5"

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

mkdir -p "$WORK/data/usr/bin" \
         "$WORK/data/etc/init.d" \
         "$WORK/data/etc/nekobox" \
         "$WORK/data/usr/share/nekobox" \
         "$WORK/data/usr/share/luci/menu.d" \
         "$WORK/data/usr/share/rpcd/acl.d" \
         "$WORK/data/www/luci-static/resources/view" \
         "$WORK/control"

cp "$BIN_PATH" "$WORK/data/usr/bin/nekobox"
chmod 0755 "$WORK/data/usr/bin/nekobox"

cp "$ROOT_DIR/openwrt/nekobox.init" "$WORK/data/etc/init.d/nekobox"
chmod 0755 "$WORK/data/etc/init.d/nekobox"

if [ -f "$YACD_ZIP" ]; then
  cp "$YACD_ZIP" "$WORK/data/usr/share/nekobox/yacd.zip"
  chmod 0644 "$WORK/data/usr/share/nekobox/yacd.zip"
fi

cp "$ROOT_DIR/openwrt/luci-app-nekobox.json" "$WORK/data/usr/share/luci/menu.d/luci-app-nekobox.json"
cp "$ROOT_DIR/openwrt/luci-app-nekobox-acl.json" "$WORK/data/usr/share/rpcd/acl.d/luci-app-nekobox.json"
cp "$ROOT_DIR/openwrt/nekobox-luci.js" "$WORK/data/www/luci-static/resources/view/nekobox.js"

INSTALLED_SIZE="$(du -sk "$WORK/data" | awk '{print $1}')"

cat > "$WORK/control/control" <<EOF
Package: nekobox
Version: ${VER}-1
Depends: kmod-tun, ca-bundle
Section: net
Architecture: ${ARCH}
Installed-Size: ${INSTALLED_SIZE}
Maintainer: whypuss <https://github.com/whypuss/nekobox>
Description: NekoBox tri-core proxy router client (sing-box + Xray-core + Mihomo) with WhyNet, MASQUE, Snell v4-v6, NaiveProxy H2/H3, and built-in Liquid Glass Web UI on port 19850.
EOF

cat > "$WORK/control/postinst" <<'EOF'
#!/bin/sh
[ -n "${IPKG_INSTROOT}" ] && exit 0
/etc/init.d/nekobox enable 2>/dev/null || true
/etc/init.d/nekobox restart 2>/dev/null || true
rm -rf /tmp/luci-indexcache /tmp/luci-modulecache 2>/dev/null || true
exit 0
EOF
chmod 0755 "$WORK/control/postinst"

cat > "$WORK/control/prerm" <<'EOF'
#!/bin/sh
[ -n "${IPKG_INSTROOT}" ] && exit 0
/etc/init.d/nekobox stop 2>/dev/null || true
/etc/init.d/nekobox disable 2>/dev/null || true
exit 0
EOF
chmod 0755 "$WORK/control/prerm"

printf "2.0\n" > "$WORK/debian-binary"

(cd "$WORK/control" && tar --numeric-owner --owner=0 --group=0 -czf "$WORK/control.tar.gz" .)
(cd "$WORK/data" && tar --numeric-owner --owner=0 --group=0 -czf "$WORK/data.tar.gz" .)

mkdir -p "$(dirname "$OUT_IPK")"
(cd "$WORK" && tar --numeric-owner --owner=0 --group=0 -czf "$OUT_IPK" ./debian-binary ./control.tar.gz ./data.tar.gz)
echo "Built OpenWrt IPK: $OUT_IPK ($(du -h "$OUT_IPK" | awk '{print $1}'))"
