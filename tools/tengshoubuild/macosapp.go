package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	macosAppDirName      = "腾手.app"
	macosAppTarName      = "tengshou-darwin-arm64.tar.gz"
	macosAppBinaryName   = "tengshou-darwin-arm64"
	macosAppExecutable   = "tengshou"
	macosAppIconName     = "AppIcon.icns"
	macosAppBundleID     = "com.lusrackhall.tengshou"
	macosAppInfoPlist    = "Contents/Info.plist"
	macosAppExecutableAt = "Contents/MacOS/" + macosAppExecutable
	macosAppIconAt       = "Contents/Resources/" + macosAppIconName
)

// runPackageMacOSApp 组装 macOS 应用包：把已构建的 dist/tengshou-darwin-arm64
// 包进 dist/腾手.app，并产出 dist/tengshou-darwin-arm64.tar.gz。
func runPackageMacOSApp(args []string) error {
	if len(args) > 1 {
		return errors.New("用法：go run ./tools/tengshoubuild package-macos-app [dist 目录]")
	}
	root, err := repoRoot()
	if err != nil {
		return err
	}
	// 与 package-windows-zip 一致：缺省 dist 在仓库根；显式参数按调用方工作目录解析。
	outDir := filepath.Join(root, "dist")
	if len(args) == 1 {
		outDir = args[0]
	}
	iconPath := filepath.Join(root, "assets", "brand", "appicon.icns")
	return packageMacOSApp(outDir, iconPath, macosAppVersion())
}

// macosAppVersion 取 VERSION（CI 里的 github.ref_name）；没有时退回 git tag。
func macosAppVersion() string {
	version := strings.TrimSpace(os.Getenv("VERSION"))
	if version == "" {
		if tag, err := gitOutput("describe", "--tags", "--abbrev=0"); err == nil {
			version = tag
		}
	}
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if version == "" {
		version = "0.1.0-dev"
	}
	return version
}

// packageMacOSApp 把 outDir/tengshou-darwin-arm64 组装为 outDir/腾手.app 并
// 写出 outDir/tengshou-darwin-arm64.tar.gz（含 .app 与顶层兼容裸二进制）。
func packageMacOSApp(outDir, iconPath, version string) error {
	binaryPath := filepath.Join(outDir, macosAppBinaryName)
	if info, err := os.Stat(binaryPath); err != nil || info.IsDir() {
		return fmt.Errorf("缺少打包输入 %s", binaryPath)
	}
	if info, err := os.Stat(iconPath); err != nil || info.IsDir() {
		return fmt.Errorf("缺少打包图标 %s", iconPath)
	}

	appDir := filepath.Join(outDir, macosAppDirName)
	if err := os.RemoveAll(appDir); err != nil {
		return fmt.Errorf("清理旧 app 包 %s: %w", appDir, err)
	}
	for _, dir := range []string{
		filepath.Join(appDir, "Contents", "MacOS"),
		filepath.Join(appDir, "Contents", "Resources"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("创建 %s: %w", dir, err)
		}
	}
	if err := copyMacOSAppFile(binaryPath, filepath.Join(appDir, macosAppExecutableAt), 0o755); err != nil {
		return err
	}
	if err := copyMacOSAppFile(iconPath, filepath.Join(appDir, macosAppIconAt), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(appDir, macosAppInfoPlist), []byte(macOSInfoPlist(version)), 0o644); err != nil {
		return fmt.Errorf("写 %s: %w", macosAppInfoPlist, err)
	}

	tarPath := filepath.Join(outDir, macosAppTarName)
	if err := writeMacOSAppTarGz(tarPath, appDir, binaryPath); err != nil {
		return err
	}
	if err := verifyMacOSAppTarGz(tarPath, binaryPath); err != nil {
		return err
	}
	fmt.Printf("已生成 %s\n包含：%s/\n", tarPath, macosAppDirName)
	return nil
}

func copyMacOSAppFile(src, dst string, perm os.FileMode) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("读 %s: %w", src, err)
	}
	if err := os.WriteFile(dst, data, perm); err != nil {
		return fmt.Errorf("写 %s: %w", dst, err)
	}
	if err := os.Chmod(dst, perm); err != nil {
		return fmt.Errorf("设权限 %s: %w", dst, err)
	}
	return nil
}

