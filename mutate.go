package main

import (
	"fmt"
	"strings"
)

type MutationSpec struct {
	Op       string         `json:"op"` // "insert", "update", "delete"
	Table    string         `json:"table"`
	Rows     []Row          `json:"rows,omitempty"`
	Where    map[string]any `json:"where,omitempty"`
	Set      map[string]any `json:"set,omitempty"`
	AllowAll bool           `json:"allow_all,omitempty"`
}

type MutationResult struct {
	Op       string `json:"op"`
	Table    string `json:"table"`
	Affected int    `json:"affected"`
	DryRun   bool   `json:"dry_run"`
}

func ExecuteMutation(v Vault, spec MutationSpec, dryRun bool) (MutationResult, error) {
	op := strings.ToLower(spec.Op)
	if spec.Table == "" {
		return MutationResult{}, fmt.Errorf("mutation requires 'table'")
	}

	rows, err := v.ReadTable(spec.Table)
	if err != nil {
		if op == "insert" {
			rows = Table{}
		} else {
			return MutationResult{}, err
		}
	}

	affected := 0
	var next Table

	switch op {
	case "insert":
		if len(spec.Rows) == 0 {
			return MutationResult{}, fmt.Errorf("insert requires non-empty 'rows'")
		}
		next = append(rows, spec.Rows...)
		affected = len(spec.Rows)

	case "update":
		if len(spec.Where) == 0 && !spec.AllowAll {
			return MutationResult{}, fmt.Errorf("refusing update without 'where' (set allow_all: true to override)")
		}
		if len(spec.Set) == 0 {
			return MutationResult{}, fmt.Errorf("update requires non-empty 'set'")
		}
		next = make(Table, len(rows))
		for i, r := range rows {
			match := true
			if len(spec.Where) > 0 {
				match, err = matchFilter(r, spec.Where)
				if err != nil {
					return MutationResult{}, err
				}
			}
			if match {
				for k, val := range spec.Set {
					if err := setPath(r, k, val, nil); err != nil {
						return MutationResult{}, err
					}
				}
				affected++
			}
			next[i] = r
		}

	case "delete":
		if len(spec.Where) == 0 && !spec.AllowAll {
			return MutationResult{}, fmt.Errorf("refusing delete without 'where' (set allow_all: true to override)")
		}
		for _, r := range rows {
			match := true
			if len(spec.Where) > 0 {
				match, err = matchFilter(r, spec.Where)
				if err != nil {
					return MutationResult{}, err
				}
			}
			if match {
				affected++
				continue
			}
			next = append(next, r)
		}

	default:
		return MutationResult{}, fmt.Errorf("unsupported mutation op %q", spec.Op)
	}

	if !dryRun {
		if err := v.WriteTable(spec.Table, next); err != nil {
			return MutationResult{}, err
		}
	}

	return MutationResult{
		Op:       op,
		Table:    spec.Table,
		Affected: affected,
		DryRun:   dryRun,
	}, nil
}