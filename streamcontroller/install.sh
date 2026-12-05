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
cp -r "$PLUGIN_SRC" "$PLUGIN_DST"

for page in "$PAGES_SRC"/*.json; do
  cp "$page" "$PAGES_DST/$(basename "$page")"
done

echo "Installed SC-RiceyHUB StreamController plugin to:"
echo "  Plugin: $PLUGIN_DST"
echo "  Pages:  $PAGES_DST/SC-RiceyHUB Flight.json"
echo "          $PAGES_DST/SC-RiceyHUB Systems.json"
echo "          $PAGES_DST/SC-RiceyHUB Ops.json"
echo ""
echo "Restart StreamController and select one of the SC-RiceyHUB pages on your Stream Deck MK.2."
