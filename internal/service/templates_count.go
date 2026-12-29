package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// CountTemplates returns the number of template version rows of one kind
// ("html" / "pdf"). It reuses Reader.ListTemplates so the count always matches
// the app template list endpoint's total for the same kind.
func (s *Service) CountTemplates(ctx context.Context, kind string) (int, error) {
	page, err := s.rd.ListTemplates(ctx, model.ListFilter{Limit: 1, Kind: strings.TrimSpace(kind)})
	if err != nil {
		return 0, fmt.Errorf("统计模板版本数: %w", err)
	}
	return page.Total, nil
}
