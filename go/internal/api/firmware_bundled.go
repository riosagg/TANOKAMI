//go:build tanokami_firmware

package api

import _ "embed"

// Distribution builds require all three generated images. Never embed a
// directory or a wildcard: the build workspace may also contain local files.
const bundledFirmware = true

//go:embed ota/release.json
var otaBundle []byte

//go:embed radio/child.json
var radioChild []byte

//go:embed radio/gateway.json
var radioGateway []byte
