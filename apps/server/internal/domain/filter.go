package domain

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
)

// FilterOp is the operator of a metadata filter node.
type FilterOp string

const (
	FilterEq     FilterOp = "eq"
	FilterIn     FilterOp = "in"
	FilterExists FilterOp = "exists"
	FilterAnd    FilterOp = "and"
	FilterOr     FilterOp = "or"
)

// Filter is a metadata filter tree. A nil *Filter matches everything.
type Filter struct {
	Op     FilterOp
	Key    string
	Value  any       // eq
	Values []any     // in
	Items  []*Filter // and, or
}

// ParseFilter parses the JSON filter format of the API and MCP.
//
// {"k": v} is equality. {"k": {"in": [...]}} is membership. {"k": {"exists": true}} tests
// presence. {"$and": [...]} and {"$or": [...]} combine filters. Several keys at the top level
// combine with AND.
func ParseFilter(raw map[string]any) (*Filter, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys) // deterministic tree (and cache keys)
	var items []*Filter
	for _, key := range keys {
		value := raw[key]
		switch {
		case key == "$and" || key == "$or":
			list, ok := value.([]any)
			if !ok || len(list) == 0 {
				return nil, UnsupportedFilter("'%s' needs a non-empty list.", key)
			}
			var parsed []*Filter
			for _, entry := range list {
				obj, ok := entry.(map[string]any)
				if !ok {
					return nil, UnsupportedFilter("'%s' items must be objects.", key)
				}
				f, err := ParseFilter(obj)
				if err != nil {
					return nil, err
				}
				if f != nil {
					parsed = append(parsed, f)
				}
			}
			op := FilterAnd
			if key == "$or" {
				op = FilterOr
			}
			items = append(items, &Filter{Op: op, Items: parsed})
		case strings.HasPrefix(key, "$"):
			return nil, UnsupportedFilter("Unknown operator '%s'.", key)
		default:
			if obj, ok := value.(map[string]any); ok {
				if in, ok := obj["in"].([]any); ok && len(obj) == 1 {
					items = append(items, &Filter{Op: FilterIn, Key: key, Values: in})
				} else if ex, ok := obj["exists"].(bool); ok && ex && len(obj) == 1 {
					items = append(items, &Filter{Op: FilterExists, Key: key})
				} else {
					return nil, UnsupportedFilter("Unsupported filter for key '%s'.", key)
				}
			} else {
				items = append(items, &Filter{Op: FilterEq, Key: key, Value: value})
			}
		}
	}
	if len(items) == 1 {
		return items[0], nil
	}
	return &Filter{Op: FilterAnd, Items: items}, nil
}

// Matches is the reference evaluation of a filter. Adapters must return the same result.
func (f *Filter) Matches(metadata map[string]any) bool {
	if f == nil {
		return true
	}
	switch f.Op {
	case FilterEq:
		v, ok := metadata[f.Key]
		return ok && jsonEqual(v, f.Value)
	case FilterIn:
		v, ok := metadata[f.Key]
		if !ok {
			return false
		}
		for _, candidate := range f.Values {
			if jsonEqual(v, candidate) {
				return true
			}
		}
		return false
	case FilterExists:
		_, ok := metadata[f.Key]
		return ok
	case FilterAnd:
		for _, item := range f.Items {
			if !item.Matches(metadata) {
				return false
			}
		}
		return true
	case FilterOr:
		for _, item := range f.Items {
			if item.Matches(metadata) {
				return true
			}
		}
		return false
	}
	return false
}

// String renders the filter deterministically (used in cache keys).
func (f *Filter) String() string {
	if f == nil {
		return "null"
	}
	raw, _ := json.Marshal(f.canonical())
	return string(raw)
}

func (f *Filter) canonical() any {
	switch f.Op {
	case FilterEq:
		return []any{"eq", f.Key, f.Value}
	case FilterIn:
		return []any{"in", f.Key, f.Values}
	case FilterExists:
		return []any{"exists", f.Key}
	default:
		items := make([]any, len(f.Items))
		for i, it := range f.Items {
			items[i] = it.canonical()
		}
		return []any{string(f.Op), items}
	}
}

// jsonEqual compares two JSON values, treating all numbers as float64.
func jsonEqual(a, b any) bool {
	return reflect.DeepEqual(normalizeJSON(a), normalizeJSON(b))
}

func normalizeJSON(v any) any {
	switch x := v.(type) {
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case int32:
		return float64(x)
	case float32:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = normalizeJSON(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = normalizeJSON(item)
		}
		return out
	}
	return v
}
