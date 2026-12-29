//go:build !tanokami_firmware

package api

// A checkout without vendor firmware still supports receiving measurements.
// Absence must never turn into a successful download with an empty body.
const bundledFirmware = false

var otaBundle, radioChild, radioGateway []byte
