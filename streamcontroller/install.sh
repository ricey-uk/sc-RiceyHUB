#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PLUGIN_SRC="$SCRIPT_DIR/uk_ricey_SCRiceyHUB"
PAGES_SRC="$SCRIPT_DIR/pages"

FLATPAK_DATA="$HOME/.var/app/com.core447.StreamController/data"
NATIVE_DATA="${XDG_DATA_HOME:-$HOME/.local/share}/StreamController"

if [[ -d "$FLATPAK_DATA" ]]; then
  SC_DATA="$FLATPAK_DATA"
elif [[ -d "$NATIVE_DATA" ]]; then
  SC_DATA="$NATIVE_DATA"
else
  SC_DATA="$FLATPAK_DATA"
fi

PLUGIN_DST="$SC_DATA/plugins/uk_ricey_SCRiceyHUB"
PAGES_DST="$SC_DATA/pages"

mkdir -p "$SC_DATA/plugins" "$PAGES_DST"
rm -rf "$PLUGIN_DST"
cp -a "$PLUGIN_SRC" "$PLUGIN_DST"
find "$PLUGIN_DST" -type d -name "__pycache__" -exec rm -rf {} +

# Remove retired v1.0 pages that referenced removed ship/flight action IDs
# (superseded by sc-RiceyStreamDeck's 7 native MK.2 pages).
rm -f "$PAGES_DST/SC-RiceyHUB Flight.json" "$PAGES_DST/SC-RiceyHUB Systems.json"

shopt -s nullglob
for page in "$PAGES_SRC"/*.json; do
  cp "$page" "$PAGES_DST/$(basename "$page")"
done

echo "Installed SC-RiceyHUB Ops & Overlay companion plugin to:"
echo "  Plugin: $PLUGIN_DST"
echo "  Page:   $PAGES_DST/SC-RiceyHUB Ops.json"
echo ""
echo "Tip: Pair this with SC-RiceyStreamDeck (https://github.com/ricey-uk/sc-RiceyStreamDeck)"
echo "     for native Star Citizen ship gauges, flight instruments, switches & auto-switching MK.2 pages."
echo "     You can drag SC-RiceyHUB Ops / Overlay keys directly onto any SC-RiceyStreamDeck page."
echo ""
echo "Restart StreamController to load the updated plugin."
