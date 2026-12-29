"""Source publication never needs the history, live data or unreviewed images."""
import io
from pathlib import Path
import tempfile
import unittest
import zipfile

from scripts.package_source import GUIDE_IMAGES, MANIFEST, REQUIRED, make_archive, validate_name
from scripts.package_release import checked_file, offline_guide, windows_guide
from scripts.package_field_test import guide as field_guide


class WindowsGuideTests(unittest.TestCase):
    def test_private_guide_omits_public_setup_and_upgrade(self):
        guide = field_guide().decode("utf-8-sig")
        self.assertIn("TANOKAMI-FieldTest-x64.exe uninstall", guide)
        self.assertNotIn("TANOKAMI-Setup-x64.exe", guide)
        self.assertNotIn(".exe upgrade", guide)
        self.assertNotIn("](", guide)

    def test_current_guide_is_readable_outside_repository(self):
        guide = windows_guide()
        self.assertNotIn("](", guide)
        self.assertIn("センサー一覧", guide)
        self.assertNotIn("firmware/SENSOR_MODELS.md", guide)
        self.assertIn("https://tailscale.com/download", guide)

    def test_unknown_links_need_review(self):
        for url in ("file:///private", "unreviewed.md", "../local.txt"):
            with self.subTest(url=url), self.assertRaises(ValueError):
                offline_guide(f"[link]({url})")


class SourcePackageTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        for name in REQUIRED:
            path = self.root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(b"fixture")
        self.manifest = self.root / MANIFEST
        self.manifest.write_text("\n".join(sorted(REQUIRED)) + "\n", encoding="utf-8")

    def test_unlisted_receiver_code_stops_publication(self):
        missing = self.root / "go/internal/api/chart.go"
        missing.parent.mkdir(parents=True)
        missing.write_bytes(b"package api")
        with self.assertRaisesRegex(ValueError, "Go source"):
            make_archive(self.root)
        with self.manifest.open("a", encoding="utf-8") as entries:
            entries.write("go/internal/api/chart.go\n")
        with zipfile.ZipFile(io.BytesIO(make_archive(self.root))) as archive:
            self.assertEqual(archive.read("go/internal/api/chart.go"), b"package api")

    def test_only_reviewed_paths_are_packed(self):
        first = make_archive(self.root)
        (self.root / "private.py").write_text("not reviewed")
        self.assertEqual(first, make_archive(self.root))
        with zipfile.ZipFile(io.BytesIO(first)) as archive:
            self.assertEqual(set(archive.namelist()), REQUIRED)

    def test_private_paths_and_traversal(self):
        for path in ["../file", "/file", "D:/data", "dir\\file", "dir/./file", "dir//file"]:
            with self.subTest(path=path), self.assertRaises(ValueError):
                checked_file(self.root, path)
        for path in ["data/notes.md", "config_local.h", ".env.prod", "uploads/a.db-wal",
                     ".git/config", "example.dpapi", "go/internal/api/ota/release.json",
                     "go/internal/api/radio/child.json", "private.PDF", "a/../b"]:
            with self.subTest(path=path), self.assertRaises(ValueError):
                validate_name(path)

    def test_only_reviewed_screenshots(self):
        with self.assertRaises(ValueError):
            validate_name("public-site/images/private.png")
        base = Path(__file__).resolve().parents[1]
        with self.manifest.open("a", encoding="utf-8") as stream:
            for name in GUIDE_IMAGES:
                stream.write(name + "\n")
                path = self.root / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_bytes((base / name).read_bytes())
        with zipfile.ZipFile(io.BytesIO(make_archive(self.root))) as archive:
            self.assertTrue(GUIDE_IMAGES.keys() <= set(archive.namelist()))
        path.write_bytes(path.read_bytes() + b"changed")
        with self.assertRaisesRegex(ValueError, "changed screenshot"):
            make_archive(self.root)

    def test_no_secret_in_errors(self):
        sample = b"ghp_" + b"a" * 36
        (self.root / "README.md").write_bytes(sample)
        with self.assertRaises(ValueError) as caught:
            make_archive(self.root)
        self.assertNotIn(sample.decode(), str(caught.exception))

    def test_missing_notice_and_case_collision(self):
        current = self.manifest.read_text()
        for other in [current.replace("LICENSE\n", ""), current + "readme.md\n"]:
            self.manifest.write_text(other)
            with self.assertRaises(ValueError):
                make_archive(self.root)
