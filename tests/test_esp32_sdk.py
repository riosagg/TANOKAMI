"""Offline release checks for ESP32 application images."""
import unittest

from scripts.check_esp32_sdk import IDF, check_application


class TestEsp32SDK(unittest.TestCase):
    def test_only_reviewed_app_descriptor_is_accepted(self):
        image = bytearray(256)
        image[32:36] = bytes.fromhex("3254cdab")
        image[144:176] = IDF.ljust(32, b"\0")
        check_application(image)
        for invalid in (image[:144], image.replace(IDF, b"v5.5.5".ljust(len(IDF), b"\0")),
                        image.replace(IDF, IDF + b"-other"), bytes(256) + image):
            with self.assertRaises(ValueError):
                check_application(invalid)
