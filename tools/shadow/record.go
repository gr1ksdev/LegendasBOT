package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

type updateEnvelope struct {
	UpdateID int64 `json:"update_id"`
}

// newRecordHandler returns an HTTP handler that persists every incoming
// update (redacted) under updatesDir and forwards the original request to
// upstream.
func newRecordHandler(upstream *url.URL, updatesDir string) http.Handler {
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "read body", http.StatusBadRequest)
			return
		}
		if len(body) > 0 {
			if err := saveUpdate(updatesDir, body); err != nil {
				fmt.Fprintf(os.Stderr, "aviso: falha ao gravar update: %v\n", err)
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		proxy.ServeHTTP(w, r)
	})
}

func saveUpdate(updatesDir string, body []byte) error {
	redacted, err := RedactJSON(body)
	if err != nil {
		return err
	}
	var env updateEnvelope
	_ = json.Unmarshal(redacted, &env)
	name := fmt.Sprintf("%020d_%d.json", time.Now().UnixNano(), env.UpdateID)
	return os.WriteFile(filepath.Join(updatesDir, name), redacted, 0o644)
}

func runRecord(args []string) error {
	fs := flag.NewFlagSet("record", flag.ContinueOnError)
	listen := fs.String("listen", ":7001", "endereço local do proxy de gravação")
	upstream := fs.String("upstream", "http://localhost:7000", "URL base do app v2 (o path é preservado)")
	dir := fs.String("dir", "./shadow-data", "diretório de saída")
	if err := fs.Parse(args); err != nil {
		return err
	}

	u, err := url.Parse(*upstream)
	if err != nil {
		return err
	}

	updatesDir := filepath.Join(*dir, "updates")
	if err := os.MkdirAll(updatesDir, 0o755); err != nil {
		return err
	}

	fmt.Printf("gravando updates de %s em %s (proxy em %s)\n", *upstream, updatesDir, *listen)
	return http.ListenAndServe(*listen, newRecordHandler(u, updatesDir))
}
