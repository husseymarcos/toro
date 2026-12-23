#!/usr/bin/env python3
"""Export the Toro mascot pose kit from the app icon artwork.

Source of truth: ../logo/toro-app-icon.png. The script cuts the icon into
layers (head without eyes, horns, ears), then builds each pose as an SVG that
moves those layers and draws new eyes and props on top. The head is
always the icon's own pixels, so silhouette and palette cannot drift.

Writes, for every pose:
  ios/ToroApp/Assets.xcassets/Mascot/mascot-<pose>.imageset  (@1x/@2x/@3x PNG)
  backend/resources/images/mascot/mascot-<pose>.webp         (512x512)
  assets/mascot/pose-sheet.png                               (review sheet)

Needs: numpy, scipy, Pillow, and rsvg-convert + cwebp on PATH.
Usage: python3 assets/mascot/export_mascot.py
"""
import base64
import io
import json
import shutil
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import numpy as np
from PIL import Image, ImageDraw
from scipy import ndimage, sparse
from scipy.interpolate import PchipInterpolator
from scipy.sparse.linalg import spsolve

ROOT = Path(__file__).resolve().parents[2]
ICON = ROOT / "assets/logo/toro-app-icon.png"
XCODE = ROOT / "ios/ToroApp/Assets.xcassets/Mascot"
WEB = ROOT / "backend/resources/images/mascot"
SHEET = ROOT / "assets/mascot/pose-sheet.png"

CANVAS = 1152  # working canvas; the icon art sits on it at OFFSET, unscaled
OFFSET = (67, 85)
POINTS = 256  # @1x size of the exported image
WEB_SIZE = 512

# Where the head overlaps the horns and ears, as (y, x) in icon pixels.
SEAM_LEFT = [(321, 341), (340, 320), (365, 301), (380, 291), (400, 280), (420, 270),
             (451, 255), (478, 246.5), (500, 240), (520, 235), (540, 228), (555, 220),
             (580, 209), (600, 200), (620, 194)]
SEAM_RIGHT = [(321, 679), (340, 700), (367, 720), (380, 728), (400, 740), (420, 751),
              (440, 759.5), (451, 764), (479, 773), (500, 778), (520, 783), (540, 791),
              (558, 800), (580, 811), (600, 819), (620, 824)]
# Lower edge of each horn where it covers the ear, as (x, y).
HORN_LEFT = [(150, 398), (180, 425), (200, 438), (220, 445.5), (240, 450), (256, 451), (330, 451)]
HORN_RIGHT = [(690, 451), (764, 451), (780, 450), (800, 445.5), (820, 438), (840, 425), (870, 398)]
# Upper edge of the muzzle, mirrored around x = 511.
MUZZLE_TOP = [(334, 660), (340, 634), (350, 618), (360, 607), (380, 593), (400, 583),
              (420, 577), (440, 573), (470, 571), (511, 571)]
EYES = [(355, 444, 411, 573), (613, 444, 669, 573)]


# --- Layers ---------------------------------------------------------------

def smoothstep(mask):
    """Antialiased alpha for a hard mask, pulled in to drop the dark fringe."""
    return np.clip(ndimage.gaussian_filter(mask.astype(float), 2.2) * 3.2 - 1.5, 0, 1)


def extend(rgb, known):
    """Fill every unknown pixel with its nearest known one."""
    index = ndimage.distance_transform_edt(~known, return_distances=False, return_indices=True)
    return rgb[tuple(index)]


def layer(rgb, visible, shape):
    """RGBA layer: `shape` is its outline, `visible` the pixels the icon shows."""
    known = ndimage.binary_erosion(visible, iterations=2)
    color = extend(rgb, known)
    # Nearest-pixel fill streaks; blur it, but leave the original art alone.
    color = np.where(known[..., None], color, ndimage.gaussian_filter(color, (5, 5, 0)))
    rgba = np.dstack([color, smoothstep(shape) * 255]).round().astype(np.uint8)
    canvas = Image.new("RGBA", (CANVAS, CANVAS))
    canvas.paste(Image.fromarray(rgba), OFFSET)
    return canvas


