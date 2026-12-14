package appicon

import (
	"bytes"
	"image"
	_ "image/png"
	"testing"
)

func TestPNGIsValidBrandIcon(t *testing.T) {
	if len(PNG) <= 10000 {
		t.Fatalf("icon PNG 太小：%d 字节", len(PNG))
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(PNG))
	if err != nil {
		t.Fatalf("解码图标尺寸失败：%v", err)
	}
	if cfg.Width != 1024 || cfg.Height != 1024 {
		t.Fatalf("图标尺寸 = %d×%d，期望 1024×1024", cfg.Width, cfg.Height)
	}

	img, _, err := image.Decode(bytes.NewReader(PNG))
	if err != nil {
		t.Fatalf("解码图标失败：%v", err)
	}
	b := img.Bounds()
	// 四角应为透明（圆角方底外的留白），中心应不透明（深绿底）。
	for _, corner := range [][2]int{
		{b.Min.X, b.Min.Y},
		{b.Max.X - 1, b.Min.Y},
		{b.Min.X, b.Max.Y - 1},
		{b.Max.X - 1, b.Max.Y - 1},
	} {
		if _, _, _, a := img.At(corner[0], corner[1]).RGBA(); a != 0 {
			t.Fatalf("图标角 (%d,%d) alpha = %d，期望 0", corner[0], corner[1], a)
		}
	}
	if _, _, _, a := img.At(b.Dx()/2, b.Dy()/2).RGBA(); a != 0xffff {
		t.Fatalf("图标中心 alpha = %d，期望不透明", a)
	}
}
