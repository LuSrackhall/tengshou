package doctopdf

import "strings"

// Converter modes persisted in config.json under converter.mode.
const (
	// ModeAuto follows the system default .docx program.
	ModeAuto = "auto"
	// ModeWord pins Microsoft Word.
	ModeWord = "word"
	// ModeWPS pins WPS Office.
	ModeWPS = "wps"
	// ModeLibreOffice pins LibreOffice.
	ModeLibreOffice = "libreoffice"
)

// Sources reported by Selection.Source.
const (
	// SourceSystemDefault means the system default .docx program was used.
	SourceSystemDefault = "system_default"
	// SourceManual means the user pinned the converter in settings.
	SourceManual = "manual"
	// SourceOnlyAvailable means exactly one converter is usable, so it is
	// used without forcing a meaningless choice.
	SourceOnlyAvailable = "only_available"
)

// NormalizeMode returns the canonical converter mode. An empty value means
// auto. An unrecognized value also falls back to auto with valid=false so
// callers can log the discarded input.
func NormalizeMode(raw string) (mode string, valid bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ModeAuto:
		return ModeAuto, true
	case ModeWord:
		return ModeWord, true
	case ModeWPS:
		return ModeWPS, true
	case ModeLibreOffice:
		return ModeLibreOffice, true
	}
	return ModeAuto, false
}

// Selection is the resolved converter choice: which program will run, why,
// and what the UI must tell the user.
type Selection struct {
	// Configured is the normalized persisted mode (auto|word|wps|libreoffice).
	Configured string `json:"configured"`
	// Effective is the converter name that will run; empty when nothing can
	// run or the user still has to choose.
	Effective string `json:"effective,omitempty"`
	// EffectiveLabel is the human label of Effective.
	EffectiveLabel string `json:"effective_label,omitempty"`
	// Source explains the choice: system_default, manual or only_available.
	Source string `json:"source,omitempty"`
	// SelectionRequired is true when several converters are usable and none
	// may be picked silently; imports are blocked until the user chooses.
	SelectionRequired bool `json:"selection_required"`
	// Message is a user-facing sentence describing the choice or next step.
	Message string `json:"message,omitempty"`
	// DefaultApp is what the system opens .docx with (unknown off Windows).
	DefaultApp DefaultApp `json:"default_app"`
	// Available lists every converter and its usability.
	Available []Availability `json:"available"`
}

// SourceLabel returns the Chinese explanation of the selection source.
func (s Selection) SourceLabel() string {
	switch s.Source {
	case SourceSystemDefault:
		return "系统默认"
	case SourceManual:
		return "手动指定"
	case SourceOnlyAvailable:
		return "唯一可用"
	}
	return ""
}

// ResolveSelection applies the effective-converter rules:
//
//   - auto: the system default .docx program wins when it maps to a usable
//     converter.
//   - manual: the pinned converter wins when usable.
//   - otherwise (default unknown/unusable, or a pinned converter missing):
//     exactly one usable converter is used ("唯一可用"); two or more put the
//     selection in "待用户选择" — nothing is picked silently. Zero usable
//     converters leaves the import to fail with the install hint.
func ResolveSelection(configured string, def DefaultApp, list []Availability) Selection {
	mode, _ := NormalizeMode(configured)
	sel := Selection{Configured: mode, DefaultApp: def, Available: list}

	usable := make([]Availability, 0, len(list))
	labels := make([]string, 0, len(list))
	for _, item := range list {
		if item.Available {
			usable = append(usable, item)
			labels = append(labels, item.Label)
		}
	}

	requestedLabel := mode
	if item, ok := converterByName(list, mode); ok {
		requestedLabel = item.Label
	}

	if mode == ModeAuto {
		if item, ok := converterByName(usable, string(def.Kind)); ok {
			return sel.resolved(item, SourceSystemDefault,
				"跟随系统默认 .docx 程序，将使用 "+item.Label+"。")
		}
	} else if item, ok := converterByName(usable, mode); ok {
		return sel.resolved(item, SourceManual, "手动指定使用 "+item.Label+"。")
	}

	issue := "无法确定系统默认 .docx 程序"
	if mode != ModeAuto {
		issue = "手动指定的转换程序（" + requestedLabel + "）不可用"
	} else if def.Kind != DefaultAppUnknown {
		issue = "系统默认 .docx 程序（" + def.Name + "）不可用"
	}

	switch len(usable) {
	case 0:
		sel.Message = "没有可用的转换程序。"
		return sel
	case 1:
		item := usable[0]
		return sel.resolved(item, SourceOnlyAvailable,
			issue+"，仅检测到一个可用转换程序，将使用 "+item.Label+"。")
	default:
		sel.SelectionRequired = true
		sel.Message = issue + "，检测到多个可用转换程序（" + strings.Join(labels, "、") +
			"），请先选择要使用的转换程序。"
		return sel
	}
}

// resolved stamps the effective converter and its explanation.
func (sel Selection) resolved(item Availability, source, message string) Selection {
	sel.Effective = item.Name
	sel.EffectiveLabel = item.Label
	sel.Source = source
	sel.Message = message
	return sel
}

// converterByName finds one converter in a list by its machine name.
func converterByName(list []Availability, name string) (Availability, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Availability{}, false
	}
	for _, item := range list {
		if item.Name == name {
			return item, true
		}
	}
	return Availability{}, false
}