def remove_eyes(rgb):
    """Paint the eyes and their glow out of the head by solving Laplace's equation."""
    h, w = rgb.shape[:2]
    yy, xx = np.mgrid[:h, :w]
    muzzle = yy >= PchipInterpolator(*zip(*MUZZLE_TOP))(511 - np.abs(xx - 511)) - 3
    out = rgb.copy()
    for box in EYES:
        pill = Image.new("1", (w, h))
        ImageDraw.Draw(pill).rounded_rectangle(box, 28, fill=1)
        hole = (ndimage.distance_transform_edt(~np.array(pill)) < 42) & ~muzzle
        ids = -np.ones((h, w), int)
        ys, xs = np.nonzero(hole)
        ids[ys, xs] = np.arange(len(ys))
        rows, cols, vals = [], [], []
        rhs, degree = np.zeros((len(ys), 3)), np.zeros(len(ys))
        for dy, dx in ((0, 1), (0, -1), (1, 0), (-1, 0)):
            ny, nx = ys + dy, xs + dx
            use = ~muzzle[ny, nx]  # no colour flows in from the muzzle
            inner = use & hole[ny, nx]
            outer = use & ~hole[ny, nx]
            degree += use
            rows.append(np.nonzero(inner)[0])
            cols.append(ids[ny, nx][inner])
            vals.append(-np.ones(inner.sum()))
            rhs[outer] += rgb[ny, nx][outer]
        n = np.arange(len(ys))
        system = sparse.csr_matrix(
            (np.concatenate(vals + [degree]),
             (np.concatenate(rows + [n]), np.concatenate(cols + [n]))))
        out[ys, xs] = spsolve(system, rhs)
    return out


