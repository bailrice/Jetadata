package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed web/*
var webFiles embed.FS

// CachedVault caches parsed tables in memory using os.Stat mod-time checks.
type CachedVault struct {
	base  Vault
	mu    sync.RWMutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	modTime time.Time
	rows    Table
}

func NewCachedVault(base Vault) *CachedVault {
	return &CachedVault{
		base:  base,
		cache: make(map[string]cacheEntry),
	}
}

func (c *CachedVault) Mode() string { return c.base.Mode() }
func (c *CachedVault) Root() string { return c.base.Root() }

func (c *CachedVault) filePathForTable(name string) string {
	if c.base.Mode() == "mini" {
		return c.base.Root()
	}
	if !strings.HasSuffix(name, ".json") {
		name += ".json"
	}
	return filepath.Join(c.base.Root(), "tables", name)
}

func (c *CachedVault) ReadTable(name string) (Table, error) {
	p := c.filePathForTable(name)
	info, err := os.Stat(p)
	if err == nil {
		c.mu.RLock()
		entry, ok := c.cache[name]
		c.mu.RUnlock()
		if ok && entry.modTime.Equal(info.ModTime()) {
			return entry.rows, nil
		}
	}

	rows, err := c.base.ReadTable(name)
	if err != nil {
		return nil, err
	}
	if info, statErr := os.Stat(p); statErr == nil {
		c.mu.Lock()
		c.cache[name] = cacheEntry{modTime: info.ModTime(), rows: rows}
		c.mu.Unlock()
	}
	return rows, nil
}

func (c *CachedVault) WriteTable(name string, rows Table) error {
	if err := c.base.WriteTable(name, rows); err != nil {
		return err
	}
	c.mu.Lock()
	delete(c.cache, name)
	c.mu.Unlock()
	return nil
}

func (c *CachedVault) ReadView(name string) (map[string]any, error) {
	return c.base.ReadView(name)
}

func (c *CachedVault) WriteView(name string, view map[string]any) error {
	return c.base.WriteView(name, view)
}

func (c *CachedVault) ListTables() ([]string, error) {
	return c.base.ListTables()
}

func writeJSONResp(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func startServer(vaultPath, addr string, serveUI bool, webDir string) error {
	base, err := OpenVault(vaultPath)
	if err != nil {
		return err
	}
	v := NewCachedVault(base)
	mux := http.NewServeMux()

	if serveUI {
		sub, err := fs.Sub(webFiles, "web")
		if err != nil {
			return err
		}
		mux.Handle("/", http.FileServer(http.FS(sub)))
	}

	if webDir != "" {
		appFS := http.FileServer(http.Dir(webDir))
		mux.Handle("/app/", http.StripPrefix("/app/", appFS))
	}

	mux.HandleFunc("GET /api/tables", func(w http.ResponseWriter, r *http.Request) {
		tables, err := v.ListTables()
		if err != nil {
			writeJSONResp(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"tables": tables})
	})

	mux.HandleFunc("POST /api/query", func(w http.ResponseWriter, r *http.Request) {
		var spec QuerySpec
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&spec); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		res, err := ExecuteQuery(v, spec)
		if err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSONResp(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/mutate", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Spec   MutationSpec `json:"spec"`
			DryRun bool         `json:"dry_run"`
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		res, err := ExecuteMutation(v, req.Spec, req.DryRun)
		if err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSONResp(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/analyze", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			File string `json:"file"`
			Lib  string `json:"lib"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		if req.Lib == "" {
			req.Lib = filepath.Join(vaultPath, "field_library.json")
		}
		lib, err := LoadFieldLibrary(req.Lib)
		if err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		report, err := AnalyzeFile(req.File, lib)
		if err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSONResp(w, http.StatusOK, report)
	})

	mux.HandleFunc("POST /api/import", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Spec   ImportSpec `json:"spec"`
			DryRun bool       `json:"dry_run"`
			Strict bool       `json:"strict"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		libPath := req.Spec.FieldLibrary
		if libPath == "" {
			libPath = filepath.Join(vaultPath, "field_library.json")
		}
		lib, err := LoadFieldLibrary(libPath)
		if err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		report, err := RunImport(v, req.Spec, lib, req.DryRun, req.Strict)
		if err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSONResp(w, http.StatusOK, report)
	})

	mode := "API sidecar"
	if serveUI {
		mode = "Web UI + API"
	}
	fmt.Printf("qj %s listening on http://%s (vault: %s)\n", mode, addr, vaultPath)
	if webDir != "" {
		fmt.Printf("App UI serving %s at http://%s/app/\n", webDir, addr)
	}
	return http.ListenAndServe(addr, mux)
}
