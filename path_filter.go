package main

import (
	"fmt"
	"strings"
)

const maxPathDepth = 10

// GetPath checks exact literal keys first (e.g., "orders.item" from a Join),
// then traverses nested JSON paths (e.g., "address.city").
func GetPath(row Row, path string) any {
	if val, ok := row[path]; ok {
		return val
	}
	parts := strings.Split(path, ".")
	var current any = row
	for _, p := range parts {
		switch m := current.(type) {
		case map[string]any:
			current = m[p]
		case Row:
			current = m[p]
		default:
			return nil
		}
	}
	return current
}

// setPath writes a value to a flat or nested dot-path while blocking
// empty segments, $-prefixed keys, excessive nesting, and protected fields.
func setPath(row Row, path string, val any, protected map[string]bool) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("empty path is not allowed")
	}
	parts := strings.Split(path, ".")
	if len(parts) > maxPathDepth {
		return fmt.Errorf("path %q exceeds max depth of %d", path, maxPathDepth)
	}
	for _, p := range parts {
		if p == "" {
			return fmt.Errorf("path %q contains an empty segment", path)
		}
		if strings.HasPrefix(p, "$") {
			return fmt.Errorf("path segment %q cannot start with '$'", p)
		}
	}
	rootKey := parts[0]
	if strings.HasPrefix(rootKey, "_") || (protected != nil && protected[rootKey]) {
		return fmt.Errorf("field %q is protected and cannot be modified", rootKey)
	}

	var current map[string]any = row
	for i := 0; i < len(parts)-1; i++ {
		p := parts[i]
		next, exists := current[p]
		if !exists || next == nil {
			child := make(map[string]any)
			current[p] = child
			current = child
			continue
		}
		switch m := next.(type) {
		case map[string]any:
			current = m
		case Row:
			current = map[string]any(m)
		default:
			return fmt.Errorf("cannot traverse into non-object field %q", p)
		}
	}
	current[parts[len(parts)-1]] = val
	return nil
}

// matchFilter evaluates a MongoDB-style JSON filter object against a row.
// Unknown $-prefixed operators return an explicit error (blocking operator injection).
func matchFilter(row Row, filter map[string]any) (bool, error) {
	for key, condition := range filter {
		if key == "$or" {
			list, ok := condition.([]any)
			if !ok {
				return false, fmt.Errorf("$or expects an array of filter objects")
			}
			matched := false
			for _, sub := range list {
				subMap, ok := sub.(map[string]any)
				if !ok {
					return false, fmt.Errorf("$or elements must be objects")
				}
				okMatch, err := matchFilter(row, subMap)
				if err != nil {
					return false, err
				}
				if okMatch {
					matched = true
					break
				}
			}
			if !matched {
				return false, nil
			}
			continue
		}
		if strings.HasPrefix(key, "$") {
			return false, fmt.Errorf("unknown filter operator %q", key)
		}

		actual := GetPath(row, key)
		if ops, ok := condition.(map[string]any); ok {
			for op, target := range ops {
				okOp, err := evalOp(op, actual, target)
				if err != nil {
					return false, err
				}
				if !okOp {
					return false, nil
				}
			}
		} else {
			if fmt.Sprint(actual) != fmt.Sprint(condition) {
				return false, nil
			}
		}
	}
	return true, nil
}

func evalOp(op string, actual, target any) (bool, error) {
	switch op {
	case "$eq":
		return fmt.Sprint(actual) == fmt.Sprint(target), nil
	case "$ne":
		return fmt.Sprint(actual) != fmt.Sprint(target), nil
	case "$gt":
		a, okA := toFloat(actual)
		b, okB := toFloat(target)
		return okA && okB && a > b, nil
	case "$gte":
		a, okA := toFloat(actual)
		b, okB := toFloat(target)
		return okA && okB && a >= b, nil
	case "$lt":
		a, okA := toFloat(actual)
		b, okB := toFloat(target)
		return okA && okB && a < b, nil
	case "$lte":
		a, okA := toFloat(actual)
		b, okB := toFloat(target)
		return okA && okB && a <= b, nil
	case "$contains":
		return strings.Contains(
			strings.ToLower(fmt.Sprint(actual)),
			strings.ToLower(fmt.Sprint(target)),
		), nil
	case "$in":
		list, ok := target.([]any)
		if !ok {
			return false, fmt.Errorf("$in expects an array")
		}
		for _, item := range list {
			if fmt.Sprint(actual) == fmt.Sprint(item) {
				return true, nil
			}
		}
		return false, nil
	default:
		return false, fmt.Errorf("disallowed or unknown operator %q", op)
	}
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}