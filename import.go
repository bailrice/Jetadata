package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

type OutputSpec struct {
	Table      string            `json:"table"`
	PrimaryKey []string          `json:"primary_key,omitempty"`
	Dedupe     bool              `json:"dedupe,omitempty"`
	HashKey    bool              `json:"hash_key,omitempty"` // generates _key from primary_key
	AutoID     bool              `json:"auto_id,omitempty"`  // generates sequential _row_id
	Split      map[string]string `json:"split,omitempty"`    // targetField -> delimiter (e.g. ",") for M:N cells
	Map        map[string]string `json:"map"`                // sourcePath -> targetField
}

type ImportSpec struct {
	Input        string                `json:"input"`
	FieldLibrary string                `json:"field_library,omitempty"`
	Output       *OutputSpec           `json:"output,omitempty"`  // 1-to-1
	Outputs      map[string]OutputSpec `json:"outputs,omitempty"` // 1-to-many / many-to-many
}

type ImportReport struct {
	DryRun   bool           `json:"dry_run"`
	Tables   map[string]int `json:"tables_written"`
	Warnings []string       `json:"warnings,omitempty"`
}

func makeHashKey(row Row, pk []string) string {
	parts := make([]string, len(pk))
	for i, f := range pk {
		parts[i] = fmt.Sprint(GetPath(row, f))
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:8])
}

func RunImport(v Vault, spec ImportSpec, lib FieldLibrary, dryRun, strict bool) (ImportReport, error) {
	rawRows, err := LoadRawRecords(spec.Input)
	if err != nil {
		return ImportReport{}, err
	}

	report := ImportReport{
		DryRun: dryRun,
		Tables: map[string]int{},
	}

	// Detect schema drift (unmapped incoming columns)
	mappedSources := map[string]bool{}
	collectMapped := func(ospec OutputSpec) {
		for src := range ospec.Map {
			mappedSources[src] = true
		}
	}
	if spec.Output != nil {
		collectMapped(*spec.Output)
	}
	for _, ospec := range spec.Outputs {
		collectMapped(ospec)
	}
	seenCols := map[string]bool{}
	for _, r := range rawRows {
		flat := map[string]any{}
		flattenRow("", r, flat)
		for k := range flat {
			if !seenCols[k] && !mappedSources[k] {
				seenCols[k] = true
				msg := fmt.Sprintf("drift warning: unmapped incoming column %q", k)
				if strict {
					return report, fmt.Errorf("%s (--strict enabled)", msg)
				}
				report.Warnings = append(report.Warnings, msg)
			}
		}
	}

	processOutput := func(name string, ospec OutputSpec) error {
		seenKeys := map[string]bool{}
		outRows := Table{}
		nextID := 1

		for _, raw := range rawRows {
			base := Row{}
			for src, dst := range ospec.Map {
				val := GetPath(raw, src)
				if def, ok := lib.Fields[dst]; ok {
					val = ApplyClean(val, def.Clean)
				}
				base[dst] = val
			}

			// Optional delimiter explode for many-to-many CSV cells
			expanded := []Row{base}
			for field, delim := range ospec.Split {
				var nextExpanded []Row
				for _, er := range expanded {
					s, ok := er[field].(string)
					if !ok || strings.TrimSpace(s) == "" {
						nextExpanded = append(nextExpanded, er)
						continue
					}
					for _, part := range strings.Split(s, delim) {
						clone := Row{}
						for k, val := range er {
							clone[k] = val
						}
						clone[field] = strings.TrimSpace(part)
						nextExpanded = append(nextExpanded, clone)
					}
				}
				expanded = nextExpanded
			}

			for _, row := range expanded {
				if ospec.Dedupe && len(ospec.PrimaryKey) > 0 {
					ck := compositeKey(row, ospec.PrimaryKey)
					if seenKeys[ck] {
						continue
					}
					seenKeys[ck] = true
				}
				if ospec.HashKey && len(ospec.PrimaryKey) > 0 {
					row["_key"] = makeHashKey(row, ospec.PrimaryKey)
				}
				if ospec.AutoID {
					row["_row_id"] = nextID
					nextID++
				}
				outRows = append(outRows, row)
			}
		}

		tableName := ospec.Table
		if tableName == "" {
			tableName = name
		}
		report.Tables[tableName] = len(outRows)

		if !dryRun {
			if err := v.WriteTable(tableName, outRows); err != nil {
				return err
			}
		}
		return nil
	}

	if spec.Output != nil {
		if err := processOutput(spec.Output.Table, *spec.Output); err != nil {
			return report, err
		}
	}
	for name, ospec := range spec.Outputs {
		if err := processOutput(name, ospec); err != nil {
			return report, err
		}
	}

	return report, nil
}