package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Row map[string]any
type Table []Row

// Vault abstracts Folder Vaults and single-file Mini-Vaults (.qj.json).
type Vault interface {
	Mode() string
	Root() string
	ReadTable(name string) (Table, error)
	WriteTable(name string, rows Table) error
	ReadView(name string) (map[string]any, error)
	WriteView(name string, spec map[string]any) error
	ListTables() ([]string, error)
}

// OpenVault opens either a single-file Mini-Vault (.qj.json) or a Folder Vault.
// func OpenVault(path string) (Vault, error) {
// 	if strings.HasSuffix(strings.ToLower(path), ".qj.json") {
// 		return OpenMiniVault(path)
// 	}
// 	info, err := os.Stat(path)
// 	if err != nil {
// 		return nil, err
// 	}
// 	if !info.IsDir() {
// 		return nil, fmt.Errorf("expected a folder vault or .qj.json file: %s", path)
// 	}
// 	return &FolderVault{root: path}, nil
// }

func OpenVault(path string) (Vault, error) {
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".qjz") {
		return OpenZipVault(path)
	}
	if strings.HasSuffix(lower, ".qj.json") {
		return OpenMiniVault(path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("expected a folder vault, .qj.json, or .qjz file: %s", path)
	}
	return &FolderVault{root: path}, nil
}


// --- Folder Vault ---

type FolderVault struct {
	root string
}

func (v *FolderVault) Mode() string { return "folder" }
func (v *FolderVault) Root() string { return v.root }

func (v *FolderVault) resolveTablePath(name string) (string, error) {
	candidate := name
	if !strings.Contains(name, "/") && !strings.Contains(name, "\\") {
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".json") && !strings.HasSuffix(lower, ".jsonl") {
			candidate = filepath.Join("tables", name+".json")
		} else {
			candidate = filepath.Join("tables", name)
		}
	}
	return safeVaultPath(v.root, candidate)
}

func (v *FolderVault) resolveViewPath(name string) (string, error) {
	candidate := name
	if !strings.Contains(name, "/") && !strings.Contains(name, "\\") {
		if !strings.HasSuffix(strings.ToLower(name), ".json") {
			candidate = filepath.Join("views", name+".json")
		} else {
			candidate = filepath.Join("views", name)
		}
	}
	return safeVaultPath(v.root, candidate)
}

func (v *FolderVault) ListTables() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(v.root, "tables"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		lower := strings.ToLower(e.Name())
		if strings.HasSuffix(lower, ".json") || strings.HasSuffix(lower, ".jsonl") {
			out = append(out, filepath.ToSlash(filepath.Join("tables", e.Name())))
		}
	}
	return out, nil
}

func (v *FolderVault) ReadTable(name string) (Table, error) {
	full, err := v.resolveTablePath(name)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(strings.ToLower(full), ".jsonl") {
		return ReadJSONL(full)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	var rows Table
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("invalid JSON table %s: %w", name, err)
	}
	return rows, nil
}

func (v *FolderVault) WriteTable(name string, rows Table) error {
	full, err := v.resolveTablePath(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	if strings.HasSuffix(strings.ToLower(full), ".jsonl") {
		return WriteJSONL(full, rows)
	}
	data, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(full, data, 0o644)
}

func (v *FolderVault) ReadView(name string) (map[string]any, error) {
	full, err := v.resolveViewPath(name)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	var spec map[string]any
	if err := json.Unmarshal(data, &spec); err != nil {
		return nil, err
	}
	return spec, nil
}

func (v *FolderVault) WriteView(name string, spec map[string]any) error {
	full, err := v.resolveViewPath(name)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(full, data, 0o644)
}

// InitFolderVault scaffolds a standard Jatabase folder vault.
func InitFolderVault(dir string) error {
	for _, sub := range []string{"imports", "tables", "views", "assets"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return err
		}
	}
	libPath := filepath.Join(dir, "field_library.json")
	if _, err := os.Stat(libPath); os.IsNotExist(err) {
		starter := []byte("{\n  \"version\": \"1\",\n  \"fields\": {}\n}\n")
		if err := writeFileAtomic(libPath, starter, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// --- Mini-Vault (.qj.json) ---

type MiniVaultFile struct {
	QJVersion string                    `json:"qj_version"`
	Mode      string                    `json:"mode"`
	Tables    map[string]Table          `json:"tables"`
	Views     map[string]map[string]any `json:"views"`
}

type MiniVault struct {
	path string
	data MiniVaultFile
}

func (m *MiniVault) Mode() string { return "lite" }
func (m *MiniVault) Root() string { return filepath.Dir(m.path) }

func OpenMiniVault(path string) (*MiniVault, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file MiniVaultFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	if file.Tables == nil {
		file.Tables = make(map[string]Table)
	}
	if file.Views == nil {
		file.Views = make(map[string]map[string]any)
	}
	return &MiniVault{path: path, data: file}, nil
}

func (m *MiniVault) save() error {
	out, err := json.MarshalIndent(m.data, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(m.path, out, 0o644)
}

func (m *MiniVault) normalizeKey(name string) string {
	k := filepath.Base(name)
	k = strings.TrimSuffix(k, ".jsonl")
	k = strings.TrimSuffix(k, ".json")
	return k
}

func (m *MiniVault) ListTables() ([]string, error) {
	var out []string
	for k := range m.data.Tables {
		out = append(out, k)
	}
	return out, nil
}

func (m *MiniVault) ReadTable(name string) (Table, error) {
	k := m.normalizeKey(name)
	rows, ok := m.data.Tables[k]
	if !ok {
		return nil, fmt.Errorf("table %q not found in mini-vault", name)
	}
	return rows, nil
}

func (m *MiniVault) WriteTable(name string, rows Table) error {
	m.data.Tables[m.normalizeKey(name)] = rows
	return m.save()
}

func (m *MiniVault) ReadView(name string) (map[string]any, error) {
	k := m.normalizeKey(name)
	spec, ok := m.data.Views[k]
	if !ok {
		return nil, fmt.Errorf("view %q not found in mini-vault", name)
	}
	return spec, nil
}

func (m *MiniVault) WriteView(name string, spec map[string]any) error {
	m.data.Views[m.normalizeKey(name)] = spec
	return m.save()
}

// InitMiniVault creates a starter .qj.json single-file Mini-Vault.
func InitMiniVault(path string) error {
	file := MiniVaultFile{
		QJVersion: "1",
		Mode:      "lite",
		Tables:    map[string]Table{},
		Views:     map[string]map[string]any{},
	}
	out, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, out, 0o644)
}

// SplitMiniVault graduates a .qj.json Mini-Vault into a full Folder Vault.
func SplitMiniVault(miniPath, outDir string) error {
	mv, err := OpenMiniVault(miniPath)
	if err != nil {
		return err
	}
	if err := InitFolderVault(outDir); err != nil {
		return err
	}
	fv := &FolderVault{root: outDir}
	for name, rows := range mv.data.Tables {
		if err := fv.WriteTable(name, rows); err != nil {
			return err
		}
	}
	for name, spec := range mv.data.Views {
		if err := fv.WriteView(name, spec); err != nil {
			return err
		}
	}
	return nil
}