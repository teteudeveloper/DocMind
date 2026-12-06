package postgres

import (
	"fmt"
	"strings"

	"docmind/server/internal/domain"
)

// sqlParams collects bound parameters, numbered from start.
type sqlParams struct {
	start  int
	values []any
}

func (p *sqlParams) add(v any) string {
	p.values = append(p.values, v)
	return fmt.Sprintf("$%d", p.start+len(p.values)-1)
}

// filterSQL translates a metadata filter into SQL over a JSONB column. Values are bound
// parameters; JSONB values are passed as Go maps so the driver encodes them as JSON objects.
func filterSQL(f *domain.Filter, p *sqlParams, column string) (string, error) {
	if f == nil {
		return "TRUE", nil
	}
	switch f.Op {
	case domain.FilterEq:
		return fmt.Sprintf("%s @> %s::jsonb", column, p.add(map[string]any{f.Key: f.Value})), nil
	case domain.FilterIn:
		if len(f.Values) == 0 {
			return "FALSE", nil
		}
		parts := make([]string, len(f.Values))
		for i, v := range f.Values {
			parts[i] = fmt.Sprintf("%s @> %s::jsonb", column, p.add(map[string]any{f.Key: v}))
		}
		return "(" + strings.Join(parts, " OR ") + ")", nil
	case domain.FilterExists:
		return fmt.Sprintf("%s ? %s", column, p.add(f.Key)), nil
	case domain.FilterAnd, domain.FilterOr:
		if len(f.Items) == 0 {
			if f.Op == domain.FilterAnd {
				return "TRUE", nil
			}
			return "FALSE", nil
		}
		parts := make([]string, len(f.Items))
		for i, item := range f.Items {
			s, err := filterSQL(item, p, column)
			if err != nil {
				return "", err
			}
			parts[i] = s
		}
		sep := " AND "
		if f.Op == domain.FilterOr {
			sep = " OR "
		}
		return "(" + strings.Join(parts, sep) + ")", nil
	}
	return "", domain.UnsupportedFilter("Unsupported filter %s.", f.String())
}
