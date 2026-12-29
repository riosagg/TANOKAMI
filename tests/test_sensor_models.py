"""型番から59項目を受信する経路、設定の世代・配線競合・旧ファーム互換を検査する。"""
import importlib.util
import json
from pathlib import Path
import unittest

from test_devices_llm_api import ApiTestCase, http, unique_suffix

ROOT = Path(__file__).resolve().parents[1]
HEADER = "X-Tanokami-Sensor-Config"


class TestModelCatalogue(unittest.TestCase):
    def test_browser_and_esp32_share_all_physical_profiles(self):
        spec = importlib.util.spec_from_file_location("catalog_sync", ROOT / "tools/sync_sensor_catalog.py")
        sync = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(sync)
        models = json.loads(sync.MODELS.read_text(encoding="utf-8"))["models"]
        groups = json.loads(sync.SOURCE.read_text(encoding="utf-8"))
        keys = {t[0] for group in groups for t in group["types"]}
        self.assertEqual(keys, {k for model in models for k in model["metrics"]})
        self.assertEqual(len(models), len({m["id"] for m in models}))
        self.assertEqual(sync.MODEL_HEADER.read_text(encoding="utf-8"), sync.model_header())
        self.assertEqual(sync.MODEL_JS.read_text(encoding="utf-8"), sync.model_javascript())
        self.assertEqual(sync.MODEL_GUIDE.read_text(encoding="utf-8"), sync.model_guide())
        page = sync.PUBLIC_PAGE.read_text(encoding="utf-8")
        self.assertEqual(page, sync.public_catalog())
        self.assertEqual({m["group"] for m in models}, {g["group"] for g in groups})
        for count, unit in ((len(models), "通り"), (len(keys), "項目")):
            self.assertIn(f"<b>{count}</b>{unit}", page)
            self.assertIn(f"　{count}{unit}</h2>", page)
        # Validate the counts in the sensor FAQ independently of the wording and the catalog headings.
        faq = page.split('<details id="sensors">', 1)[1].split("</details>", 1)[0]
        self.assertRegex(faq, rf"(?<![0-9]){len(models)}通り")
        self.assertRegex(faq, rf"(?<![0-9]){len(keys)}項目")


