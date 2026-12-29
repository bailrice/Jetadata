package main

import (
	"fmt"
	"sort"
)

type FieldProfile struct {
	Path            string         `json:"path"`
	Types           map[string]int `json:"types"`
	TypeConflict    bool           `json:"type_conflict"`
	NullCount       int            `json:"null_count"`
	UniqueCount     int            `json:"unique_count"`
	UniquenessRatio float64        `json:"uniqueness_ratio"`
	CandidateKey    bool           `json:"candidate_key"`
	SuggestedField  string         `json:"suggested_field,omitempty"`
}

type AnalyzeReport struct {
	File     string         `json:"file"`
	RowCount int            `json:"row_count"`
	Fields   []FieldProfile `json:"fields"`
}

func flattenRow(prefix string, val any, out map[string]any) {
	switch m := val.(type) {
	case map[string]any:
		for k, v := range m {
			next := k
			if prefix != "" {
				next = prefix + "." + k
			}
			flattenRow(next, v, out)
		}
	case Row:
		for k, v := range m {
			next := k
			if prefix != "" {
				next = prefix + "." + k
			}
			flattenRow(next, v, out)
		}
	default:
		out[prefix] = val
	}
}

func detectType(v any) string {
	if v == nil {
		return "null"
	}
	switch v.(type) {
	case string:
		return "string"
	case float64, float32, int, int64:
		return "number"
	case bool:
		return "bool"
	case []any:
		return "array"
	default:
		return "other"
	}
}

func AnalyzeFile(path string, lib FieldLibrary) (AnalyzeReport, error) {
	rows, err := LoadRawRecords(path)
	if err != nil {
		return AnalyzeReport{}, err
	}

	type stats struct {
		types     map[string]int
		nullCount int
		seen      map[string]bool
	}
	fieldStats := map[string]*stats{}

	for _, row := range rows {
		flat := map[string]any{}
		flattenRow("", row, flat)
		for k, v := range flat {
			if _, ok := fieldStats[k]; !ok {
				fieldStats[k] = &stats{types: map[string]int{}, seen: map[string]bool{}}
			}
			st := fieldStats[k]
			t := detectType(v)
			if t == "null" || v == "" {
				st.nullCount++
				continue
			}
			st.types[t]++
			st.seen[fmt.Sprint(v)] = true
		}
	}

	// Ensure missing keys across rows are counted as nulls
	keys := make([]string, 0, len(fieldStats))
	for k := range fieldStats {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	total := len(rows)
	profiles := make([]FieldProfile, 0, len(keys))
	for _, k := range keys {
		st := fieldStats[k]
		nonNull := 0
		for _, c := range st.types {
			nonNull += c
		}
		nulls := total - nonNull
		unique := len(st.seen)
		ratio := 0.0
		if nonNull > 0 {
			ratio = float64(unique) / float64(nonNull)
		}
		suggested, _ := lib.SuggestField(k)
		profiles = append(profiles, FieldProfile{
			Path:            k,
			Types:           st.types,
			TypeConflict:    len(st.types) > 1,
			NullCount:       nulls,
			UniqueCount:     unique,
			UniquenessRatio: ratio,
			CandidateKey:    total > 0 && nulls == 0 && unique == total,
			SuggestedField:  suggested,
		})
	}

	return AnalyzeReport{
		File:     path,
		RowCount: total,
		Fields:   profiles,
	}, nil
}