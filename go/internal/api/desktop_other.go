//go:build !windows || (!amd64 && !arm64)

package api

import "net/netip"

func windowsBrowser(_, _ netip.AddrPort) bool { return false }
func newDesktopControls() *desktopControls    { return nil }
func systemServeCLI() serveCLI                { return nil }
func loadRadioSeed(string) error              { return nil }