class TestSensorModelAPI(ApiTestCase):
    def setUp(self):
        super().setUp()
        self.device = "soil-model-" + unique_suffix()
        self.path = "/api/v1/devices/" + self.device
        self.assert_status(http("POST", "/api/v1/devices", {
            "display_id": self.device, "bed": "QA", "sensors": ["air-rh"],
        }), 200)
        self.addCleanup(self.cleanup_device, self.device)

    def put(self, model, slot=0, params=None, status=200):
        resp = http("PUT", self.path + "/models/" + model, {"slot": slot, "params": params or []})
        self.assert_status(resp, status, model)
        return resp.json().get("config")

    def reading(self, version=2, **fields):
        resp = http("POST", "/api/v1/readings", {"device_id": self.device, **fields}, extra_headers={HEADER: str(version)})
        self.assert_status(resp, 200)
        return resp.headers[HEADER]

    def node(self):
        result = http("GET", "/api/v1/data.js")
        self.assert_status(result, 200)
        data, _ = json.JSONDecoder().raw_decode(result.text.split("window.TANOKAMI_DATA = ", 1)[1])
        return next(x for x in data["nodes"] if x["id"] == self.device.removeprefix("soil-"))

    def test_model_limit_allows_existing_models_and_releases_removed_slot(self):
        # SHT3x は4項目を持つが、子機の搭載数では1型番と数える。
        for model in ("bh1750", "sht3x", "scd41", "ltr390", "mlx90614", "sps30", "ezo-ph"):
            self.put(model)
        initial = self.put("mb7040-tank", params=[100, 50])
        self.put("ezo-ec", status=409)
        self.reading(firmware_version="0.5.3")
        self.assertEqual(self.node()["modelLimit"], 8)
        self.put("ezo-ec", status=409)
        for version in ("0.5.4", "0.5.5", "0.5.6", "0.5.7", "0.8.2", "0.8.3", "0.8.4"):
            self.reading(firmware_version=version)
            self.assertEqual(self.node()["modelLimit"], 16, version)
        for model, slot in (("ezo-do", 0), ("ina219", 0), ("reed375", 0), ("teros21", 0),
                            ("so431", 1), ("sq110", 0), ("sp110", 1), ("sen0257", 2)):
            self.put(model, slot)
        manifest = self.reading(firmware_version="0.8.2")
        self.assertEqual(len(manifest.split("|")[2:]), 16)
        self.assertEqual(self.reading(firmware_version="0.8.3", model_config=manifest), manifest)
        self.put("ezo-ec", status=409)
        changed = self.put("mb7040-tank", params=[100, 65])
        self.assertNotEqual(initial, changed)
        self.assertEqual(changed, self.put("mb7040-tank", params=[100, 65]))
        self.assert_status(http("DELETE", self.path + "/models/sht3x"), 200)
        self.put("ezo-ec")

    def test_provenance_reinstall_and_failed_sensor(self):
        token = self.put("sht3x")
        manifest = self.reading(sensor_values={"air-temp": 33})
        self.assertEqual(manifest, "v2|8|" + token)
        self.assertNotIn("air-temp", self.node()["values"])
        self.assertEqual(token, self.put("sht3x"))
        self.reading(model_config=manifest, sensor_values={"air-temp": 0, "air-rh": None})
        node = self.node()
        self.assertEqual(node["values"]["air-temp"], 0)
        self.assertIsNone(node["values"]["air-rh"])
        self.assertEqual({p["modelConfig"] for p in node["sensors"]}, {token})
        self.assert_status(http("DELETE", self.path + "/sensors/air-temp"), 409)
        self.assert_status(http("DELETE", self.path + "/models/sht3x"), 200)
        self.assertEqual(self.node()["sensors"], [])
        self.assertEqual(self.reading(), "v2|8")
        self.assertNotEqual(token, self.put("sht3x"))
        self.reading(model_config=manifest, sensor_values={"air-temp": 41})
        self.assertNotIn("air-temp", self.node()["values"])

    def test_inputs_and_shared_resources(self):
        self.put("hfp01", params=[55])
        self.put("sp110", 1, status=409)
        self.put("sp110", 2)
        self.put("scd41")
        self.put("soil-orp", status=409)
        self.put("mb7040-tank", params=[100, 90], status=422)
        self.put("turbimax", 3, [10, 5], status=422)
        self.put("sp110", 1.5, status=422)
        self.put("srs-pair")
        self.put("teros21", 1, status=409)
        self.put("ds18-water", status=409)
        self.assertNotIn("air-temp", self.reading(version=1))

    def test_each_model_receives_its_configuration_and_measurements(self):
        catalog = self.get_json("/api/v1/sensor-models")
        self.assertEqual(catalog["config_version"], 2)
        for m in catalog["models"]:
            with self.subTest(model=m["id"]):
                params = [p["min"] for p in m["params"]]
                if m["driver"] == "loop": params[1] = m["params"][1]["max"]
                token = self.put(m["id"], params=params)
                manifest = self.reading()
                self.assertIn(token, manifest.split("|")[2:])
                fields = {"model_config": manifest}
                if m["driver"] == "soil": fields["soil_temperature_c"] = 0
                else: fields["sensor_values"] = {key: 0 for key in m["metrics"]}
                self.reading(**fields)
                node = self.node()
                key = "temp" if m["driver"] == "soil" else m["metrics"][0]
                self.assertEqual(node["values"][key], 0)
                self.assertIn(key, node["sensorTimes"])
                self.assert_status(http("DELETE", self.path + "/models/" + m["id"]), 200)
