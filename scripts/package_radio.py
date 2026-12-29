"""Package the four offline E220 images and their corresponding source files."""
import base64
import hashlib
import io
import json
from pathlib import Path
import re
import sys
import zipfile

if __package__:
    from .check_esp32_sdk import check_application, check_link
else:
    from check_esp32_sdk import check_application, check_link

ROOT = Path(__file__).resolve().parents[1]
OUTPUT = ROOT / "go/internal/api/radio"
SOURCE = "radio-source.zip"
FILES = ["scripts/build_radio.ps1", "scripts/package_radio.py", "scripts/setup_esp32.ps1",
         "scripts/check_esp32_sdk.py",
         "firmware/lora_gateway/lora_gateway.ino", "firmware/README.md", "firmware/E220_SETUP.md",
         "firmware/redistribution/archives.json", "LICENSE"]
FILES += ["firmware/radio_usb/" + x for x in ("child.h","gateway.h","radio.ino","radio_usb.h","README.txt")]
FILES += ["firmware/soil_node/" + x for x in (
    "soil_node.ino","config.h","model_catalog.h","model_reader.cpp","model_reader.h",
    "model_signals.h","sensor_pins.h","measurement_log.h")]
FILES += ["firmware/libraries/TanokamiLoRa/" + x for x in (
    "library.properties","src/LoRaPacket.cpp","src/LoRaPacket.h","src/TanokamiLoRa.cpp","src/TanokamiLoRa.h")]


def sha(data):
    return hashlib.sha256(data).hexdigest()


def require(valid, message):
    if not valid:
        raise ValueError(message)


def sources():
    files = {}
    for name in FILES:
        path = ROOT/name
        require(not path.is_symlink() and path.resolve().is_relative_to(ROOT), name)
        files[name] = path.read_bytes()
    return files


def source_zip():
    files = sources()
    stream = io.BytesIO()
    with zipfile.ZipFile(stream, "w") as z:
        for name, data in sorted(files.items()):
            require(not re.search(rb"-----BEGIN (?:RSA |EC |OPENSSH |ENCRYPTED )?PRIVATE KEY-----|[A-Z]:\\Users\\", data), name)
            z.writestr(zipfile.ZipInfo(name), data, compress_type=zipfile.ZIP_DEFLATED)
        z.writestr(zipfile.ZipInfo("manifest.json"), (OUTPUT/"manifest.json").read_bytes())
    return stream.getvalue()


def verify_image(data, role, wifi):
    image = json.loads(data)
    require(image.get("gateway") is (role == "gateway"), "Wrong radio role")
    profiles, parts = image["profiles"], image["parts"]
    require(set(profiles) == {"C3-usb-4", "S3-usb-4", "S3-usb-8", "S3-usb-16"},
            "Missing or unexpected radio profile")
    require(set(parts) == {key for keys in profiles.values() for key in keys},
            "Missing or unused radio part")
    decoded = {}
    for key, part in parts.items():
        decoded[key] = base64.b64decode(part["encoded"], validate=True)
        require(key == part["sha256"] == sha(decoded[key]), "Radio image mismatch")
    for profile, keys in profiles.items():
        require([parts[key]["address"] for key in keys] == [0, 0x8000, 0xe000, 0x10000]
                and keys[:3] == wifi["profiles"][profile][:3], "Radio flash layout mismatch")
        app = decoded[keys[3]]
        check_application(app)
        marker = b"TANOKAMI_PEER_OK" if role == "gateway" else b"TANOKAMI_UPDATE_READY"
        require(1024 < len(app) <= 0x140000 and app[0] == 233
                and app[12] == (5 if profile.startswith("C3") else 9)
                and marker in app and b"TANOKAMI_RADIO_READY" in app, "Wrong radio application")


def wifi_images():
    js = (ROOT / "mockup/xiao-wifi.js").read_text(encoding="utf8")
    return json.JSONDecoder().raw_decode(js.split("const PUBLIC_IMAGES=", 1)[1])[0]


