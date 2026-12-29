package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch cmd {
	case "init":
		err = cmdInit(args)
	case "split":
		err = cmdSplit(args)
	case "analyze":
		err = cmdAnalyze(args)
	case "import":
		err = cmdImport(args)
	case "query":
		err = cmdQuery(args)
	case "mutate":
		err = cmdMutate(args)
	case "pack":
		err = cmdPack(args)
	case "unpack":
		err = cmdUnpack(args)
	case "serve":
		err = cmdServe(args, false)
	case "ui":
		err = cmdServe(args, true)
	case "help", "-h", "--help":
		printUsage()
	case "verify":
		err = cmdVerify(args)
	case "search":
		fs := flag.NewFlagSet("search", flag.ExitOnError)
		vaultPath := fs.String("vault", ".", "path to folder vault, .qj.json, or .qjz")
		tableName := fs.String("table", "", "table name or path (e.g. tables/clues.json)")
		queryText := fs.String("q", "", "keyword search query")
		fieldsFlag := fs.String("fields", "", "comma-separated fields to index (empty = all)")
		topK := fs.Int("limit", 10, "max results to return")
		_ = fs.Parse(os.Args[2:])

		if *tableName == "" || *queryText == "" {
			fmt.Fprintln(os.Stderr, "usage: qj search -vault <path> -table <table> -q <keywords> [-fields a,b] [-limit 10]")
			os.Exit(1)
		}

		v, err := OpenVault(*vaultPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		rows, err := v.ReadTable(*tableName)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}

		var fields []string
		if *fieldsFlag != "" {
			for _, f := range strings.Split(*fieldsFlag, ",") {
				if trimmed := strings.TrimSpace(f); trimmed != "" {
					fields = append(fields, trimmed)
				}
			}
		}

		idx := BuildBM25Index(rows, fields)
		results := idx.Search(*queryText, *topK)
		out, _ := json.MarshalIndent(results, "", "  ")
		fmt.Println(string(out))
	default:
		err = fmt.Errorf("unknown command %q", cmd)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func cmdInit(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: qj init <vault_dir_or_file.qj.json>")
	}
	target := args[0]
	if strings.HasSuffix(strings.ToLower(target), ".qj.json") {
		if err := InitMiniVault(target); err != nil {
			return err
		}
		fmt.Printf("Initialized Mini-Vault: %s\n", target)
		return nil
	}
	if err := InitFolderVault(target); err != nil {
		return err
	}
	fmt.Printf("Initialized Folder Vault: %s\n", target)
	return nil
}

func cmdSplit(args []string) error {
	fs := flag.NewFlagSet("split", flag.ContinueOnError)
	outDir := fs.String("out", "", "destination folder vault path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 || *outDir == "" {
		return fmt.Errorf("usage: qj split -out <vault_dir> <file.qj.json>")
	}
	if err := SplitMiniVault(fs.Arg(0), *outDir); err != nil {
		return err
	}
	fmt.Printf("Split %s -> %s\n", fs.Arg(0), *outDir)
	return nil
}

func cmdAnalyze(args []string) error {
	fs := flag.NewFlagSet("analyze", flag.ContinueOnError)
	libPath := fs.String("lib", "field_library.json", "path to field_library.json")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: qj analyze [-lib field_library.json] <file.csv|file.json>")
	}
	lib, err := LoadFieldLibrary(*libPath)
	if err != nil {
		return err
	}
	report, err := AnalyzeFile(fs.Arg(0), lib)
	if err != nil {
		return err
	}
	out, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(out))
	return nil
}

func cmdImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	vaultPath := fs.String("vault", ".", "folder vault path or .qj.json file")
	specPath := fs.String("spec", "", "path to ImportSpec JSON file")
	dryRun := fs.Bool("dry-run", false, "preview import counts and warnings without writing")
	strict := fs.Bool("strict", false, "fail on unmapped/drifted columns")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *specPath == "" {
		return fmt.Errorf("usage: qj import -spec <map.json> [-vault .] [-dry-run] [-strict]")
	}
	data, err := os.ReadFile(*specPath)
	if err != nil {
		return err
	}
	var spec ImportSpec
	if err := decodeStrictJSON(data, &spec); err != nil {
		return err
	}
	libPath := spec.FieldLibrary
	if libPath == "" {
		libPath = "field_library.json"
	}
	lib, err := LoadFieldLibrary(libPath)
	if err != nil {
		return err
	}
	v, err := OpenVault(*vaultPath)
	if err != nil {
		return err
	}
	report, err := RunImport(v, spec, lib, *dryRun, *strict)
	if err != nil {
		return err
	}
	out, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(out))
	return nil
}

func cmdQuery(args []string) error {
	fs := flag.NewFlagSet("query", flag.ContinueOnError)
	vaultPath := fs.String("vault", ".", "folder vault path or .qj.json file")
	specPath := fs.String("q", "", "path to QuerySpec JSON file (reads stdin if empty)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var data []byte
	var err error
	if *specPath != "" {
		data, err = os.ReadFile(*specPath)
	} else {
		data, err = io.ReadAll(os.Stdin)
	}
	if err != nil {
		return err
	}
	var spec QuerySpec
	if err := decodeStrictJSON(data, &spec); err != nil {
		return err
	}
	v, err := OpenVault(*vaultPath)
	if err != nil {
		return err
	}
	res, err := ExecuteQuery(v, spec)
	if err != nil {
		return err
	}
	out, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(out))
	return nil
}

