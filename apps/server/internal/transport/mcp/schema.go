package mcp

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// object is a JSON object, used for schemas and payloads.
type object = map[string]any

// validate checks arguments against the subset of JSON Schema the tool schemas use: type,
// required, additionalProperties, properties, minLength, maxLength, minimum, maximum and enum.
// It returns the first problem as a message, or "". Like the reference, "format" is not checked.
func validate(schema object, args object) string {
	if req, ok := schema["required"].([]string); ok {
		for _, name := range req {
			if _, present := args[name]; !present {
				return fmt.Sprintf("'%s' is a required property", name)
			}
		}
	}
	props, _ := schema["properties"].(object)
	if extra, ok := schema["additionalProperties"].(bool); ok && !extra {
		var unexpected []string
		for k := range args {
			if _, known := props[k]; !known {
				unexpected = append(unexpected, "'"+k+"'")
			}
		}
		if len(unexpected) > 0 {
			sort.Strings(unexpected)
			verb := "was"
			if len(unexpected) > 1 {
				verb = "were"
			}
			return fmt.Sprintf("Additional properties are not allowed (%s %s unexpected)", strings.Join(unexpected, ", "), verb)
		}
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		prop, ok := props[k].(object)
		if !ok {
			continue
		}
		if msg := validateValue(prop, args[k]); msg != "" {
			return k + ": " + msg
		}
	}
	return ""
}

func repr(v any) string {
	if s, ok := v.(string); ok {
		return "'" + s + "'"
	}
	data, _ := json.Marshal(v)
	return string(data)
}

func validateValue(schema object, v any) string {
	if t, ok := schema["type"].(string); ok && !hasType(v, t) {
		return fmt.Sprintf("%s is not of type '%s'", repr(v), t)
	}
	switch val := v.(type) {
	case string:
		n := len([]rune(val))
		if lo, ok := schema["minLength"].(int); ok && n < lo {
			return fmt.Sprintf("%s is too short", repr(val))
		}
		if hi, ok := schema["maxLength"].(int); ok && n > hi {
			return fmt.Sprintf("%s is too long", repr(val))
		}
		if enum, ok := schema["enum"].([]string); ok && !slices.Contains(enum, val) {
			quoted := make([]string, len(enum))
			for i, e := range enum {
				quoted[i] = "'" + e + "'"
			}
			return fmt.Sprintf("%s is not one of [%s]", repr(val), strings.Join(quoted, ", "))
		}
	case float64:
		if lo, ok := schema["minimum"].(int); ok && val < float64(lo) {
			return fmt.Sprintf("%s is less than the minimum of %d", repr(val), lo)
		}
		if hi, ok := schema["maximum"].(int); ok && val > float64(hi) {
			return fmt.Sprintf("%s is greater than the maximum of %d", repr(val), hi)
		}
	}
	return ""
}

func hasType(v any, t string) bool {
	switch t {
	case "string":
		_, ok := v.(string)
		return ok
	case "integer":
		f, ok := v.(float64)
		return ok && f == math.Trunc(f) && !math.IsInf(f, 0)
	case "number":
		_, ok := v.(float64)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "object":
		_, ok := v.(object)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "null":
		return v == nil
	}
	return true
}
