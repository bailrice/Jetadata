package main

import (
	"archive/zip"
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// ZipVault is a read-only Vault backed directly by a .qjz zip archive.
type ZipVault struct {
	path   string
	zr     *zip.ReadCloser
	files  map[string]*zip.File // normalized slash path -> zip entry
	closed bool
}

func OpenZipVault(path string) (*ZipVault, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open .qjz archive %s: %w", path, err)
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		norm := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(f.Name)), "./")
		files[norm] = f
	}
	return &ZipVault{
		path:  path,
		zr:    zr,
		files: files,
	}, nil
}

func (z *ZipVault) Close() error {
	if z.closed {
		return nil
	}
	z.closed = true
	return z.zr.Close()
}

func (z *ZipVault) Mode() string { return "zip" }
func (z *ZipVault) Root() string { return z.path }

func (z *ZipVault) ListTables() ([]string, error) {
	var out []string
	for name := range z.files {
		if strings.HasPrefix(name, "tables/") {
			lower := strings.ToLower(name)
			if strings.HasSuffix(lower, ".json") || strings.HasSuffix(lower, ".jsonl") {
				out = append(out, name)
			}
		}
	}
	return out, nil
}

func (z *ZipVault) findFile(name string, defaultDir string) (*zip.File, error) {
	clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(name)), "./")
	if f, ok := z.files[clean]; ok {
		return f, nil
	}
	if !strings.Contains(clean, "/") {
		for _, cand := range []string{
			defaultDir + "/" + clean,
			defaultDir + "/" + clean + ".json",
			defaultDir + "/" + clean + ".jsonl",
		} {
			if f, ok := z.files[cand]; ok {
				return f, nil
			}
		}
	}
	// Fallback: match regardless of top-level folder prefix inside the zip
	for k, f := range z.files {
		if strings.HasSuffix(k, "/"+clean) ||
			strings.HasSuffix(k, "/"+clean+".json") ||
			strings.HasSuffix(k, "/"+clean+".jsonl") {
			return f, nil
		}
	}
	return nil, fmt.Errorf("file %q not found in .qjz archive", name)
}

func (z *ZipVault) ReadTable(name string) (Table, error) {
	f, err := z.findFile(name, "tables")
	if err != nil {
		return nil, err
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	if strings.HasSuffix(strings.ToLower(f.Name), ".jsonl") {
		var rows Table
		scanner := bufio.NewScanner(rc)
		scanner.Buffer(make([]byte, 64*1024), 10*1024*1024)
		lineNum := 0
		for scanner.Scan() {
			lineNum++
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var row Row
			if err := json.Unmarshal([]byte(line), &row); err != nil {
				return nil, fmt.Errorf("invalid JSONL in %s line %d: %w", f.Name, lineNum, err)
			}
			rows = append(rows, row)
		}
		if err := scanner.Err(); err != nil {
			return nil, err
		}
		return rows, nil
	}

	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	var rows Table
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("invalid JSON table %s in archive: %w", f.Name, err)
	}
	return rows, nil
}

func (z *ZipVault) WriteTable(name string, rows Table) error {
	return fmt.Errorf("read-only .qjz archive: cannot write table %q (unpack first)", name)
}

func (z *ZipVault) ReadView(name string) (map[string]any, error) {
	f, err := z.findFile(name, "views")
	if err != nil {
		return nil, err
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	var spec map[string]any
	if err := json.Unmarshal(data, &spec); err != nil {
		return nil, err
	}
	return spec, nil
}

func (z *ZipVault) WriteView(name string, spec map[string]any) error {
	return fmt.Errorf("read-only .qjz archive: cannot write view %q (unpack first)", name)
}