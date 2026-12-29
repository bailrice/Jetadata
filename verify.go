package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type VaultManifest struct {
	UpdatedAt string            `json:"updated_at"`
	Files     map[string]string `json:"files"` // relative path -> sha256 hex
}

type VerifyReport struct {
	OK       bool     `json:"ok"`
	Checked  int      `json:"checked"`
	Problems []string `json:"problems,omitempty"`
	Healed   bool     `json:"healed,omitempty"`
}

func sha256File(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func isValidJSONFile(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return json.Valid(data)
}

func WriteManifest(vaultDir string) error {
	tablesDir := filepath.Join(vaultDir, "tables")
	entries, err := os.ReadDir(tablesDir)
	if err != nil {
		return err
	}
	m := VaultManifest{
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		Files:     make(map[string]string),
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		full := filepath.Join(tablesDir, e.Name())
		if !isValidJSONFile(full) {
			return fmt.Errorf("refusing to sign invalid JSON file: %s", e.Name())
		}
		h, err := sha256File(full)
		if err != nil {
			return err
		}
		m.Files[filepath.ToSlash(filepath.Join("tables", e.Name()))] = h
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	outPath := filepath.Join(vaultDir, "manifest.json")
	tmpPath := outPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, outPath)
}

func VerifyVault(vaultDir, backupQJZ, passphrase string, heal bool) (VerifyReport, error) {
	report := VerifyReport{OK: true}
	manifestPath := filepath.Join(vaultDir, "manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return report, fmt.Errorf("missing manifest.json (run with -write-manifest first): %w", err)
	}
	var m VaultManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		report.OK = false
		report.Problems = append(report.Problems, "manifest.json is corrupted or unreadable")
	} else {
		for rel, expectedHash := range m.Files {
			report.Checked++
			full := filepath.Join(vaultDir, filepath.FromSlash(rel))
			if !isValidJSONFile(full) {
				report.OK = false
				report.Problems = append(report.Problems, fmt.Sprintf("%s: invalid JSON (possible corruption or unapproved encryption)", rel))
				continue
			}
			actualHash, err := sha256File(full)
			if err != nil {
				report.OK = false
				report.Problems = append(report.Problems, fmt.Sprintf("%s: unreadable (%v)", rel, err))
				continue
			}
			if actualHash != expectedHash {
				report.OK = false
				report.Problems = append(report.Problems, fmt.Sprintf("%s: SHA-256 mismatch", rel))
			}
		}
	}

	if !report.OK && heal {
		if backupQJZ == "" {
			return report, fmt.Errorf("vault failed verification; provide -backup <file.qjz> to heal")
		}
		// Quarantine the damaged vault directory by renaming it instead of deleting.
		quarantine := vaultDir + ".quarantine." + time.Now().Format("20060102_150405")
		if err := os.Rename(vaultDir, quarantine); err != nil {
			return report, fmt.Errorf("failed to quarantine damaged vault: %w", err)
		}
		if err := UnpackVault(backupQJZ, vaultDir, passphrase); err != nil {
			return report, fmt.Errorf("quarantined to %s, but unpack failed: %w", quarantine, err)
		}
		report.Healed = true
	}
	return report, nil
}