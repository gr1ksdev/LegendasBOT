package main

import (
	"bytes"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"
)

func runReplay(args []string) error {
	fs := flag.NewFlagSet("replay", flag.ContinueOnError)
	target := fs.String("target", "http://localhost:7002/webhook", "URL do webhook de destino")
	secret := fs.String("secret", "", "valor do header X-Telegram-Bot-Api-Secret-Token")
	dir := fs.String("dir", "./shadow-data", "diretório com updates gravados")
	delay := fs.Duration("delay", 300*time.Millisecond, "intervalo entre updates")
	if err := fs.Parse(args); err != nil {
		return err
	}

	files, err := filepath.Glob(filepath.Join(*dir, "updates", "*.json"))
	if err != nil {
		return err
	}
	sort.Strings(files)
	if len(files) == 0 {
		return fmt.Errorf("nenhum update encontrado em %s", filepath.Join(*dir, "updates"))
	}

	client := &http.Client{Timeout: 30 * time.Second}
	for i, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			return err
		}

		req, err := http.NewRequest(http.MethodPost, *target, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		if *secret != "" {
			req.Header.Set("X-Telegram-Bot-Api-Secret-Token", *secret)
		}

		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("update %s: %w", filepath.Base(file), err)
		}
		resp.Body.Close()

		fmt.Printf("[%d/%d] %s -> %s\n", i+1, len(files), filepath.Base(file), resp.Status)
		if resp.StatusCode >= 300 {
			return fmt.Errorf("update %s retornou %s", filepath.Base(file), resp.Status)
		}
		time.Sleep(*delay)
	}
	return nil
}
