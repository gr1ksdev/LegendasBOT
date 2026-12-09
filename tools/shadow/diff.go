package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"reflect"
)

// volatileKeys are removed before comparing payloads: they change on every
// run and carry no behavioral meaning.
var volatileKeys = map[string]bool{
	"message_id": true,
	"date":       true,
	"random_id":  true,
}

func loadEntries(path string) ([]map[string]any, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var entries []map[string]any
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 1<<20), 8<<20)
	for scanner.Scan() {
		var e map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("%s: linha inválida: %w", path, err)
		}
		entries = append(entries, normalizeEntry(e))
	}
	return entries, scanner.Err()
}

func normalizeEntry(e map[string]any) map[string]any {
	out := map[string]any{"method": e["method"]}
	payload, ok := e["payload"].(map[string]any)
	if !ok {
		out["payload"] = e["payload"]
		return out
	}

	clean := map[string]any{}
	for k, v := range payload {
		if volatileKeys[k] {
			continue
		}
		clean[k] = v
	}
	out["payload"] = clean
	return out
}

func diffEntries(a, b []map[string]any, maxReport int) []string {
	var diffs []string
	total := len(a)
	if len(b) > total {
		total = len(b)
	}

	for i := 0; i < total && len(diffs) < maxReport; i++ {
		switch {
		case i >= len(a):
			diffs = append(diffs, fmt.Sprintf("[%d] só na v3: %v", i, b[i]["method"]))
		case i >= len(b):
			diffs = append(diffs, fmt.Sprintf("[%d] só na v2: %v", i, a[i]["method"]))
		case !reflect.DeepEqual(a[i], b[i]):
			diffs = append(diffs, fmt.Sprintf("[%d] divergência em %v:\n  v2: %v\n  v3: %v", i, a[i]["method"], a[i]["payload"], b[i]["payload"]))
		}
	}
	return diffs
}

func runDiff(args []string) error {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	aPath := fs.String("a", "", "log de saída da v2 (JSONL)")
	bPath := fs.String("b", "", "log de saída da v3 (JSONL)")
	maxReport := fs.Int("max", 20, "máximo de divergências reportadas")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *aPath == "" || *bPath == "" {
		return fmt.Errorf("informe -a e -b")
	}

	a, err := loadEntries(*aPath)
	if err != nil {
		return err
	}
	b, err := loadEntries(*bPath)
	if err != nil {
		return err
	}

	diffs := diffEntries(a, b, *maxReport)
	if len(diffs) == 0 {
		fmt.Printf("sem divergências (%d chamadas comparadas)\n", len(a))
		return nil
	}
	for _, d := range diffs {
		fmt.Println(d)
	}
	return fmt.Errorf("%d divergência(s) encontrada(s)", len(diffs))
}
