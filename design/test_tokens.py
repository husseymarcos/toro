"""Focused tests for the design-token generator. Run: python3 -m unittest discover -s design"""
import copy
import json
import re
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import generate_tokens as gen

ROOT = Path(__file__).resolve().parent.parent
TOKENS = json.loads(gen.TOKENS_PATH.read_text())


class TokensTest(unittest.TestCase):
    def test_every_design_hex_is_in_tokens(self):
        design_hexes = {h.upper() for h in gen.HEX_FIND_RE.findall((ROOT / "DESIGN.md").read_text())}
        self.assertTrue(design_hexes, "DESIGN.md should contain hex tokens")
        missing = design_hexes - gen.all_hexes(TOKENS)
        self.assertEqual(missing, set(), f"DESIGN.md hexes missing from tokens.json: {sorted(missing)}")

    def test_token_colors_match_design(self):
        design_hexes = {h.upper() for h in gen.HEX_FIND_RE.findall((ROOT / "DESIGN.md").read_text())}
        for name, entry in TOKENS["color"].items():
            for mode, value in entry.items():
                self.assertIn(value.upper(), design_hexes, f"color.{name}.{mode}={value} not in DESIGN.md")

    def test_generated_files_are_fresh(self):
        for path, content in gen.outputs(TOKENS).items():
            self.assertTrue(path.exists(), f"missing {path}")
            self.assertEqual(path.read_text(), content, f"{path.name} is stale; regenerate")

    def test_css_defines_one_property_per_color_token_per_theme(self):
        css = gen.CSS_PATH.read_text()
        for name in gen.COLOR_ORDER:
            self.assertEqual(len(re.findall(rf"--{re.escape(name)}:", css)), 2, name)
        for mode_text in ("[data-theme='light']", "[data-theme='dark']"):
            self.assertIn(mode_text, css)

    def test_tailwind_maps_same_token_names(self):
        css = gen.TAILWIND_PATH.read_text()
        for name in gen.COLOR_ORDER:
            self.assertIn(f"--color-{name}: var(--{name});", css)

    def test_swift_surface(self):
        swift = gen.SWIFT_PATH.read_text()
        for needle in ("static let canvasLight", "static var canvas", "static var lineStrong",
                       "static var accentFg", "static func toroDisplay(size:", "static func toroNumeral()",
                       ".monospacedDigit()", "glossAccent"):
            self.assertIn(needle, swift, needle)
        # Disciplines have no color since PR #91 (DESIGN.md Color Rules).
        self.assertNotIn("disciplineRun", swift)
        self.assertEqual(TOKENS["discipline"], {})

    def test_web_font_families_derive_from_tokens(self):
        changed = copy.deepcopy(TOKENS)
        changed["font"]["web"] = "Inter"
        changed["font"]["webMono"] = "Inter Mono"
        out = gen.render_tailwind(changed)
        self.assertIn("'Inter Variable'", out)
        self.assertIn("'Inter Mono Variable'", out)
        self.assertNotIn("Geist", out)

    def test_type_utilities_derive_from_tokens(self):
        out = gen.render_tailwind(TOKENS)
        for role in gen.TYPE_ORDER:
            self.assertIn(f"@utility type-{role} {{", out)
        self.assertIn("font-variant-numeric: tabular-nums;", out)
        self.assertIn("text-transform: uppercase;", out)
        changed = copy.deepcopy(TOKENS)
        changed["type"]["body"]["size"] = 15
        body_block = gen.render_tailwind(changed).split("@utility type-body {")[1].split("}")[0]
        self.assertIn("font-size: 15px;", body_block)

    def test_drift_check_catches_tampered_token(self):
        tampered = copy.deepcopy(TOKENS)
        tampered["color"]["canvas"]["dark"] = "#010203"
        errors = gen.check_drift(tampered)
        self.assertTrue(any("canvas" in e for e in errors), errors)


if __name__ == "__main__":
    unittest.main()
