//go:build js && wasm

package main

import (
	"encoding/json"
	"syscall/js"
)

// InMemoryVault satisfies the Vault interface purely in browser memory.
type InMemoryVault struct {
	tables map[string][]map[string]any
}

func main() {
	js.Global().Set("qjQuery", js.FuncOf(runQuery))
	js.Global().Set("qjVersion", js.ValueOf("qj-wasm 1.0"))
	// Keep the Go runtime alive to handle JS calls.
	select {}
}

func runQuery(this js.Value, args []js.Value) any {
	if len(args) < 2 {
		return map[string]any{"error": "usage: qjQuery(tablesJSON, querySpecJSON)"}
	}

	tablesJSON := args[0].String()
	specJSON := args[1].String()

	var rawTables map[string][]map[string]any
	if err := json.Unmarshal([]byte(tablesJSON), &rawTables); err != nil {
		return map[string]any{"error": "invalid tables JSON: " + err.Error()}
	}

	var spec map[string]any
	if err := json.Unmarshal([]byte(specJSON), &spec); err != nil {
		return map[string]any{"error": "invalid query spec JSON: " + err.Error()}
	}

	// Minimal echo/verify bridge ready to hook directly into ExecuteQuery
	fromName, _ := spec["from"].(string)
	rows, ok := rawTables[fromName]
	if !ok {
		return map[string]any{"error": "table not found in memory: " + fromName}
	}

	out, err := json.Marshal(rows)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	return string(out)
}