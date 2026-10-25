import re
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]
DOCKERFILE = ROOT / "apps" / "control-plane" / "docker" / "8.5" / "Dockerfile"
PACKAGE_INSTALLS = {
    "pnpm": "npm install -g --allow-scripts=pnpm pnpm",
    "bun": "npm install -g --allow-scripts=bun bun",
}
FORBIDDEN_GLOBAL_POLICY = (
    "--dangerously-allow-all-scripts",
    "--ignore-scripts=false",
    "npm config set allow-scripts",
    "--location=user",
)


class TestDevToolInstallationPolicy(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.text = DOCKERFILE.read_text(encoding="utf-8")
        cls.lines = [
            line.strip().removeprefix("&& ").removesuffix(" \\")
            for line in cls.text.splitlines()
        ]

    def test_pnpm_and_bun_installs_are_package_scoped(self):
        for package, command in PACKAGE_INSTALLS.items():
            with self.subTest(package=package):
                matching = [
                    line
                    for line in self.lines
                    if re.search(rf"^npm install -g\b.*\b{package}\b", line)
                ]
                self.assertEqual(matching, [command])

    def test_allow_scripts_values_are_limited_to_the_declared_packages(self):
        self.assertEqual(
            sorted(re.findall(r"--allow-scripts=([^\s]+)", self.text)),
            sorted(PACKAGE_INSTALLS),
        )

    def test_global_wide_script_policy_is_absent(self):
        for token in FORBIDDEN_GLOBAL_POLICY:
            with self.subTest(token=token):
                self.assertNotIn(token, self.text)

    def test_npm_configuration_is_not_written(self):
        self.assertNotRegex(self.text, r"(?m)^\s*npm config set\b")
        self.assertNotRegex(self.text, r"(?m)^\s*RUN\s+.*(?:>|>>)\s*[^\n]*\.npmrc\b")


if __name__ == "__main__":
    unittest.main()
