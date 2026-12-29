package main

import (
	"fmt"
	"math"
	"strings"
)

type QuerySpec struct {
	From   string         `json:"from"`
	Union  []string       `json:"union,omitempty"`
	Where  map[string]any `json:"where,omitempty"`
	Join   *JoinSpec      `json:"join,omitempty"`
	Pivot  *PivotSpec     `json:"pivot,omitempty"`
	Select []string       `json:"select,omitempty"`
	Limit  int            `json:"limit,omitempty"`
}

type JoinSpec struct {
	From     string   `json:"from"`
	Type     string   `json:"type,omitempty"` // "inner" (default), "left", "right"
	OnLeft   []string `json:"on_left"`
	OnRight  []string `json:"on_right"`
	As       string   `json:"as,omitempty"`
}

type PivotSpec struct {
	GroupBy []string          `json:"group_by"`
	Metrics map[string]string `json:"metrics"` // outputName -> "sum:field" | "count:*" | "avg:field" | "min:field" | "max:field"
}

func compositeKey(row Row, fields []string) string {
	parts := make([]string, len(fields))
	for i, f := range fields {
		parts[i] = fmt.Sprint(GetPath(row, f))
	}
	return strings.Join(parts, "\x00")
}

func ExecuteQuery(v Vault, spec QuerySpec) (Table, error) {
	if spec.From == "" {
		return nil, fmt.Errorf("query requires 'from' table")
	}

	// 1. From + Union
	table, err := v.ReadTable(spec.From)
	if err != nil {
		return nil, err
	}
	for _, u := range spec.Union {
		more, err := v.ReadTable(u)
		if err != nil {
			return nil, err
		}
		table = append(table, more...)
	}

	// 2. Where
	if len(spec.Where) > 0 {
		var filtered Table
		for _, row := range table {
			ok, err := matchFilter(row, spec.Where)
			if err != nil {
				return nil, err
			}
			if ok {
				filtered = append(filtered, row)
			}
		}
		table = filtered
	}

	// 3. Join (inner / left / right) with single or composite keys
	if spec.Join != nil {
		table, err = runJoin(v, table, *spec.Join)
		if err != nil {
			return nil, err
		}
	}

	// 4. Pivot / Aggregation
	if spec.Pivot != nil {
		table, err = runPivot(table, *spec.Pivot)
		if err != nil {
			return nil, err
		}
	}

	// 5. Select (Projection)
	if len(spec.Select) > 0 {
		projected := make(Table, len(table))
		for i, row := range table {
			nr := make(Row, len(spec.Select))
			for _, f := range spec.Select {
				nr[f] = GetPath(row, f)
			}
			projected[i] = nr
		}
		table = projected
	}

	// 6. Limit
	if spec.Limit > 0 && spec.Limit < len(table) {
		table = table[:spec.Limit]
	}

	return table, nil
}

func runJoin(v Vault, left Table, js JoinSpec) (Table, error) {
	if len(js.OnLeft) == 0 || len(js.OnLeft) != len(js.OnRight) {
		return nil, fmt.Errorf("join requires matching non-empty on_left and on_right key lists")
	}
	joinType := strings.ToLower(js.Type)
	if joinType == "" {
		joinType = "inner"
	}
	if joinType != "inner" && joinType != "left" && joinType != "right" {
		return nil, fmt.Errorf("unsupported join type %q", js.Type)
	}

	right, err := v.ReadTable(js.From)
	if err != nil {
		return nil, err
	}

	merge := func(l, r Row) Row {
		m := make(Row, len(l)+len(r))
		for k, val := range l {
			m[k] = val
		}
		for k, val := range r {
			if js.As != "" {
				m[js.As+"."+k] = val
			} else {
				m[k] = val
			}
		}
		return m
	}

	var out Table
	if joinType == "right" {
		index := make(map[string][]Row)
		for _, l := range left {
			k := compositeKey(l, js.OnLeft)
			index[k] = append(index[k], l)
		}
		for _, r := range right {
			k := compositeKey(r, js.OnRight)
			if matches, ok := index[k]; ok {
				for _, l := range matches {
					out = append(out, merge(l, r))
				}
			} else {
				out = append(out, merge(Row{}, r))
			}
		}
		return out, nil
	}

	index := make(map[string][]Row)
	for _, r := range right {
		k := compositeKey(r, js.OnRight)
		index[k] = append(index[k], r)
	}
	for _, l := range left {
		k := compositeKey(l, js.OnLeft)
		if matches, ok := index[k]; ok {
			for _, r := range matches {
				out = append(out, merge(l, r))
			}
		} else if joinType == "left" {
			out = append(out, merge(l, Row{}))
		}
	}
	return out, nil
}

func runPivot(table Table, ps PivotSpec) (Table, error) {
	groups := make(map[string]Table)
	var order []string
	for _, row := range table {
		k := compositeKey(row, ps.GroupBy)
		if _, exists := groups[k]; !exists {
			order = append(order, k)
		}
		groups[k] = append(groups[k], row)
	}

	out := make(Table, 0, len(order))
	for _, k := range order {
		rows := groups[k]
		res := make(Row)
		for _, g := range ps.GroupBy {
			res[g] = GetPath(rows[0], g)
		}
		for outName, expr := range ps.Metrics {
			parts := strings.SplitN(expr, ":", 2)
			if len(parts) != 2 {
				return nil, fmt.Errorf("invalid pivot metric %q (expected fn:field)", expr)
			}
			fn, field := strings.ToLower(parts[0]), parts[1]
			val, err := aggregate(fn, field, rows)
			if err != nil {
				return nil, err
			}
			res[outName] = val
		}
		out = append(out, res)
	}
	return out, nil
}

func aggregate(fn, field string, rows Table) (any, error) {
	if fn == "count" {
		if field == "*" {
			return len(rows), nil
		}
		c := 0
		for _, r := range rows {
			if GetPath(r, field) != nil {
				c++
			}
		}
		return c, nil
	}

	var sum float64
	minV := math.Inf(1)
	maxV := math.Inf(-1)
	n := 0
	for _, r := range rows {
		if f, ok := toFloat(GetPath(r, field)); ok {
			sum += f
			if f < minV {
				minV = f
			}
			if f > maxV {
				maxV = f
			}
			n++
		}
	}
	switch fn {
	case "sum":
		return sum, nil
	case "avg":
		if n == 0 {
			return 0.0, nil
		}
		return sum / float64(n), nil
	case "min":
		if n == 0 {
			return nil, nil
		}
		return minV, nil
	case "max":
		if n == 0 {
			return nil, nil
		}
		return maxV, nil
	default:
		return nil, fmt.Errorf("unsupported pivot aggregator %q", fn)
	}
}