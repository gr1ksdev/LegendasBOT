package config

import (
	"strings"
	"testing"
)

func setEnv(t *testing.T, kv map[string]string) {
	t.Helper()
	for k, v := range kv {
		t.Setenv(k, v)
	}
}

func TestLoadDefaultsDev(t *testing.T) {
	setEnv(t, map[string]string{
		"TELEGRAM_BOT_TOKEN": "123:abc",
		"SECRET_KEY":         "curta",
	})

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AppEnv != EnvDev {
		t.Errorf("AppEnv = %q, quer dev", cfg.AppEnv)
	}
	if cfg.AppPort != defaultPort {
		t.Errorf("AppPort = %q, quer %q", cfg.AppPort, defaultPort)
	}
	if cfg.DatabaseURL == "" {
		t.Error("DatabaseURL deveria ter default em dev")
	}
	if cfg.Addr() != ":"+defaultPort {
		t.Errorf("Addr = %q", cfg.Addr())
	}
}

func TestLoadRequiresToken(t *testing.T) {
	setEnv(t, map[string]string{"TELEGRAM_BOT_TOKEN": ""})
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "TELEGRAM_BOT_TOKEN") {
		t.Fatalf("esperava erro de TELEGRAM_BOT_TOKEN, obteve %v", err)
	}
}

func TestLoadProdRequiresStrongSecret(t *testing.T) {
	setEnv(t, map[string]string{
		"APP_ENV":            EnvProd,
		"DATABASE_URL":       "postgres://x",
		"TELEGRAM_BOT_TOKEN": "123:abc",
		"SECRET_KEY":         "curta",
	})
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "SECRET_KEY") {
		t.Fatalf("esperava erro de SECRET_KEY, obteve %v", err)
	}
}

func TestLoadWebhookRequiresSecret(t *testing.T) {
	setEnv(t, map[string]string{
		"TELEGRAM_BOT_TOKEN":      "123:abc",
		"WEBHOOK_URL":             "https://example.com/webhook",
		"TELEGRAM_WEBHOOK_SECRET": "",
	})
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "TELEGRAM_WEBHOOK_SECRET") {
		t.Fatalf("esperava erro de TELEGRAM_WEBHOOK_SECRET, obteve %v", err)
	}
}

func TestLoadInvalidOwnerID(t *testing.T) {
	setEnv(t, map[string]string{
		"TELEGRAM_BOT_TOKEN": "123:abc",
		"OWNER_ID":           "abc",
	})
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "OWNER_ID") {
		t.Fatalf("esperava erro de OWNER_ID, obteve %v", err)
	}
}
