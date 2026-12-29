# Jatabase (CLI: `qj`) — System Architecture

## 1. Core Vision & Design Philosophy
**Jatabase** (with clean data called **Jata** and CLI binary **`qj`**) is a lightweight, single compiled Go utility designed to profile, cleanse, normalize, split, store, query, and mutate relational data from messy JSON/CSV files without heavy database servers.

* **Zero External Core Dependencies:** Built using Go's standard library (`encoding/json`, `flag`, `net/http`, `archive/zip`, `//go:embed`).
* **JSON-Native & Declarative:** Eliminates custom query languages, text/SQL parsers, and YAML in Phase 1. Every specification (imports, queries, mutations, field libraries) is a strict JSON AST decoded directly into Go structs—safe for JavaScript frontends and predictable for AI agents.
* **Language-Agnostic & Modular:** While the primary reference binary is compiled in Go, the plain-JSON storage and declarative specs act as the contract—allowing **Python**, **Rust**, or other languages to integrate directly via HTTP sidecar (`qj serve`), `stdin`/`stdout` subprocess pipes, or shared C-ABI libraries (`libqj`).
* **Dual Interface (80/20 Workflow):**
  * **CLI (`qj`):** Headless, scriptable automation for repeatable mass dumps, pipelines, cron jobs, and AI agent tool calls.
  * **Embedded Web UI (`qj ui`):** Lightweight local browser app bundled inside the binary via `//go:embed` for the 20% of data cleansing that requires human judgment (resolving ambiguous columns, confirming composite keys, inspecting drift, testing queries).
* **Primary Showcases:** General-purpose relational ETL/data cleansing, and data-driven applications such as **mystery games and interactive story engines** where characters, clues, timelines, alibis, and media assets live together in a portable folder.

---

## 2. Storage Modes (Jata Options)
Working data stays 100% transparent, human-readable, and Git-friendly—no hidden binary formats like SQLite. Local security relies on the host OS, Git, or encryption paradigm already in use.

### 2.1 Folder Vault (Full Mode)
A plain, human-readable directory for relational ETL, large CSV splits, mystery games/story worlds, and Git-tracked projects.

```text
my_vault/
├── field_library.json        # Canonical dictionary: names, aliases, types, normalization
├── imports/
│   └── sales_split.json      # Saved relational ImportSpec files
├── tables/
│   ├── customers.json        # Clean, normalized JSON tables (or .jsonl for huge sets)
│   ├── products.json
│   └── orders.json
├── views/
│   └── active_orders.json    # Saved QuerySpec views (queryable like tables)
└── assets/                   # Optional media/images (e.g., mystery game/story worlds)
```

### 2.2 Mini-Vault (Lite Mode — `.qj.json`)
A single human-readable JSON envelope containing `tables` and `views` inside one file—ideal for small local apps, personal trackers, micro-tools, and embedded app state with zero folder clutter. Uses the exact same `QuerySpec`, `MutationSpec`, and atomic temp-file-and-rename writes (`<file>.tmp` → `os.Rename()`).

```json
{
  "qj_version": "1",
  "mode": "lite",
  "tables": {
    "notes": [
      { "id": 1, "title": "Buy milk", "done": false, "tag": "errands" },
      { "id": 2, "title": "Sketch Jatabase", "done": true, "tag": "dev" }
    ],
    "tags": [
      { "tag": "errands", "color": "amber" },
      { "tag": "dev", "color": "blue" }
    ]
  },
  "views": {
    "open_notes": {
      "from": "notes",
      "where": { "done": false },
      "join": { "type": "left", "from": "tags", "on": ["tag", "tag"], "as": "meta" },
      "select": ["title", "meta.color"]
    }
  }
}
```
Graduate any Mini-Vault to a full Folder Vault with zero data loss using `qj split app.qj.json -out ./my_vault`.

### 2.3 Snapshots & Sharing (`.qjz`)
Optional standard `.zip` archives created via `qj pack` / `qj unpack` for backups, archiving, and sharing worlds. Never required for live querying (with optional read-only querying directly from `.qjz` possible in the future via `archive/zip`).

---