// macOSInfoPlist 生成 .app 的 Info.plist。键值保持稳定，测试有锚点。
func macOSInfoPlist(version string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>zh_CN</string>
	<key>CFBundleDisplayName</key>
	<string>腾手</string>
	<key>CFBundleExecutable</key>
	<string>` + macosAppExecutable + `</string>
	<key>CFBundleIconFile</key>
	<string>AppIcon</string>
	<key>CFBundleIdentifier</key>
	<string>` + macosAppBundleID + `</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>腾手</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>` + escapeXMLText(version) + `</string>
	<key>CFBundleVersion</key>
	<string>` + escapeXMLText(version) + `</string>
	<key>NSHighResolutionCapable</key>
	<true/>
</dict>
</plist>
`
}

func escapeXMLText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// writeMacOSAppTarGz 写 tar.gz：完整 腾手.app 树，并在顶层保留原
// tengshou-darwin-arm64（同字节，兼容旧脚本/直接执行）。
func writeMacOSAppTarGz(tarPath, appDir, binaryPath string) error {
	file, err := os.Create(tarPath)
	if err != nil {
		return fmt.Errorf("创建 %s: %w", tarPath, err)
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	closeWith := func(e error) error {
		_ = tw.Close()
		_ = gz.Close()
		_ = file.Close()
		return e
	}
	if err := filepath.Walk(appDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(filepath.Dir(appDir), path)
		if err != nil {
			return err
		}
		return addMacOSAppTarEntry(tw, path, filepath.ToSlash(rel), info)
	}); err != nil {
		return closeWith(fmt.Errorf("遍历 %s: %w", appDir, err))
	}
	info, err := os.Stat(binaryPath)
	if err != nil {
		return closeWith(err)
	}
	if err := addMacOSAppTarEntry(tw, binaryPath, macosAppBinaryName, info); err != nil {
		return closeWith(err)
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		_ = file.Close()
		return fmt.Errorf("关闭 tar: %w", err)
	}
	if err := gz.Close(); err != nil {
		_ = file.Close()
		return fmt.Errorf("关闭 gzip: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("关闭 %s: %w", tarPath, err)
	}
	return nil
}

func addMacOSAppTarEntry(tw *tar.Writer, path, name string, info os.FileInfo) error {
	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return fmt.Errorf("构造 tar 头 %s: %w", name, err)
	}
	header.Name = name
	if info.IsDir() {
		header.Name += "/"
	}
	header.Uid, header.Gid = 0, 0
	header.Uname, header.Gname = "", ""
	header.Format = tar.FormatPAX
	if err := tw.WriteHeader(header); err != nil {
		return fmt.Errorf("写 tar 头 %s: %w", name, err)
	}
	if info.IsDir() {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("打开 %s: %w", path, err)
	}
	defer f.Close()
	if _, err := io.Copy(tw, f); err != nil {
		return fmt.Errorf("写 %s: %w", name, err)
	}
	return nil
}

// verifyMacOSAppTarGz 重开 tar.gz，断言 .app 三件套 + 顶层裸二进制齐全，
// 且 .app 内可执行文件与输入同字节。
func verifyMacOSAppTarGz(tarPath, binaryPath string) error {
	f, err := os.Open(tarPath)
	if err != nil {
		return fmt.Errorf("打开 %s: %w", tarPath, err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("解 gzip %s: %w", tarPath, err)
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
			return fmt.Errorf("读 tar %s: %w", tarPath, err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return fmt.Errorf("读条目 %s: %w", hdr.Name, err)
		}
		got[hdr.Name] = data
	}
	wantNames := []string{
		macosAppDirName + "/" + macosAppInfoPlist,
		macosAppDirName + "/" + macosAppExecutableAt,
		macosAppDirName + "/" + macosAppIconAt,
		macosAppBinaryName,
	}
	if len(got) != len(wantNames) {
		return fmt.Errorf("macOS tar 文件条目数 %d != %d：%v", len(got), len(wantNames), sortedKeys(got))
	}
	for _, name := range wantNames {
		if _, ok := got[name]; !ok {
			return fmt.Errorf("macOS tar 缺少条目 %s", name)
		}
	}
	original, err := os.ReadFile(binaryPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(got[macosAppDirName+"/"+macosAppExecutableAt], original) || !bytes.Equal(got[macosAppBinaryName], original) {
		return fmt.Errorf("macOS tar 内可执行文件与 %s 不同字节", binaryPath)
	}
	if !bytes.Contains(got[macosAppDirName+"/"+macosAppInfoPlist], []byte("CFBundleExecutable")) ||
		!bytes.Contains(got[macosAppDirName+"/"+macosAppInfoPlist], []byte("CFBundleIconFile")) {
		return fmt.Errorf("macOS tar 的 Info.plist 缺少必要键")
	}
	return nil
}

func sortedKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
