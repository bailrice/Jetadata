# Jatabase (CLI: `qj`) — Development Plan

## Phase 1: Foundation & Storage Adapter (Core Engine)
Build the skeleton, security guardrails, and the two live storage modes so every later feature rests on a solid base.
- [ ] **Go Module & Subcommand Router:** Set up `main.go` using Go's standard library (`flag`, `os.Args`) to route `init`, `analyze`, `import`, `query`, `mutate`, `ui`/`serve`, `pack`/`unpack`, and `split`.
- [ ] **Security & Path Primitives:** Implement `safeVaultPath()`, strict JSON decoding with `dec.DisallowUnknownFields()`, and atomic temp-file-and-rename writes (`<file>.tmp` → `os.Rename()`).
- [ ] **Storage Interface (`Vault`):** Abstract reading/writing tables and views so the engine works identically against a **Folder Vault** (`tables/`, `views/`, `imports/`, `assets/`) and a **Mini-Vault** (single `.qj.json` file).
- [ ] **`qj init` & `qj split`:** Scaffold new vaults and support graduating a `.qj.json` Mini-Vault into a full Folder Vault.

## Phase 2: Query & Mutation Engine (`qj query` & `qj mutate`)
Get data moving safely in and out of tables before building the importer.
- [ ] **Dot-Path Helpers:** Implement `GetPath` and `setPath` (blocking empty segments, `$`-prefixed keys, excessive nesting depth, and protected fields like `_key` or `_row_id`).
- [ ] **Filter Engine (`matchFilter` & `evalOp`):** Implement the strict allowlist of operators (`$eq`, `$ne`, `$gt`, `$gte`, `$lt`, `$lte`, `$in`, `$contains`, `$or`), returning explicit errors on unknown `$` keys.
- [ ] **Linear Query Pipeline:** Wire up `From / Union → Where → Join (inner/left/right) → Pivot → Select → Limit`, supporting single and composite-key hash joins plus `sum`/`count`/`avg`/`min`/`max` pivot aggregators.
- [ ] **CRUD Mutations:** Implement `insert`, `update`, and `delete` with `--dry-run` support and mandatory `where` clauses (unless `"allow_all": true` is set).
- [ ] **Unit Tests:** Test operator injection attempts, path traversal attempts, empty-`where` wipes, composite joins, and pivots.

## Phase 3: Profiler, Field Library & Importer (`qj analyze` & `qj import`)
Build the ETL pipeline that handles messy real-world CSV/JSON data.
- [ ] **`field_library.json` Loader:** Normalize incoming column names and match against known aliases, types, and cleanup rules (`trim`, `lowercase`).
- [ ] **`qj analyze`:** Scan raw JSON/CSV files to output flattened dot-paths, detected type conflicts, null counts, uniqueness ratios, candidate keys, and auto-suggested matches from `field_library.json`.
- [ ] **`qj import`:** Support 1-to-1 (`output`) and 1-to-many relational splitting (`outputs`), composite `primary_key` deduplication, `hash` (`_key`) and `auto_id` (`_row_id`) generation, `--dry-run`, `--strict`, and schema drift detection warnings.

## Phase 4: Local API, Snapshots & Embedded Web UI (`qj ui`, `qj serve`, `qj pack`)
Add the human-in-the-loop workflow, portability, and cross-language integration.
- [ ] **In-Memory Caching:** In `serve` / `ui` mode, cache parsed tables with `os.Stat` mod-time checks and optional `map[string][]int` secondary indexes.
- [ ] **HTTP Sidecar (`qj serve`):** Bind to `127.0.0.1` and expose `/api/analyze`, `/api/import`, `/api/query`, and `/api/mutate` so Python, Rust, or Node apps can call `qj` over localhost.
- [ ] **Snapshots (`qj pack` / `qj unpack`):** Use Go's `archive/zip` to compress and extract vaults to/from `.qjz` files.
- [ ] **Embedded Web UI (`qj ui`):** Bundle a lightweight HTML/CSS/JS frontend via `//go:embed` for visual column mapping, saving new aliases back to `field_library.json`, inspecting drift, and testing queries interactively.

## Phase 5: Optional Extensions (Post-V1)
Keep these deferred until V1 is stable and in daily use.
- [ ] **WebAssembly Build (`qj.wasm`):** Compile the core engine with `GOOS=js GOARCH=wasm` for zero-server static web apps and mystery-game demos.
- [ ] **C-ABI Shared Library (`libqj`):** Optionally compile with `cgo -buildmode=c-shared` for native in-process calls from Python (`ctypes`) or Rust (`extern "C"`).
- [ ] **Large-Scale & Search:** Add `.jsonl` streaming for oversized tables, read-only querying directly from `.qjz` zips, and pure-Go BM25 keyword search for story/lore vaults.
