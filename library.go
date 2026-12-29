package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type FieldDef struct {
	Type    string   `json:"type,omitempty"`    // "string", "number", "bool", "any"
	Aliases []string `json:"aliases,omitempty"` // alternate raw header names
	Clean   []string `json:"clean,omitempty"`   // "trim", "lowercase"
}

type FieldLibrary struct {
	Version int                 `json:"version"`
	Fields  map[string]FieldDef `json:"fields"`
}

func LoadFieldLibrary(path string) (FieldLibrary, error) {
	var lib FieldLibrary
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return FieldLibrary{Version: 1, Fields: map[string]FieldDef{}}, nil
		}
		return lib, err
	}
	if err := json.Unmarshal(data, &lib); err != nil {
		return lib, fmt.Errorf("failed to parse field_library.json: %w", err)
	}
	if lib.Fields == nil {
		lib.Fields = map[string]FieldDef{}
	}
	return lib, nil
}

// normalizeName strips spaces, underscores, and dashes for fuzzy alias matching.
func normalizeName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "_", "")
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, " ", "")
	return s
}

// SuggestField matches a raw column/dot-path against canonical names and aliases.
func (lib FieldLibrary) SuggestField(rawName string) (string, bool) {
	norm := normalizeName(rawName)
	for canonical, def := range lib.Fields {
		if normalizeName(canonical) == norm {
			return canonical, true
		}
		for _, alias := range def.Aliases {
			if normalizeName(alias) == norm {
				return canonical, true
			}
		}
	}
	return "", false
}

// ApplyClean applies cleanup rules ("trim", "lowercase") to string values.
func ApplyClean(val any, rules []string) any {
	s, ok := val.(string)
	if !ok {
		return val
	}
	for _, r := range rules {
		switch strings.ToLower(r) {
		case "trim":
			s = strings.TrimSpace(s)
		case "lowercase":
			s = strings.ToLower(s)
		}
	}
	return s
}

// LoadRawRecords reads either a CSV file or a JSON array file into []Row.
func LoadRawRecords(path string) (Table, error) {
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".csv") {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()

		reader := csv.NewReader(f)
		records, err := reader.ReadAll()
		if err != nil {
			return nil, err
		}
		if len(records) == 0 {
			return Table{}, nil
		}
		headers := records[0]
		out := make(Table, 0, len(records)-1)
		for _, rec := range records[1:] {
			row := make(Row, len(headers))
			for i, h := range headers {
				if i < len(rec) {
					row[strings.TrimSpace(h)] = rec[i]
				}
			}
			out = append(out, row)
		}
		return out, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rows Table
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}