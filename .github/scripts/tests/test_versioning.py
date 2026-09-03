import unittest

from support import engine


class TestVersionParsing(unittest.TestCase):
    def test_canonical_stable(self):
        self.assertEqual(engine.parse_version_tag("v1.2.3"), engine.Version(1, 2, 3))

    def test_canonical_prerelease(self):
        self.assertEqual(engine.parse_version_tag("v0.0.1-alpha.1"), engine.Version(0, 0, 1, "alpha", 1))
        self.assertEqual(engine.parse_version_tag("v10.20.30-beta.99"), engine.Version(10, 20, 30, "beta", 99))

    def test_zero_segments_allowed(self):
        self.assertEqual(engine.parse_version_tag("v0.0.0"), engine.Version(0, 0, 0))
        self.assertEqual(engine.parse_version_tag("v0.2.0-alpha.7"), engine.Version(0, 2, 0, "alpha", 7))

    def test_rejects_non_canonical(self):
        invalid = [
            "1.2.3",
            "v1.2",
            "v1.2.3.4",
            "v01.2.3",
            "v1.02.3",
            "v1.2.03",
            "v1.2.3-rc.1",
            "v1.2.3-alpha",
            "v1.2.3-alpha.",
            "v1.2.3-alpha.0",
            "v1.2.3-alpha.-1",
            "v1.2.3-alpha.1.2",
            "v1.2.3-ALPHA.1",
            "v1.2.3-",
            "v1.2.3-x",
            "-v1.2.3",
            "",
            "main",
        ]
        for name in invalid:
            with self.subTest(name=name):
                self.assertIsNone(engine.parse_version_tag(name))

    def test_rejects_unicode_decimal_digits(self):
        invalid = [
            "v10\u0663.2.3",
            "v1.20\u0663.3",
            "v1.2.3-alpha.1\u0662",
            "v1.2.\uff13",
            "v1.\uff12.3",
            "v\u0967.2.3",
            "v1.2.3\u0968",
        ]
        for name in invalid:
            with self.subTest(name=name):
                self.assertIsNone(engine.parse_version_tag(name))

    def test_rejects_trailing_newlines(self):
        invalid = ["v1.2.3\n", "v1.2.3\r\n", "v1.2.3-alpha.1\n", "v0.0.0\n", "v1.2.3\n\n"]
        for name in invalid:
            with self.subTest(name=name):
                self.assertIsNone(engine.parse_version_tag(name))

    def test_format_and_tag_name_roundtrip(self):
        version = engine.Version(1, 2, 3, "beta", 7)
        self.assertEqual(engine.format_version(version), "1.2.3-beta.7")
        self.assertEqual(engine.tag_name(version), "v1.2.3-beta.7")
        self.assertEqual(engine.parse_version_tag(engine.tag_name(version)), version)
        self.assertEqual(engine.tag_name(engine.Version(0, 0, 0)), "v0.0.0")

    def test_prerelease_and_core_properties(self):
        version = engine.Version(1, 2, 3, "beta", 4)
        self.assertTrue(version.is_prerelease)
        self.assertEqual(version.core, engine.Version(1, 2, 3))
        self.assertFalse(engine.Version(1, 2, 3).is_prerelease)

    def test_precedence_ordering(self):
        versions = [
            engine.Version(1, 0, 0, "beta", 2),
            engine.Version(1, 0, 0, "alpha", 9),
            engine.Version(1, 0, 0),
            engine.Version(1, 0, 1),
        ]
        self.assertEqual(
            sorted(versions, key=lambda v: v.precedence),
            [
                engine.Version(1, 0, 0, "alpha", 9),
                engine.Version(1, 0, 0, "beta", 2),
                engine.Version(1, 0, 0),
                engine.Version(1, 0, 1),
            ],
        )


if __name__ == "__main__":
    unittest.main()
