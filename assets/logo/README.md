# Toro logo assets

Source concept: `toro-app-icon.png` (1024×1024). Do not edit the exports by
hand — regenerate them:

```sh
./export-icons.sh   # needs ImageMagick 7; reruns are byte-identical
```

The script scales the character to 90% and centers it on `#09090D`. Measured
(glow included): horizontal margins grow from 7.2% / 8.0% (left / right) to
11.9% / 12.5% — about 9 points of extra breathing room — so the iOS squircle
mask keeps clear margins.

## Exports

| File | Size | Used by |
|---|---|---|
| `toro-app-icon-master.png` | 1024×1024 | Padded master (opaque `#09090D`) |
| `AppIcon.appiconset/AppIcon1024.png` | 1024×1024 | iOS light icon |
| `AppIcon.appiconset/AppIcon1024Dark.png` | 1024×1024 | iOS dark variant (transparent background) |
| `AppIcon.appiconset/AppIcon1024Tinted.png` | 1024×1024 | iOS tinted variant (grayscale, transparent) |
| `icon-squircle-proof.png` | 2140×1252 | Original vs padded, squircle-masked at 1024px and 58px |

Web icons land in `backend/public/` and are referenced from
`backend/resources/views/app.html` (and `manifest.webmanifest` for the PWA
icon): `favicon.ico` (16/32/48), `favicon-32x32.png` (32),
`apple-touch-icon.png` (180), `icon-512x512.png` (512).
