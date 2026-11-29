//go:build windows

package doctopdf

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

// wordServerCommand resolves the COM server command line that creating
// Word.Application would actually start. WPS Office hijacks the
// Word.Application ProgID on machines where it is the default office suite,
// so the LocalServer32 target is the only reliable way to tell real Microsoft
// Word from a WPS object.
func wordServerCommand() (string, error) {
	clsid, err := readDefaultValue(registry.CLASSES_ROOT, `Word.Application\CLSID`)
	if err != nil {
		return "", err
	}
	return readDefaultValue(registry.CLASSES_ROOT, `CLSID\`+clsid+`\LocalServer32`)
}

// wpsServerProbe returns the first registered WPS Writer ProgID and its COM
// server command line. An empty progID means WPS Office is not installed.
func wpsServerProbe() (string, string) {
	for _, progID := range wpsProgIDs {
		clsid, err := readDefaultValue(registry.CLASSES_ROOT, progID+`\CLSID`)
		if err != nil {
			continue
		}
		server, _ := readDefaultValue(registry.CLASSES_ROOT, `CLSID\`+clsid+`\LocalServer32`)
		return progID, server
	}
	return "", ""
}

// readDefaultValue reads the unnamed (default) string value of a registry key.
func readDefaultValue(root registry.Key, path string) (string, error) {
	key, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer key.Close()
	value, _, err := key.GetStringValue("")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(value), nil
}