def cut_layers():
    rgb = np.array(Image.open(ICON).convert("RGB")).astype(float)
    h, w = rgb.shape[:2]
    yy, xx = np.mgrid[:h, :w]

    # Everything reachable from a corner without crossing the bright rim is
    # background glow; the rest is Toro.
    dim, _ = ndimage.label(rgb.max(axis=2) < 185)
    toro = dim != dim[0, 0]
    parts, _ = ndimage.label(toro)
    toro = parts == parts[h // 2, w // 2]

    rows = np.clip(np.arange(h), 321, 620)
    left = PchipInterpolator(*zip(*SEAM_LEFT))(rows)[:, None]
    right = PchipInterpolator(*zip(*SEAM_RIGHT))(rows)[:, None]
    beside = yy < 608
    is_left, is_right = beside & (xx < left), beside & (xx > right)
    # Above the seams only the horns are beside the head; the hair tuft and
    # crown start further in.
    head = toro & ~is_left & ~is_right

    columns = np.arange(w)
    left_edge = np.interp(columns, *zip(*HORN_LEFT))
    right_edge = np.interp(columns, *zip(*HORN_RIGHT))
    layers = {"head": layer(remove_eyes(rgb), head, head)}
    for side, area, edge in (("left", is_left, left_edge), ("right", is_right, right_edge)):
        horn = toro & area & (yy < edge)
        ear = toro & area & (yy >= edge)
        # Both continue under whatever covers them, so they can turn a little
        # without opening a gap.
        near_head = head & (yy > 330) & (np.abs(xx - (left if side == "left" else right)) < 60)
        layers[f"horn-{side}"] = layer(rgb, horn, horn | (near_head & (yy < 440)))
        # Tapers to nothing outwards, so a drooping ear shows no scraps.
        depth = np.clip((325 - np.abs(xx - 511)) * 0.6, 0, 45)
        under_horn = horn & (yy > edge - depth)
        layers[f"ear-{side}"] = layer(
            rgb, ear, ear | under_horn | (near_head & (yy > 420) & (yy < 600)))
    return layers


# --- Vector parts ---------------------------------------------------------
# Coordinates below are canvas pixels.

EYE_L, EYE_R, EYE_Y = 450, 708, 593

DEFS = """
<linearGradient id="drop" x1="0" y1="0" x2="0" y2="1">
  <stop offset="0" stop-color="#FFFFFF"/><stop offset="1" stop-color="#FFD9A8"/></linearGradient>
<radialGradient id="bubble" cx=".35" cy=".3" r=".75">
  <stop offset="0" stop-color="#FFFFFF" stop-opacity=".95"/>
  <stop offset=".45" stop-color="#FFE9CF" stop-opacity=".6"/>
  <stop offset="1" stop-color="#FFB366" stop-opacity=".85"/></radialGradient>
<filter id="glow" x="-100%" y="-100%" width="300%" height="300%">
  <feGaussianBlur stdDeviation="11"/></filter>
"""


def glowing(shape):
    """Draw a white eye shape with the icon's soft orange glow behind it."""
    return (f'<g filter="url(#glow)" opacity=".75" stroke="#FFB04A" fill="#FFB04A">{shape}</g>'
            f'<g stroke="#FFFDF8" fill="#FFFDF8">{shape}</g>')


def pills(dx=0, dy=0, height=128, only=None):
    h, out = height, ""
    for x in {"left": [EYE_L], None: [EYE_L, EYE_R]}[only]:
        out += (f'<rect x="{x - 28 + dx}" y="{EYE_Y - h / 2 + dy}" width="56" height="{h}" '
                f'rx="{min(28, h / 2)}" stroke="none"/>')
    return glowing(out)


def strokes(left, right, width=30):
    """Line eyes; each path is relative to its eye centre. None skips that eye."""
    return glowing("".join(
        f'<path transform="translate({x},{EYE_Y})" d="{d}" fill="none" stroke-width="{width}" '
        'stroke-linecap="round" stroke-linejoin="round"/>'
        for x, d in ((EYE_L, left), (EYE_R, right)) if d))


def arcs(x, y, angle, radii):
    """Motion lines, curving away from (x, y) in the direction of angle."""
    return f'<g transform="translate({x},{y}) rotate({angle})">' + "".join(
        f'<path d="M{-r * .13:.1f},{-r * .99:.1f} A{r},{r} 0 0 1 {r * .13:.1f},{-r * .99:.1f}" fill="none" '
        'stroke="#FFB347" stroke-width="17" stroke-linecap="round"/>' for r in radii) + "</g>"


def confetti():
    pieces = [(330, 100, 20, "#FFB347"), (440, 180, -35, "#FF5B2E"), (560, 70, 50, "#FFB347"),
              (690, 150, 15, "#FFC21A"), (800, 85, -25, "#FF5B2E"), (120, 330, 60, "#FFC21A"),
              (1035, 330, -50, "#FFB347"), (80, 560, 15, "#FF5B2E"), (1078, 560, -15, "#FFC21A"),
              (130, 800, -30, "#FFB347"), (1025, 800, 30, "#FF5B2E"), (215, 200, 0, "#FF5B2E"),
              (930, 190, 40, "#FFC21A")]
    out = ""
    for i, (x, y, angle, color) in enumerate(pieces):
        out += (f'<circle cx="{x}" cy="{y}" r="16" fill="{color}"/>' if i % 3 == 2 else
                f'<rect x="{x - 12}" y="{y - 25}" width="24" height="50" rx="12" fill="{color}" '
                f'transform="rotate({angle} {x} {y})"/>')
    return out


# --- Poses ----------------------------------------------------------------
# ears: degrees each ear drops (negative lifts). tilt: head roll in degrees.

POSES = {
    "idle": dict(eyes=pills()),
    # Same placement as idle, so the two can be swapped frame for frame.
    "blink": dict(eyes=pills(height=26)),
    "hello": dict(
        tilt=-10, ears=(-4, -10),
        eyes=pills(only="left") + strokes(None, "M-42,18 Q0,-38 42,18", 30),
        back=arcs(576, 640, 62, (520, 565)) + arcs(576, 640, -76, (520, 565))),
    "thinking": dict(
        tilt=5, ears=(6, -8), eyes=pills(dx=20, dy=-26, height=104),
        back='<circle cx="850" cy="225" r="17" fill="#FFB347"/>'
             '<circle cx="905" cy="165" r="25" fill="#FFB347"/>'
             '<circle cx="985" cy="95" r="36" fill="#FFB347"/>'),
    "celebrate": dict(
        shift=(0, 30), ears=(-10, -10), eyes=strokes("M-42,24 L0,-24 L42,24", "M-42,24 L0,-24 L42,24", 32),
        back=confetti()),
    "sleeping": dict(
        tilt=6, shift=(0, 20), ears=(16, 16),
        eyes=strokes("M-44,0 Q0,44 44,0", "M-44,0 Q0,44 44,0", 28),
        on_head='<circle cx="730" cy="800" r="66" fill="url(#bubble)"/>'
                '<ellipse cx="706" cy="774" rx="15" ry="10" fill="#fff" transform="rotate(-35 706 774)"/>',
        back='<path d="M985,60 A92,92 0 1 0 1075,185 A76,76 0 0 1 985,60 Z" fill="#FFC95C"/>'),
    "oops": dict(
        tilt=-5, ears=(18, 18), eyes=strokes("M-32,-36 L30,0 L-32,36", "M32,-36 L-30,0 L32,36", 30),
        on_head='<path d="M752,392 C776,428 789,448 789,469 A37,37 0 0 1 715,469 C715,448 728,428 752,392 Z" '
                'fill="url(#drop)"/>'),
}


def compose(layers, eyes, tilt=0, shift=(0, 0), ears=(0, 0), back="", on_head=""):
    def image(name, transform=""):
        return (f'<image width="{CANVAS}" height="{CANVAS}" transform="{transform}" '
                f'href="data:image/png;base64,{layers[name]}"/>')

    return f"""<svg xmlns="http://www.w3.org/2000/svg" width="{CANVAS}" height="{CANVAS}">
<defs>{DEFS}</defs>
{back}
<g transform="translate({shift[0]},{shift[1]}) rotate({tilt} 576 760)">
{image("ear-left", f"rotate({-ears[0]} 312 575)")}
{image("ear-right", f"rotate({ears[1]} 840 575)")}
{image("horn-left")}{image("horn-right")}{image("head")}
{eyes}{on_head}
</g>
</svg>"""


# --- Export ---------------------------------------------------------------

def render(svg):
    png = subprocess.run(["rsvg-convert", "--unlimited"], input=svg.encode(),
                         stdout=subprocess.PIPE, check=True).stdout
    return Image.open(io.BytesIO(png)).convert("RGBA")


def resize(image, size):
    # Premultiplied, so transparent pixels cannot bleed into the edges.
    return image.convert("RGBa").resize((size, size), Image.LANCZOS).convert("RGBA")


def export(pose, art, work):
    name = f"mascot-{pose}"
    folder = XCODE / f"{name}.imageset"
    folder.mkdir(parents=True, exist_ok=True)
    images = []
    for scale in (1, 2, 3):
        filename = f"{name}@{scale}x.png"
        resize(art, POINTS * scale).save(folder / filename, optimize=True)
        images.append({"filename": filename, "idiom": "universal", "scale": f"{scale}x"})
    contents = {"images": images, "info": {"author": "xcode", "version": 1}}
    (folder / "Contents.json").write_text(json.dumps(contents, indent=2) + "\n")

    png = Path(work) / f"{name}.png"
    resize(art, WEB_SIZE).save(png)
    subprocess.run(["cwebp", "-quiet", "-q", "85", "-alpha_q", "95", "-m", "6",
                    str(png), "-o", str(WEB / f"{name}.webp")], check=True)


def sheet(art):
    cell = 300
    out = Image.new("RGB", (cell * len(art), cell * 2 + 80), "#09090D")
    ImageDraw.Draw(out).rectangle((0, cell + 40, out.width, out.height), fill="#F4F4F5")
    for i, image in enumerate(art.values()):
        for row in (0, 1):
            top = row * (cell + 40)
            for size, x, y in ((250, 25, 5), (56, 122, 270)):
                small = resize(image, size)
                out.paste(small, (i * cell + x, top + y), small)
    out.save(SHEET, optimize=True)


def main():
    for tool in ("rsvg-convert", "cwebp"):
        if not shutil.which(tool):
            sys.exit(f"error: {tool} not found")
    layers = {}
    for name, image in cut_layers().items():
        buffer = io.BytesIO()
        image.save(buffer, "PNG", compress_level=1)
        layers[name] = base64.b64encode(buffer.getvalue()).decode()
    WEB.mkdir(parents=True, exist_ok=True)
    XCODE.mkdir(parents=True, exist_ok=True)
    (XCODE / "Contents.json").write_text(
        json.dumps({"info": {"author": "xcode", "version": 1}}, indent=2) + "\n")
    with tempfile.TemporaryDirectory() as work, ThreadPoolExecutor(4) as pool:
        def build(pose):
            image = render(compose(layers, **POSES[pose]))
            export(pose, image, work)
            return image

        art = dict(zip(POSES, pool.map(build, POSES)))
    sheet(art)
    print(f"Exported {len(art)} poses: {', '.join(art)}.")


if __name__ == "__main__":
    main()