## 3. CLI Subcommands
| Command | Role |
| :--- | :--- |
| `qj init <vault>` | Scaffolds the vault directory structure and a starter `field_library.json`. |
| `qj analyze <file>` | Profiles raw JSON/CSV files (dot paths, type conflicts, nulls, uniqueness %, candidate keys) and suggests matches from `field_library.json`. |
| `qj import -spec <map.json>` | Runs normalization, deduplication, relational splitting, and drift detection into `tables/` (supports `--dry-run` and `--strict`). |
| `qj query -q <view.json>` | Executes a declarative `QuerySpec` from file or `stdin` and outputs JSON. |
| `qj mutate -q <change.json>` | Executes `insert`, `update`, or `delete` safely with atomic writes (supports `--dry-run`). |
| `qj ui` / `qj serve` | Starts the local HTTP API (`/api/analyze`, `/api/import`, `/api/query`, `/api/mutate`) and embedded visual mapper/sandbox. |
| `qj pack` / `qj unpack` | Compresses or extracts a vault folder to/from a portable `.qjz` zip snapshot. |
| `qj split <file.qj.json> -out <dir>` | Graduates a single-file Mini-Vault (Lite Mode) into a full Folder Vault. |

---

## 4. The Four Declarative JSON Specs

### 4.1 `field_library.json` (Canonical Dictionary)
Maps raw vendor variations and aliases to unified canonical field names, expected types, and normalization rules. Learns over time as users save new aliases from `qj ui`.

```json
{
  "customer_id": {
    "type": "string",
    "aliases": ["cust_id", "CustID", "customerId", "client_num", "meta.owner.id"],
    "description": "Unique identifier for a customer"
  },
  "email": {
    "type": "string",
    "aliases": ["e-mail", "email_address", "contact_email", "EmailAddr"],
    "normalize": ["trim", "lowercase"]
  },
  "order_total": {
    "type": "float",
    "aliases": ["total", "amount", "grand_total", "amt_usd", "order_amt"]
  },
  "city": {
    "type": "string",
    "aliases": ["town", "address.city", "billing_city", "ship_city"]
  }
}
```

### 4.2 `ImportSpec.json` (Normalization & Relational Split)
Supports 1-to-1 imports (`output`) or **1-to-many relational splitting** (`outputs`), turning a single flat spreadsheet into multiple deduplicated relational tables in one pass.

* **`file` (required):** Output JSON table path.
* **`primary_key` (optional):** Array of canonical fields (supports composite keys like `["order_num", "sku"]`).
* **`generate_key` (optional):** `"hash"` (deterministic SHA-256 `_key`) or `"auto_id"` (sequential `_row_id`) when no natural ID exists.
* **`dedupe` (optional):** Collapses duplicate rows matching `primary_key`.
* **`map` (required):** Raw source column → canonical target path (supports dot notation for nesting).
* **`types`, `defaults`, `normalize` (optional):** Enforce types (`string`, `int`, `float`, `bool`), fallback values, and string cleanup before deduplication/hashing.
* **Drift Detection:** Warns or exits non-zero on unmapped new columns or unexpected type changes during repeat mass dumps.

```json
{
  "input": "raw_sales_dump.csv",
  "field_library": "field_library.json",
  "outputs": {
    "customers": {
      "file": "customers.json",
      "primary_key": ["email"],
      "dedupe": true,
      "map": { "CustName": "name", "EmailAddr": "email", "City": "address.city" },
      "normalize": { "email": ["trim", "lowercase"] }
    },
    "orders": {
      "file": "orders.json",
      "primary_key": ["order_num", "sku"],
      "map": { "OrderNum": "order_num", "EmailAddr": "customer_email", "SKU": "sku", "Qty": "qty" },
      "types": { "qty": "int" }
    }
  }
}
```

### 4.3 `QuerySpec.json` (Reads & Saved Views)
Linear, flat execution pipeline—no recursive grammar or hidden subqueries:

```text
From / Union  ──►  Where  ──►  Join (inner/left/right)  ──►  Pivot (optional)  ──►  Select  ──►  Limit
```

