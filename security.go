package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// safeVaultPath enforces that all file paths stay strictly inside vaultRoot
// and end in .json or .jsonl.
func safeVaultPath(vaultRoot, userPath string) (string, error) {
	if strings.TrimSpace(userPath) == "" {
		return "", fmt.Errorf("empty table path")
	}
	if filepath.IsAbs(userPath) {
		return "", fmt.Errorf("absolute paths are not allowed: %q", userPath)
	}

	cleanRoot, err := filepath.Abs(vaultRoot)
	if err != nil {
		return "", err
	}
	target := filepath.Join(cleanRoot, filepath.Clean(userPath))
	rel, err := filepath.Rel(cleanRoot, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid table path: %q escapes vault", userPath)
	}

	ext := strings.ToLower(filepath.Ext(target))
	if ext != ".json" && ext != ".jsonl" {
		return "", fmt.Errorf("only .json or .jsonl files are allowed inside vault: %q", userPath)
	}
	return target, nil
}

// decodeStrictJSON decodes JSON into dst while rejecting unknown fields.
func decodeStrictJSON(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

// writeFileAtomic writes data to <path>.tmp and swaps it into place via os.Rename.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}