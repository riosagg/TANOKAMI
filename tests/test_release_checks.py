"""Release archives must match the allowlist and checksums, even on Windows."""
import base64
import io
import json
import stat
import unittest
import zipfile
from hashlib import sha256

from scripts.check_esp32_sdk import IDF
from scripts.package_radio import verify_image
from scripts.check_release import check_archive, read_sums


class ReleaseChecks(unittest.TestCase):
    def archive(self, *items):
        data = io.BytesIO()
        with zipfile.ZipFile(data, "w") as bundle:
            for item, contents in items:
                bundle.writestr(item, contents)
        return data

    def test_exact_manifest(self):
        value = sha256(b"sample").hexdigest()
        line = f"{value}  sample.zip\n".encode()
        self.assertEqual(read_sums(line, {"sample.zip"}), {"sample.zip": value})
        for invalid in (b"", line + line, line.replace(b"sample", b"other"), b"abc  sample.zip"):
            with self.assertRaises(ValueError):
                read_sums(invalid, {"sample.zip"})

    def test_unexpected_or_missing_entries(self):
        good = ("guide.txt", b"sample")
        check_archive(self.archive(good), {"guide.txt"})
        for extra in ("GUIDE.TXT", "../guide.txt", "logs/data.db", "logs\\data.db"):
            with self.assertRaises(ValueError):
                check_archive(self.archive(good, (extra, b"test")), {"guide.txt"})
        with self.assertRaises(ValueError):
            check_archive(self.archive(), {"guide.txt"})

    def test_link_and_secret_rejected_without_echo(self):
        link = zipfile.ZipInfo("guide.txt")
        link.external_attr = (stat.S_IFLNK | 0o777) << 16
        for item in ((link, b"target"), ("guide.txt", b"-----BEGIN " + b"PRIVATE KEY-----\nfixture")):
            with self.assertRaises(ValueError) as failure:
                check_archive(self.archive(item), {"guide.txt"})
            self.assertNotIn("fixture", str(failure.exception))

    def test_compressed_source_checked_without_echo(self):
        name = "radio-source.zip"
        raw = io.BytesIO()
        with zipfile.ZipFile(raw, "w", compression=zipfile.ZIP_DEFLATED) as source:
            source.writestr("sample.h", b"-----BEGIN " + b"PRIVATE KEY-----\\nfixture")
        with self.assertRaisesRegex(ValueError, "possible key material") as failure:
            check_archive(self.archive((name, raw.getvalue())), {name})
        self.assertNotIn("fixture", str(failure.exception))

    def test_receiver_must_embed_both_roles(self):
        images = {"gateway": b"gateway-image", "child": b"child-image"}
        for name in ("tanokami", "tanokami.exe"):
            check_archive(self.archive((name, b"gateway-image child-image")), {name}, embedded=images)
            with self.assertRaisesRegex(ValueError, "embedded input mismatch"):
                check_archive(self.archive((name, b"child-image")), {name}, embedded=images)

    def test_radio_role_profile_and_address(self):
        parts, profiles = {}, {}

        def add(address, data):
            key = sha256(data).hexdigest()
            parts[key] = dict(address=address, encoded=base64.b64encode(data).decode(), sha256=key)
            return key

        boot = [add(address, bytes([i])) for i, address in enumerate((0, 32768, 57344))]
        for chip, sizes in ((5, ["C3-usb-4"]), (9, ["S3-usb-4", "S3-usb-8", "S3-usb-16"])):
            app = bytes([233]) + bytes(11) + bytes([chip]) + bytes(1024)
            app = bytearray(app)
            app[32:36] = bytes.fromhex("3254cdab")
            app[144:176] = IDF.ljust(32, b"\0")
            key = add(65536, app + b"TANOKAMI_RADIO_READY TANOKAMI_PEER_OK")
            for profile in sizes:
                profiles[profile] = boot + [key]
        image = dict(parts=parts, profiles=profiles, gateway=True)
        verify_image(json.dumps(image), "gateway", image)
        with self.assertRaises(ValueError):
            verify_image(json.dumps(image), "child", image)
        parts[key]["address"] = 0
        with self.assertRaises(ValueError):
            verify_image(json.dumps(image), "gateway", image)
        parts[key]["address"] = 65536
        del profiles["S3-usb-8"]
        with self.assertRaises(ValueError):
            verify_image(json.dumps(image), "gateway", image)

    def test_inner_checksum(self):
        name = "guide.txt"
        sums = "SHA256SUMS.txt"
        manifest = f"{sha256(b'guide').hexdigest()}  {name}\n".encode()
        for content in (b"guide", b"edited"):
            data = self.archive((name, content), (sums, manifest))
            if content == b"guide":
                check_archive(data, {name, sums}, inner=True)
            else:
                with self.assertRaises(ValueError):
                    check_archive(data, {name, sums}, inner=True)
