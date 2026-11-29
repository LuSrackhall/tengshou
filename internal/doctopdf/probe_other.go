//go:build !windows

package doctopdf

import "errors"

var errWindowsOnly = errors.New("仅 Windows 可用")

// wordServerCommand is only meaningful on Windows; Available reports the
// platform first and never consults this value elsewhere.
func wordServerCommand() (string, error) { return "", errWindowsOnly }

// wpsServerProbe reports no WPS registration outside Windows.
func wpsServerProbe() (string, string) { return "", "" }
