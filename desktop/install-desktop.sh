#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
ICON_PNG="$REPO_DIR/assets/icons/sc-riceyhub.png"
ICON_SVG="$REPO_DIR/assets/icons/sc-riceyhub.svg"
LAUNCHER="$REPO_DIR/desktop/launch-hub.sh"

CREATE_DESKTOP_SHORTCUT=0
for arg in "$@"; do
  case "$arg" in
    --desktop) CREATE_DESKTOP_SHORTCUT=1 ;;
    -h|--help)
      echo "Usage: $0 [--desktop]"
      echo "  --desktop  Also place a clickable SC-RiceyHUB.desktop shortcut on ~/Desktop"
      exit 0
      ;;
  esac
done

DATA_HOME="${XDG_DATA_HOME:-$HOME/.local/share}"
ICON_DIR_512="$DATA_HOME/icons/hicolor/512x512/apps"
ICON_DIR_SVG="$DATA_HOME/icons/hicolor/scalable/apps"
APPS_DIR="$DATA_HOME/applications"
DESKTOP_ENTRY="$APPS_DIR/sc-riceyhub.desktop"

mkdir -p "$ICON_DIR_512" "$ICON_DIR_SVG" "$APPS_DIR"
cp "$ICON_PNG" "$ICON_DIR_512/sc-riceyhub.png"
cp "$ICON_SVG" "$ICON_DIR_SVG/sc-riceyhub.svg"
chmod +x "$LAUNCHER"

cat >"$DESKTOP_ENTRY" <<EOF
[Desktop Entry]
Type=Application
Version=1.0
Name=SC-RiceyHUB
GenericName=Star Citizen Cockpit Suite
Comment=Unified Linux Star Citizen MFD, VKB HOSAS, Ops, UEX Trade, GPWS Audio & Wayland Overlay
Exec="$LAUNCHER"
Path=$REPO_DIR
Icon=sc-riceyhub
Terminal=false
Categories=Game;Utility;
Keywords=Star Citizen;MFD;HOSAS;VKB;Telemetry;Overlay;Cockpit;
StartupNotify=false
Actions=Overlay;Mock;OpenWeb;

[Desktop Action Overlay]
Name=Launch with Wayland Overlay
Exec="$LAUNCHER" -overlay

[Desktop Action Mock]
Name=Launch Demo / Mock Mode
Exec="$LAUNCHER" -mock

[Desktop Action OpenWeb]
Name=Open Web Cockpit
Exec="$LAUNCHER" --open-only
EOF
chmod +x "$DESKTOP_ENTRY"

if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -f -t "$DATA_HOME/icons/hicolor" >/dev/null 2>&1 || true
fi
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database "$APPS_DIR" >/dev/null 2>&1 || true
fi
if command -v kbuildsycoca6 >/dev/null 2>&1; then
  kbuildsycoca6 >/dev/null 2>&1 || true
fi

echo "Installed SC-RiceyHUB launcher and icons:"
echo "  Icon (PNG): $ICON_DIR_512/sc-riceyhub.png"
echo "  Icon (SVG): $ICON_DIR_SVG/sc-riceyhub.svg"
echo "  Menu Entry: $DESKTOP_ENTRY"

if [[ "$CREATE_DESKTOP_SHORTCUT" -eq 1 ]]; then
  DESKTOP_DIR="${XDG_DESKTOP_DIR:-$HOME/Desktop}"
  if [[ -d "$DESKTOP_DIR" ]]; then
    cp "$DESKTOP_ENTRY" "$DESKTOP_DIR/SC-RiceyHUB.desktop"
    chmod +x "$DESKTOP_DIR/SC-RiceyHUB.desktop"
    echo "  Desktop:    $DESKTOP_DIR/SC-RiceyHUB.desktop"
  else
    echo "  Warning: Desktop directory not found ($DESKTOP_DIR); skipped ~/Desktop copy." >&2
  fi
fi
