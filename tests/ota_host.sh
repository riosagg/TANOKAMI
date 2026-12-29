#!/bin/sh
# From the repository root. Empty include stubs let the host use the SDK doubles.
set -eu
build=$(mktemp -d)
trap 'rm -rf -- "$build"' EXIT
mkdir "$build/mbedtls"
touch "$build/esp_ota_ops.h" "$build/mbedtls/pk.h" "$build/mbedtls/sha256.h"
g++ -std=c++17 -Wall -Wextra -I"$build" -Ifirmware/soil_node tests/ota_host.cpp -o "$build/ota"
"$build/ota"