def verify():
    wifi = wifi_images()
    manifest = json.loads((OUTPUT/"manifest.json").read_bytes())
    for name, data in sources().items():
        if name.endswith((".h",".cpp",".ino",".ps1",".properties")):
            require(sha(data)==manifest["source"][name], "Rebuild radio firmware: "+name)
    for role in ("gateway","child"):
        data = (OUTPUT/(role+".json")).read_bytes()
        require(sha(data)==manifest[role], "Unexpected radio firmware")
        verify_image(data, role, wifi)


def build(stage):
    wifi = wifi_images()
    archives=json.loads((ROOT/"firmware/redistribution/archives.json").read_bytes())
    files=sources()
    manifest={"source":{name:sha(data) for name,data in files.items() if name.endswith((".h",".cpp",".ino",".ps1",".properties"))}}
    OUTPUT.mkdir(parents=True,exist_ok=True)
    for role in ("gateway","child"):
        image={"parts":{},"profiles":{},"gateway":role=="gateway"}
        src=stage/role/"radio"
        sketch="soil_node" if role=="child" else "lora_gateway"
        for name in ["radio.ino","radio_usb.h","application.h","config_local.h"]:
            canonical={"application.h":f"firmware/{sketch}/{sketch}.ino","config_local.h":f"firmware/radio_usb/{role}.h"}.get(name,"firmware/radio_usb/"+name)
            require((src/name).read_bytes()==files[canonical],name)
        for chip in ("c3","s3"):
            path=stage/(role+"-"+chip)
            check_link(path, chip, "radio.ino")
            linked=set(re.findall(r"[/\\]([^/\\\s]+\.a)\(", (path/"radio.ino.map").read_text(encoding="utf8",errors="replace")))
            require(linked <= set(archives[chip]), "Review extra linked inputs: "+str(linked-set(archives[chip])))
            app=(path/"radio.ino.bin").read_bytes()
            require(1024<len(app)<=0x140000 and app[0]==233 and app[12]==(5 if chip=="c3" else 9)
                    and b"0.9.1" in app and (role!="child" or b"0.8.3" in app)
                    and (role!="gateway" or b"TANOKAMI_PEER_OK" in app)
                    and b"TANOKAMI_RADIO_READY" in app and b"TANOKAMI_RADIO_SAVED" in app
                    and (b"TANOKAMI_BRIDGE_OK" if role=="gateway" else b"TANOKAMI_UPDATE_READY") in app,
                    "Wrong firmware")
            require(not re.search(rb"-----BEGIN .*PRIVATE KEY-----|soil-node-[a-f0-9]{10}|[A-Za-z]:\\Users\\",app), "Unexpected private input")
            for value in re.findall(rb"[0-9a-f]{64}",app):
                require(sha(value) in {"5534c7ed3385fd8f3c9e6cb86b7ac7d4344dadaa6bde3aeb9352d37803d06de5",
                    "dde5b3b7ae647fbbf14665cf820d479543409d7ac6b01714e5c966d45ccd6807"}, "Unexpected hex constant")
            key=sha(app)
            image["parts"][key]={"address":65536,"encoded":base64.b64encode(app).decode(),"sha256":key}
            # Same DIO build settings, bootloader, OTA slot and table as Wi-Fi.
            for mb in ([4] if chip=="c3" else [4,8,16]):
                profile=chip.upper()+"-usb-"+str(mb)
                parts=wifi["profiles"][profile][:3]
                for i,name in enumerate(("radio.ino.bootloader.bin","radio.ino.partitions.bin","boot_app0.bin")):
                    part=wifi["parts"][parts[i]]
                    if mb==4:
                        require(parts[i]==sha((path/name).read_bytes()),"Incompatible "+chip+" "+name)
                    image["parts"][parts[i]]=part
                image["profiles"][profile]=parts+[key]
        data=json.dumps(image,separators=(",",":")).encode()
        manifest[role]=sha(data)
        (OUTPUT/(role+".json")).write_bytes(data)
    (OUTPUT/"manifest.json").write_text(json.dumps(manifest,indent=2,sort_keys=True)+"\n",encoding="ascii")
    verify()


if __name__=="__main__":
    build(Path(sys.argv[1]))
