#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DEFAULT_VERSION="$(tr -d '[:space:]' < "$ROOT/VERSION" 2>/dev/null || echo '1.1.0')"
VERSION="${QP_VERSION:-$DEFAULT_VERSION}"
BUILD_TS="${QP_BUILD_TS:-$(date -u +%s)}"
COMMIT="${QP_COMMIT:-$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo 'release')}"
DIST_DIR="$ROOT/dist/release"
WORK_DIR="$(mktemp -d)"
ICON_DIR="$WORK_DIR/icons"

cleanup() {
  rm -rf "$WORK_DIR"
  rm -f "$ROOT/backend/rsrc_windows_amd64.syso"
}
trap cleanup EXIT

echo "==> [QuantPulse v${VERSION}] Syncing & verifying portal/README usage & account guides..."
QP_VERSION="$VERSION" python3 "$ROOT/scripts/sync-portal-docs.py"

echo "==> [QuantPulse v${VERSION}] Building production frontend (Vite + TypeScript)..."
(cd "$ROOT/frontend" && npm run build)

rm -rf "$ROOT/backend/embedded_web"
mkdir -p "$ROOT/backend/embedded_web"
cp -r "$ROOT/frontend/dist/." "$ROOT/backend/embedded_web/"
touch "$ROOT/backend/embedded_web/.gitkeep"

mkdir -p "$ROOT/backend/embedded_bridges"
cp "$ROOT/bridges/mt4/QuantPulse_MT4_Bridge.mq4" \
   "$ROOT/bridges/mt4/quantpulse_mt4_bridge.py" \
   "$ROOT/bridges/mt5/QuantPulse_MT5_Bridge.mq5" \
   "$ROOT/bridges/mt5/quantpulse_mt5_bridge.py" \
   "$ROOT/bridges/ths/quantpulse_ths_qmt_bridge.py" \
   "$ROOT/backend/embedded_bridges/"

rm -rf "$DIST_DIR"
mkdir -p "$DIST_DIR" "$ICON_DIR"

echo "==> [QuantPulse v${VERSION}] Generating HiDPI Windows .ico, macOS Retina .icns & Win32 resources..."
python3 "$ROOT/packaging/gen_icons_and_universal.py" --icons "$ROOT/frontend/public/favicon.svg" "$ICON_DIR"
VER_COMMAS="$(echo "$VERSION" | awk -F. '{printf "%d,%d,%d,0", $1+0, $2+0, $3+0}')"
VER_DOT4="$(echo "$VERSION" | awk -F. '{printf "%d.%d.%d.0", $1+0, $2+0, $3+0}')"
sed -E \
  -e "s/FILEVERSION[[:space:]]+[0-9,]+/FILEVERSION     ${VER_COMMAS}/" \
  -e "s/PRODUCTVERSION[[:space:]]+[0-9,]+/PRODUCTVERSION  ${VER_COMMAS}/" \
  -e "s/\"FileVersion\",[[:space:]]+\"[^\"]+\"/\"FileVersion\",      \"${VERSION}\"/" \
  -e "s/\"ProductVersion\",[[:space:]]+\"[^\"]+\"/\"ProductVersion\",   \"${VERSION}\"/" \
  "$ROOT/packaging/quantpulse.rc" > "$ICON_DIR/quantpulse.rc"
sed -E "s/version=\"[0-9.]+\"/version=\"${VER_DOT4}\"/" "$ROOT/packaging/quantpulse.manifest" > "$ICON_DIR/quantpulse.manifest"
(
  cd "$ICON_DIR"
  x86_64-w64-mingw32-windres -i quantpulse.rc -O coff -o "$ROOT/backend/rsrc_windows_amd64.syso"
)

build_go() {
  local goos="$1"
  local goarch="$2"
  local extra_ld="$3"
  local out="$4"
  local meta="-X quantpulse/internal/updater.Version=${VERSION} -X quantpulse/internal/updater.BuildTimestampStr=${BUILD_TS} -X quantpulse/internal/updater.BuildCommit=${COMMIT}"
  echo "  -> Compiling Go native binary (${goos}/${goarch})..."
  (cd "$ROOT/backend" && CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath -ldflags="-s -w ${extra_ld} ${meta}" -o "$out" .)
}

# 1. Linux verification binary + portable tarball
LINUX_BIN="$WORK_DIR/quantpulse"
build_go linux amd64 "" "$LINUX_BIN"
chmod +x "$LINUX_BIN"
"$LINUX_BIN" --headless-check
mkdir -p "$WORK_DIR/QuantPulse-${VERSION}-Linux-x86_64"
cp "$LINUX_BIN" "$WORK_DIR/QuantPulse-${VERSION}-Linux-x86_64/quantpulse"
cp "$ROOT/README.md" "$WORK_DIR/QuantPulse-${VERSION}-Linux-x86_64/README.md"
tar -C "$WORK_DIR" -czf "$DIST_DIR/QuantPulse-${VERSION}-Linux-x86_64.tar.gz" "QuantPulse-${VERSION}-Linux-x86_64"

