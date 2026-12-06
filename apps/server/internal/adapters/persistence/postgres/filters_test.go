package postgres

import (
	"reflect"
	"testing"

	"docmind/server/internal/domain"
)

func TestFilterSQL(t *testing.T) {
	cases := []struct {
		name   string
		filter *domain.Filter
		start  int
		sql    string
		values []any
	}{
		{name: "nil matches everything", filter: nil, start: 1, sql: "TRUE"},
		{
			name:   "eq",
			filter: &domain.Filter{Op: domain.FilterEq, Key: "tag", Value: "x"},
			start:  5,
			sql:    "m @> $5::jsonb",
			values: []any{map[string]any{"tag": "x"}},
		},
		{
			name:   "in",
			filter: &domain.Filter{Op: domain.FilterIn, Key: "year", Values: []any{2023, 2024}},
			start:  1,
			sql:    "(m @> $1::jsonb OR m @> $2::jsonb)",
			values: []any{map[string]any{"year": 2023}, map[string]any{"year": 2024}},
		},
		{name: "empty in", filter: &domain.Filter{Op: domain.FilterIn, Key: "k"}, start: 1, sql: "FALSE"},
		{
			name:   "exists",
			filter: &domain.Filter{Op: domain.FilterExists, Key: "author"},
			start:  3,
			sql:    "m ? $3",
			values: []any{"author"},
		},
		{name: "empty and", filter: &domain.Filter{Op: domain.FilterAnd}, start: 1, sql: "TRUE"},
		{name: "empty or", filter: &domain.Filter{Op: domain.FilterOr}, start: 1, sql: "FALSE"},
		{
			name: "nested and/or",
			filter: &domain.Filter{Op: domain.FilterAnd, Items: []*domain.Filter{
				{Op: domain.FilterEq, Key: "a", Value: true},
				{Op: domain.FilterOr, Items: []*domain.Filter{
					{Op: domain.FilterExists, Key: "b"},
					{Op: domain.FilterIn, Key: "c", Values: []any{"x"}},
				}},
			}},
			start:  2,
			sql:    "(m @> $2::jsonb AND (m ? $3 OR (m @> $4::jsonb)))",
			values: []any{map[string]any{"a": true}, "b", map[string]any{"c": "x"}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := &sqlParams{start: c.start}
			got, err := filterSQL(c.filter, p, "m")
			if err != nil {
				t.Fatal(err)
			}
			if got != c.sql {
				t.Fatalf("sql = %q, want %q", got, c.sql)
			}
			if len(p.values) != len(c.values) || (len(c.values) > 0 && !reflect.DeepEqual(p.values, c.values)) {
				t.Fatalf("values = %#v, want %#v", p.values, c.values)
			}
		})
	}
}

func TestFilterSQLUnsupported(t *testing.T) {
	_, err := filterSQL(&domain.Filter{Op: "regex", Key: "k"}, &sqlParams{start: 1}, "m")
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestTextSearchConfig(t *testing.T) {
	for lang, want := range map[string]string{"pt": "docmind_pt", "en": "docmind_en", "es": "simple", "": "simple"} {
		if got := TextSearchConfig(lang); got != want {
			t.Errorf("TextSearchConfig(%q) = %q, want %q", lang, got, want)
		}
	}
}