* **`where`:** MongoDB-style allowlisted operators (`$eq`, `$ne`, `$gt`, `$gte`, `$lt`, `$lte`, `$in`, `$contains`, `$or`) with safe dot-path traversal (`GetPath`).
* **`join`:** Single or composite-key hash joins with `"type": "inner" | "left" | "right"`.
* **`union`:** Combines multiple tables/sources with optional `"dedupe": true`.
* **`pivot`:** Groups by `rows`, turns `columns` values into keys, and aggregates `values` using `agg` (`sum`, `count`, `avg`, `min`, `max`).
* **Saved Views:** Any `QuerySpec` stored in `views/` can be treated and queried like a table.

```json
{
  "from": "characters.json",
  "where": { "status": "active" },
  "join": {
    "type": "left",
    "from": "alibis.json",
    "on": ["id", "character_id"],
    "as": "alibi"
  },
  "select": ["name", "alibi.location", "alibi.verified"],
  "limit": 50
}
```

### 4.4 `MutationSpec.json` (Writes / CRUD)
Single spec using `"op": "insert" | "update" | "delete"`, reusing `matchFilter` for `where` and `setPath` for nested dot-path updates.

```json
{
  "op": "update",
  "table": "tables/customers.json",
  "where": { "email": "dave@test.com" },
  "set": { "address.city": "Austin", "active": true }
}
```

---

## 5. Security & Safety Model
1. **Zero SQL / Subquery Injection:** Strict Go structs decoded with `dec.DisallowUnknownFields()` permanently separate data values from query structure.
2. **Operator Allowlisting:** `evalOp` only allows explicit `$` operators; unknown `$` keys return an error to prevent NoSQL-style operator injection (e.g., `{ "email": { "$ne": "" } }`).
3. **Path Traversal Sandbox:** `safeVaultPath()` enforces that all file paths stay strictly inside the vault root and end in `.json`.
4. **Atomic Writes:** Writes go to `<file>.tmp` and swap into place via `os.Rename()` to prevent table corruption on crash.
5. **No Accidental Full-Table Wipes:** `update` and `delete` require a non-empty `where` clause unless `"allow_all": true` is explicitly provided.
6. **Mass Assignment & Path Guards:** `setPath` blocks empty segments, `$`-prefixed keys, excessive nesting depth, and overwriting protected internal fields (`_key`, `_row_id`, primary keys).

---

## 6. Performance Strategy
* **In-Memory Table Caching:** In `serve` / `ui` mode, cache parsed tables and reload only when `os.Stat` modification time changes.
* **Secondary Map Indexes:** Lightweight `map[string][]int` lookup maps for frequently filtered or joined fields.
* **Filter Before Join:** Running `Where` before `Join` shrinks the hash join working set.
* **Large Files:** Optional `.jsonl` streaming for tables that exceed comfortable RAM limits.
* **Search (Deferred):** No vector database required in the core binary; add pure-Go BM25 keyword search over text fields first if story/lore vaults ever need it, keeping embeddings as an optional external sidecar later.

---

## 7. Deployment & Cross-Language Integration
1. **Single-Binary Local App (`//go:embed`):** Bake `web/` HTML/CSS/JS straight into the `qj` binary. Full disk read/write access via `./qj ui -vault ./my_vault`.
2. **Sidecar Process Alongside Existing Server:** Run `./qj serve -vault ./data -addr 127.0.0.1:9090` behind Node/Python/PHP/Rust (or invoke via `stdin`/`stdout` pipes). Public server handles auth and maps incoming parameters (e.g., QSON URL strings) into strict `QuerySpec` JSON.
3. **Shared C-ABI Library (`libqj`):** Optionally compile with `cgo -buildmode=c-shared` for native in-process calls from Python (`ctypes`) or Rust (`extern "C"`).
4. **Browser-Only via WebAssembly (`qj.wasm`):** Compile the core engine with `GOOS=js GOARCH=wasm go build` for zero-server static web apps and interactive game demos (in-memory queries, saving mutations to `localStorage`/IndexedDB or file download).

---

## 8. Jatabase (`qj`) vs. QSON
* **Jatabase (`qj`)** is a complete relational JSON data engine, normalizer, vault manager, CLI, and embedded web UI.
* **QSON** (*Query-String Object Notation*) is only a URL query-string serialization format for passing nested objects over HTTP. They can be used together by parsing QSON on a web server and translating it into a safe, allowlisted **Jatabase `QuerySpec`**.