# 2. Windows Native Win32/WebView2 Portable (.exe) + NSIS Silent-Upgrade Setup Wizard (.exe)
WIN_X64="$DIST_DIR/QuantPulse-Portable-${VERSION}-Windows-x64.exe"
WIN_ARM64="$DIST_DIR/QuantPulse-Portable-${VERSION}-Windows-arm64.exe"
build_go windows amd64 "-H=windowsgui" "$WIN_X64"
rm -f "$ROOT/backend/rsrc_windows_amd64.syso"
build_go windows arm64 "-H=windowsgui" "$WIN_ARM64"

echo "  -> Packaging Windows NSIS LZMA Setup Wizard (supports /S silent in-place upgrade)..."
makensis -V2 \
  -DAPP_VERSION="${VERSION}" \
  -DICO_FILE="${ICON_DIR}/QuantPulse.ico" \
  -DOUT_FILE="${DIST_DIR}/QuantPulse-Setup-${VERSION}-Windows-x64.exe" \
  -DBIN_FILE="${WIN_X64}" \
  -DREADME_FILE="${ROOT}/README.md" \
  "$ROOT/packaging/windows_installer.nsi"

# 3. macOS Native Cocoa/WKWebView Bundles (Universal + Apple Silicon arm64 + Intel x64)
MAC_ARM64="$WORK_DIR/quantpulse-darwin-arm64"
MAC_AMD64="$WORK_DIR/quantpulse-darwin-amd64"
MAC_UNIV="$WORK_DIR/quantpulse-darwin-universal"
build_go darwin arm64 "" "$MAC_ARM64"
build_go darwin amd64 "" "$MAC_AMD64"

echo "  -> Building 16KB-aligned Apple Universal Mach-O Fat Binary (arm64 + x86_64)..."
python3 "$ROOT/packaging/gen_icons_and_universal.py" --lipo "$MAC_ARM64" "$MAC_AMD64" "$MAC_UNIV"

package_mac() {
  local bin_src="$1"
  local label="$2"
  local make_dmg="$3"
  local stage="$WORK_DIR/mac_${label}"
  local app_dir="$stage/QuantPulse.app/Contents"
  mkdir -p "$app_dir/MacOS" "$app_dir/Resources"
  cp "$bin_src" "$app_dir/MacOS/QuantPulse"
  chmod 0755 "$app_dir/MacOS/QuantPulse"
  cp "$ICON_DIR/AppIcon.icns" "$app_dir/Resources/AppIcon.icns"
  printf "APPL????" > "$app_dir/PkgInfo"

  cat > "$app_dir/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDisplayName</key><string>QuantPulse 脉动量化</string>
  <key>CFBundleExecutable</key><string>QuantPulse</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundleIdentifier</key><string>app.quantpulse.desktop</string>
  <key>CFBundleName</key><string>QuantPulse</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${VERSION}</string>
  <key>CFBundleVersion</key><string>${VERSION}</string>
  <key>LSMinimumSystemVersion</key><string>11.0</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSAppTransportSecurity</key>
  <dict>
    <key>NSAllowsLocalNetworking</key><true/>
    <key>NSAllowsArbitraryLoads</key><true/>
  </dict>
</dict>
</plist>
EOF

  cp "$ROOT/packaging/Install-macOS.command" "$stage/Install-macOS.command"
  chmod 0755 "$stage/Install-macOS.command"

  (cd "$stage" && zip -qry "$DIST_DIR/QuantPulse-Mac-${VERSION}-${label}.zip" "QuantPulse.app" "Install-macOS.command")

  if [ "$make_dmg" = "1" ]; then
    ln -s /Applications "$stage/Applications"
    local raw_img="$WORK_DIR/raw_${label}.img"
    genisoimage -quiet -V "QuantPulse" -D -R -hfs -part -o "$raw_img" "$stage" 2>/dev/null
    python3 "$ROOT/packaging/gen_icons_and_universal.py" --udzo "$raw_img" "$DIST_DIR/QuantPulse-Installer-${VERSION}-macOS-${label}.dmg"
    rm -f "$raw_img"
  fi
}

package_mac "$MAC_UNIV" "Universal" "1"
package_mac "$MAC_ARM64" "AppleSilicon-arm64" "0"
package_mac "$MAC_AMD64" "Intel-x64" "0"

cp "$ROOT/packaging/Install-macOS.command" "$DIST_DIR/Install-macOS.command"
chmod 0755 "$DIST_DIR/Install-macOS.command"
cp "$ROOT/README.md" "$DIST_DIR/README.md"
cp "$ROOT/LICENSE" "$DIST_DIR/LICENSE"

# 4. Official MT4 / MT5 / THS / QMT Bridge Bundle
(cd "$ROOT" && zip -qry "$DIST_DIR/QuantPulse-Bridges-MT4-MT5-THS-${VERSION}.zip" bridges/)

# 5. SHA-256 Checksums + Manifest
(cd "$DIST_DIR" && sha256sum QuantPulse-* Install-macOS.command > SHA256SUMS.txt)
QP_VERSION="$VERSION" QP_BUILD_TS="$BUILD_TS" QP_COMMIT="$COMMIT" python3 "$ROOT/scripts/generate-manifest.py"

echo "==> All QuantPulse v${VERSION} release artifacts ready in ${DIST_DIR}:"
ls -lh "$DIST_DIR"
