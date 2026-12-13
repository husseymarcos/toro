#!/usr/bin/env bash
# Export every Toro icon from the concept artwork in this folder.
#
# Source of truth: toro-app-icon.png (1024x1024 concept on a near-black
# background). This script pads it (character scaled to 90%, composed on
# #09090D) and derives, deterministically:
#   - toro-app-icon-master.png          padded master (opaque, 1024)
#   - AppIcon.appiconset/               iOS 18 single-size set (light/dark/tinted)
#   - ../../backend/public/favicon.ico, favicon-32x32.png,
#     apple-touch-icon.png, icon-512x512.png
#   - icon-squircle-proof.png           before/after squircle sheet (58px + 1024px)
#
# Requires ImageMagick 7 (`magick` on PATH). Re-running overwrites the
# outputs in place and produces byte-identical files.
set -euo pipefail

cd "$(dirname "$0")"
ROOT="$(pwd)"
PUBLIC="$ROOT/../../backend/public"
BG="#09090D"
SCALE_PCT=90
LEVEL="3%,18%"

command -v magick >/dev/null || { echo "error: ImageMagick 7 (magick) not found" >&2; exit 1; }

# The proof sheet labels need a font. Resolve and require one up front, so a
# fontless machine fails before any export is overwritten. Proof-sheet bytes
# are deterministic per machine and font.
FONT=""
for candidate in \
  /System/Library/Fonts/Supplemental/Arial.ttf \
  /System/Library/Fonts/Helvetica.ttc \
  /usr/share/fonts/TTF/DejaVuSans.ttf \
  /usr/share/fonts/dejavu/DejaVuSans.ttf; do
  [ -f "$candidate" ] && FONT="$candidate" && break
done
[ -n "$FONT" ] || { echo "error: no usable font found for proof-sheet labels" >&2; exit 1; }

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

# Deterministic PNG encode: $1 is the output, the rest is a magick command
# whose output settings must precede the filename. Strip metadata, force
# 8-bit, and drop the time chunk so reruns are byte-identical.
pngout() {
  local out="$1"; shift
  magick "$@" -strip -depth 8 -define png:exclude-chunk=time "$out"
}

# --- 1. Padded master -------------------------------------------------------
# Shrink the whole concept, lift the character (plus its glow) out as a
# luminance-ramped alpha cutout, and center it on the brand background.
pngout "$WORK/scaled.png" "toro-app-icon.png" -resize "${SCALE_PCT}%"
pngout "$WORK/mask.png" "$WORK/scaled.png" -colorspace Gray -level "$LEVEL"
pngout "$WORK/fg.png" "$WORK/scaled.png" "$WORK/mask.png" \
  -alpha off -compose CopyOpacity -composite

pngout "$WORK/master.png" -size 1024x1024 "xc:$BG" "$WORK/fg.png" \
  -gravity center -composite
cp "$WORK/master.png" "toro-app-icon-master.png"

# Foreground centered on a transparent 1024 canvas (dark + tinted variants).
pngout "$WORK/fg1024.png" "$WORK/fg.png" -background none \
  -gravity center -extent 1024x1024

# --- 2. iOS AppIcon set (single-size 1024, iOS 18 format) -------------------
SET="AppIcon.appiconset"
mkdir -p "$SET"
cp "toro-app-icon-master.png" "$SET/AppIcon1024.png"
pngout "$SET/AppIcon1024Dark.png" "$WORK/fg1024.png"
pngout "$SET/AppIcon1024Tinted.png" "$WORK/fg1024.png" -colorspace Gray

cat > "$SET/Contents.json" <<'JSON'
{
  "images" : [
    {
      "filename" : "AppIcon1024.png",
      "idiom" : "universal",
      "platform" : "ios",
      "size" : "1024x1024"
    },
    {
      "appearances" : [
        {
          "appearance" : "luminosity",
          "value" : "dark"
        }
      ],
      "filename" : "AppIcon1024Dark.png",
      "idiom" : "universal",
      "platform" : "ios",
      "size" : "1024x1024"
    },
    {
      "appearances" : [
        {
          "appearance" : "luminosity",
          "value" : "tinted"
        }
      ],
      "filename" : "AppIcon1024Tinted.png",
      "idiom" : "universal",
      "platform" : "ios",
      "size" : "1024x1024"
    }
  ],
  "info" : {
    "author" : "xcode",
    "version" : 1
  }
}
JSON

# --- 3. Web favicons + PWA icon ---------------------------------------------
mkdir -p "$PUBLIC"
pngout "$PUBLIC/favicon-32x32.png" "toro-app-icon-master.png" -resize 32x32
pngout "$PUBLIC/apple-touch-icon.png" "toro-app-icon-master.png" -resize 180x180
pngout "$PUBLIC/icon-512x512.png" "toro-app-icon-master.png" -resize 512x512
magick "toro-app-icon-master.png" -strip -define icon:auto-resize=48,32,16 \
  "$PUBLIC/favicon.ico"

# --- 4. Squircle proof sheet -------------------------------------------------
# iOS masking approximated with a rounded-rectangle radius of 23% of size.
# Original (left) vs padded master (right), at true 1024px and true 58px.
squircle() { # $1=input $2=size $3=output
  local r=$(( $2 * 23 / 100 ))
  magick -size "$2x$2" xc:none -fill white \
    -draw "roundrectangle 0,0 $(( $2 - 1 )),$(( $2 - 1 )) $r,$r" "$WORK/sqmask.png"
  pngout "$3" "$1" -resize "$2x$2!" "$WORK/sqmask.png" \
    -compose CopyOpacity -composite
}

squircle "toro-app-icon.png" 1024 "$WORK/orig1024.png"
squircle "toro-app-icon-master.png" 1024 "$WORK/pad1024.png"
squircle "toro-app-icon.png" 58 "$WORK/orig58.png"
squircle "toro-app-icon-master.png" 58 "$WORK/pad58.png"

FONT_ARGS=()
[ -n "$FONT" ] && FONT_ARGS=(-font "$FONT")
magick -size 2140x1252 xc:"#ECECF0" \
  "$WORK/orig1024.png" -geometry +30+24 -composite \
  "$WORK/pad1024.png" -geometry +1086+24 -composite \
  "$WORK/orig58.png" -geometry +30+1136 -composite \
  "$WORK/pad58.png" -geometry +1086+1136 -composite \
  -fill "#1B1B22" -gravity northwest ${FONT_ARGS[@]+"${FONT_ARGS[@]}"} \
  -pointsize 34 -annotate +30+1096 "Original - 1024px" \
  -annotate +1086+1096 "Padded master - 1024px" \
  -pointsize 28 -annotate +104+1180 "Original - 58px" \
  -annotate +1160+1180 "Padded - 58px" \
  -strip -depth 8 -define png:exclude-chunk=time "$ROOT/icon-squircle-proof.png"

echo "Exported padded master, AppIcon.appiconset, web icons, and proof sheet."
