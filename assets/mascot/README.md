# Toro mascot pose kit

Seven poses built from the app icon artwork: `idle`, `blink`, `hello`, `thinking`, `celebrate`,
`sleeping`, `oops`. Usage for each is in [`DESIGN.md`](../../DESIGN.md).

![Pose sheet](pose-sheet.png)

Do not edit the exports by hand. Change `POSES` in the script and regenerate:

```sh
python3 assets/mascot/export_mascot.py
# needs: pip install numpy scipy pillow; brew install librsvg webp
```

The script cuts `../logo/toro-app-icon.png` into head, horns and ears, paints out the eyes, and
draws each pose's eyes and props on top. The silhouette and colors are the icon's own
pixels. The seam coordinates at the top of the script are measured on that file, so a new icon
means measuring them again.

| Output | Size |
|---|---|
| `ios/ToroApp/Assets.xcassets/Mascot/mascot-<pose>.imageset` | 256pt PNG at @1x, @2x, @3x |
| `backend/resources/images/mascot/mascot-<pose>.webp` | 512×512 |
| `assets/mascot/pose-sheet.png` | Every pose on dark and light, at 250px and 56px |
