package service

import (
	"fmt"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/doctopdf"
)

// This file owns the docx→PDF converter selection surface: the resolved
// choice (system default / manual / only-available), its user-facing wording,
// and the fallback messages shared by template import and the self-check.
//
// Rules (user decision 2026-11-29): auto follows the system default .docx
// program; a default that cannot be identified or is unavailable never falls
// back in a fixed order. Exactly one usable converter is used and labelled
// "唯一可用"; two or more put the import into "待用户选择" and nothing is
// picked silently. A manual choice wins while usable and follows the same
// fallback otherwise.

// ConverterSelection resolves the configured mode, the system default .docx
// program and the converters' availability into the effective choice. It is
// read-only: listing converters never starts them.
func (s *Service) ConverterSelection() doctopdf.Selection {
	mode := doctopdf.ModeAuto
	if s.converterMode != nil {
		mode = s.converterMode()
	}
	return s.converters.Selection(mode)
}

// converterProgressLabel is the converting-stage message: name the program
// that is about to run and why, so a slow first start is not a mystery.
func converterProgressLabel(sel doctopdf.Selection) string {
	if sel.EffectiveLabel == "" {
		return "正在转换为 PDF…"
	}
	label := sel.EffectiveLabel
	if source := sel.SourceLabel(); source != "" {
		label += "，" + source
	}
	return fmt.Sprintf("正在转换为 PDF（%s）…", label)
}

// converterUnavailableMessage keeps the install guidance of the legacy
// UnavailableError while reporting every converter's real state.
func converterUnavailableMessage(sel doctopdf.Selection) string {
	attempts := make([]string, 0, len(sel.Available))
	for _, item := range sel.Available {
		if item.Available {
			continue
		}
		detail := item.Detail
		if detail == "" {
			detail = "不可用"
		}
		attempts = append(attempts, fmt.Sprintf("%s 不可用（%s）", item.Label, detail))
	}
	return (&doctopdf.UnavailableError{Attempts: attempts}).Error()
}

// converterDefaultAppText renders the system default .docx program for the
// self-check line: display name plus resolved path, or why it is unknown.
func converterDefaultAppText(def doctopdf.DefaultApp) string {
	if def.Kind == doctopdf.DefaultAppUnknown {
		if strings.TrimSpace(def.Detail) != "" {
			return "未知（" + def.Detail + "）"
		}
		return "未知"
	}
	name := strings.TrimSpace(def.Name)
	if name == "" {
		name = string(def.Kind)
	}
	if path := strings.TrimSpace(def.Path); path != "" {
		return name + "（" + path + "）"
	}
	return name
}

// converterEffectiveText describes the current effective choice (or why no
// converter will run) for the self-check line.
func converterEffectiveText(sel doctopdf.Selection) string {
	switch {
	case sel.SelectionRequired:
		return "待选择（多个可用转换程序）"
	case sel.EffectiveLabel != "":
		if source := sel.SourceLabel(); source != "" {
			return sel.EffectiveLabel + "（" + source + "）"
		}
		return sel.EffectiveLabel
	default:
		return "无（没有可用的转换程序）"
	}
}

// converterUsableLabels lists usable converter labels for next-step hints.
func converterUsableLabels(sel doctopdf.Selection) string {
	labels := make([]string, 0, len(sel.Available))
	for _, item := range sel.Available {
		if item.Available {
			labels = append(labels, item.Label)
		}
	}
	return strings.Join(labels, "、")
}
