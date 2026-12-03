from __future__ import annotations

import sys
import unittest
from pathlib import Path
from unittest.mock import patch


SCRIPTS_DIR = Path(__file__).resolve().parents[1]
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))
if str(SCRIPTS_DIR.parent) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR.parent))

from providers import resolve_launcher_command  # noqa: E402


class GeminiLauncherResolutionTests(unittest.TestCase):
    def _resolve_with(self, existing: set[str], which: str | None) -> str:
        def fake_exists(path: Path) -> bool:
            return str(path) in existing

        with patch.object(Path, "exists", fake_exists), patch(
            "shutil.which", return_value=which
        ):
            return resolve_launcher_command("gemini")

    def test_homebrew_install_is_found(self):
        self.assertEqual(
            self._resolve_with({"/opt/homebrew/bin/gemini"}, None),
            "/opt/homebrew/bin/gemini",
        )

    def test_install_on_path_is_used_before_npx(self):
        self.assertEqual(
            self._resolve_with(set(), "/Users/me/.nvm/versions/node/v22/bin/gemini"),
            "/Users/me/.nvm/versions/node/v22/bin/gemini",
        )

    def test_falls_back_to_npx_when_not_installed(self):
        self.assertEqual(self._resolve_with(set(), None), "npx @google/gemini-cli")

    def test_explicit_path_is_not_rewritten(self):
        self.assertEqual(resolve_launcher_command("/custom/gemini"), "/custom/gemini")


if __name__ == "__main__":
    unittest.main()
