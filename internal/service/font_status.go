package service

import (
	"path/filepath"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/pdfdoc"
)

// PDFFontStatus is the read-only view of the CJK font used for PDF output.
type PDFFontStatus struct {
	Available       bool   `json:"available"`
	Source          string `json:"source"` // configured | data_dir | system | unavailable
	SourceLabel     string `json:"source_label"`
	Path            string `json:"path"`
	Index           int    `json:"index"`
	Name            string `json:"name"`
	DataFontsDir    string `json:"data_fonts_dir"`
	ConfigFile      string `json:"config_file"`
	ConfigKey       string `json:"config_key"`
	EnvVar          string `json:"env_var"`
	RestartRequired bool   `json:"restart_required"`
	Message         string `json:"message"`
}

// PDFFontStatus reports the cached font resolution without reloading or
// hot-swapping fonts; callers must tell the user to restart after changes.
func (s *Service) PDFFontStatus() PDFFontStatus {
	status := PDFFontStatus{
		DataFontsDir:    dataDirJoin(s.dataDir, "fonts"),
		ConfigFile:      dataDirJoin(s.dataDir, "config.json"),
		ConfigKey:       "pdf.font_path",  // config.PDF.FontPath；见 internal/config/config.go
		EnvVar:          "TENGHSHOU_FONT", // config.EnvFont
		RestartRequired: true,
	}
	if _, err := s.FontFamily(); err != nil {
		status.Source = "unavailable"
		status.SourceLabel = "不可用"
		status.Message = "未找到可用的中文字体，套印文字与 PDF 生成不可用：" + err.Error()
		return status
	}
	spec := s.fontSpec // 单次快照读取，避免与 SetFontLoader 并发时读到半更新状态
	source := spec.Source
	if source == "" {
		source = pdfdoc.FontSourceConfigured
	}
	status.Available = true
	status.Source = source
	status.SourceLabel = fontSourceLabel(source)
	status.Path = spec.Path
	status.Index = spec.Index
	status.Name = spec.Name
	status.Message = "当前生效字体：" + spec.Path
	return status
}

func fontSourceLabel(source string) string {
	switch source {
	case pdfdoc.FontSourceConfigured:
		return "显式配置"
	case pdfdoc.FontSourceDataDir:
		return "数据目录 fonts/"
	case pdfdoc.FontSourceSystem:
		return "系统字体"
	default:
		return "不可用"
	}
}

func dataDirJoin(dir, name string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, name)
}
