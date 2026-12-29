TANOKAMI E220 USB firmware
Use the Arduino-ESP32 3.3.13 core and the libraries, toolchain and notices
listed in firmware-source.zip and firmware-notices.txt distributed alongside
this kit. Use the XIAO_ESP32C3 variant from that exact core for C3.
To rebuild, place the unpacked project in an empty directory and install
the dependencies described in firmware/README.md. Copy xiao-wifi.js from
https://127.0.0.1:8443/xiao-wifi.js on the same trusted receiver to mockup/ (the public, credential-free boot and partition
segments are reused). Run pwsh -File scripts/build_radio.ps1 with arduino-cli
on PATH, PowerShell 7.6 and Python 3.11+. The script compiles the four public
images; the build directories contain ELF, object files and application binaries.
Replace or modify the library sources before rebuilding to relink.
For the release bundle use the unchanged checked inputs. See manifest.json.
No pairing key or local configuration file is needed to compile.