func cmdMutate(args []string) error {
	fs := flag.NewFlagSet("mutate", flag.ContinueOnError)
	vaultPath := fs.String("vault", ".", "folder vault path or .qj.json file")
	specPath := fs.String("q", "", "path to MutationSpec JSON file (reads stdin if empty)")
	dryRun := fs.Bool("dry-run", false, "preview affected row count without writing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var data []byte
	var err error
	if *specPath != "" {
		data, err = os.ReadFile(*specPath)
	} else {
		data, err = io.ReadAll(os.Stdin)
	}
	if err != nil {
		return err
	}
	var spec MutationSpec
	if err := decodeStrictJSON(data, &spec); err != nil {
		return err
	}
	v, err := OpenVault(*vaultPath)
	if err != nil {
		return err
	}
	res, err := ExecuteMutation(v, spec, *dryRun)
	if err != nil {
		return err
	}
	out, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(out))
	return nil
}

func cmdPack(args []string) error {
	fs := flag.NewFlagSet("pack", flag.ContinueOnError)
	outPath := fs.String("o", "", "output .qjz archive path")
	encrypt := fs.Bool("encrypt", false, "encrypt archive with AES-256-GCM")
	key := fs.String("key", os.Getenv("QJ_KEY"), "passphrase for encryption (defaults to QJ_KEY env var)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 || *outPath == "" {
		return fmt.Errorf("usage: qj pack -o <out.qjz> [-encrypt] [-key <pass>] <vault_dir>")
	}
	pass := ""
	if *encrypt {
		if *key == "" {
			return fmt.Errorf("-encrypt requires -key <passphrase> or QJ_KEY env var")
		}
		pass = *key
	}
	if err := PackVault(fs.Arg(0), *outPath, pass); err != nil {
		return err
	}
	fmt.Printf("Packed %s -> %s\n", fs.Arg(0), *outPath)
	return nil
}

func cmdUnpack(args []string) error {
	fs := flag.NewFlagSet("unpack", flag.ContinueOnError)
	outDir := fs.String("o", "", "destination folder path")
	key := fs.String("key", os.Getenv("QJ_KEY"), "passphrase if archive is encrypted (defaults to QJ_KEY env var)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 || *outDir == "" {
		return fmt.Errorf("usage: qj unpack -o <dest_dir> [-key <pass>] <file.qjz>")
	}
	if err := UnpackVault(fs.Arg(0), *outDir, *key); err != nil {
		return err
	}
	fmt.Printf("Unpacked %s -> %s\n", fs.Arg(0), *outDir)
	return nil
}

func cmdServe(args []string, serveUI bool) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	vaultPath := fs.String("vault", ".", "folder vault path or .qj.json file")
	addr := fs.String("addr", "127.0.0.1:8080", "localhost listen address")
	webDir := fs.String("web", "", "optional directory of static web files to serve at /app/")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return startServer(*vaultPath, *addr, serveUI, *webDir)
}

func cmdVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	vaultPath := fs.String("vault", ".", "folder vault path")
	writeManifest := fs.Bool("write-manifest", false, "generate/update manifest.json hashes")
	heal := fs.Bool("heal", false, "quarantine damaged vault and rebuild from -backup")
	backup := fs.String("backup", "", "path to clean .qjz backup snapshot for -heal")
	key := fs.String("key", os.Getenv("QJ_KEY"), "passphrase if backup .qjz is encrypted")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *writeManifest {
		if err := WriteManifest(*vaultPath); err != nil {
			return err
		}
		fmt.Printf("Updated manifest.json in %s\n", *vaultPath)
		return nil
	}
	report, err := VerifyVault(*vaultPath, *backup, *key, *heal)
	if err != nil {
		return err
	}
	out, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(out))
	return nil
}

func printUsage() {
	fmt.Println(`qj — Jatabase (JSON-native relational engine)

Usage:
  qj init <vault_dir | file.qj.json>              Scaffold a Folder Vault or Mini-Vault
  qj split -out <dir> <file.qj.json>              Graduate a Mini-Vault into a Folder Vault
  qj analyze [-lib field_library.json] <file>     Profile raw JSON/CSV data
  qj import -spec <map.json> [-vault .]           Normalize & split data into tables/
  qj query -q <view.json> [-vault .]              Execute a declarative QuerySpec
  qj mutate -q <change.json> [-vault .]           Execute insert/update/delete
  qj pack -o <out.qjz> [-encrypt] [-key <p>] <d>  Create a plain or encrypted .qjz snapshot
  qj unpack -o <dir> [-key <p>] <file.qjz>        Extract a plain or encrypted .qjz snapshot
  qj serve [-vault .] [-addr 127.0.0.1:8080]      Start local HTTP API sidecar
  qj ui [-vault .] [-addr 127.0.0.1:8080]         Start embedded Web UI + API`)
}
