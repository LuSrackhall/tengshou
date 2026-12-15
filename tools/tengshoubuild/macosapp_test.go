package main

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageMacOSAppCreatesBundleAndTar(t *testing.T) {
	dir := t.TempDir()
	binaryPath := filepath.Join(dir, macosAppBinaryName)
	if err := os.WriteFile(binaryPath, []byte("fake-darwin-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	iconPath := filepath.Join(dir, "appicon.icns")
	if err := os.WriteFile(iconPath, []byte("fake-icns"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := packageMacOSApp(dir, iconPath, "0.2.0-alpha.36"); err != nil {
		t.Fatalf("packageMacOSApp: %v", err)
	}

	plistPath := filepath.Join(dir, macosAppDirName, macosAppInfoPlist)
	plist, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatalf("读 Info.plist: %v", err)
	}
	for _, want := range []string{
		"CFBundleExecutable", "CFBundleIconFile", "CFBundleIdentifier",
		"com.lusrackhall.tengshou", "CFBundleShortVersionString", "0.2.0-alpha.36",
		"CFBundlePackageType", "APPL", "NSHighResolutionCapable",
	} {
		if !strings.Contains(string(plist), want) {
			t.Errorf("Info.plist 缺 %q", want)
		}
	}
	execInfo, err := os.Stat(filepath.Join(dir, macosAppDirName, macosAppExecutableAt))
	if err != nil {
		t.Fatalf("stat bundle 可执行文件: %v", err)
	}
	if execInfo.Mode().Perm()&0o111 == 0 {
		t.Errorf("bundle 可执行文件没有可执行位: %o", execInfo.Mode().Perm())
	}
	if data, err := os.ReadFile(filepath.Join(dir, macosAppDirName, macosAppExecutableAt)); err != nil || string(data) != "fake-darwin-binary" {
		t.Errorf("bundle 可执行文件内容不一致: %q %v", data, err)
	}

	got := readMacOSAppTarGz(t, filepath.Join(dir, macosAppTarName))
	wantNames := []string{
		macosAppDirName + "/" + macosAppInfoPlist,
		macosAppDirName + "/" + macosAppExecutableAt,
		macosAppDirName + "/" + macosAppIconAt,
		macosAppBinaryName,
	}
	if len(got) != len(wantNames) {
		t.Fatalf("tar 普通文件数 %d != %d，内容：%v", len(got), len(wantNames), keysOf(got))
	}
	for _, name := range wantNames {
		if _, ok := got[name]; !ok {
			t.Errorf("tar 缺条目 %s", name)
		}
	}
	if string(got[macosAppDirName+"/"+macosAppExecutableAt]) != "fake-darwin-binary" || string(got[macosAppBinaryName]) != "fake-darwin-binary" {
		t.Error("tar 内可执行文件与输入不同字节")
	}
}

func TestPackageMacOSAppMissingInputs(t *testing.T) {
	dir := t.TempDir()
	if err := packageMacOSApp(dir, filepath.Join(dir, "missing.icns"), "x"); err == nil || !strings.Contains(err.Error(), "缺少打包输入") {
		t.Fatalf("缺二进制应报错，实际：%v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, macosAppBinaryName), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := packageMacOSApp(dir, filepath.Join(dir, "missing.icns"), "x"); err == nil || !strings.Contains(err.Error(), "缺少打包图标") {
		t.Fatalf("缺图标应报错，实际：%v", err)
	}
}

func TestMacOSInfoPlistVersionEscapes(t *testing.T) {
	plist := macOSInfoPlist("1.0&x")
	if !strings.Contains(plist, "1.0&amp;x") {
		t.Fatalf("版本号未做 XML 转义: %s", plist)
	}
}

func readMacOSAppTarGz(t *testing.T, tarPath string) map[string][]byte {
	t.Helper()
	f, err := os.Open(tarPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	got := map[string][]byte{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		got[hdr.Name] = data
	}
	return got
}

func keysOf(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
