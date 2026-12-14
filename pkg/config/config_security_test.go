package config

import (
	"strings"
	"testing"
)

func TestWebhookSecretMinimum32(t *testing.T) {
	preserveConfigEnv(t)
	setEnv(t, map[string]string{
		"APP_ENV": "dev", "MODE": "polling",
		"TELEGRAM_WEBHOOK_SECRET": "curto123",
	})
	err := Validate()
	if err == nil || !strings.Contains(err.Error(), "32") {
		t.Fatalf("secret curto deveria falhar exigindo 32: %v", err)
	}
	setEnv(t, map[string]string{
		"TELEGRAM_WEBHOOK_SECRET": strings.Repeat("a", 32),
	})
	if err := Validate(); err != nil {
		t.Fatalf("secret de 32 deveria passar: %v", err)
	}
}

func TestCORSWildcardRejected(t *testing.T) {
	preserveConfigEnv(t)
	setEnv(t, map[string]string{"APP_ENV": "dev", "MODE": "polling"})
	CORSAllowOrigins = []string{"*"}
	err := Validate()
	if err == nil || !strings.Contains(err.Error(), "CORS_ALLOW_ORIGINS") {
		t.Fatalf("CORS '*' com credenciais deveria falhar: %v", err)
	}
}
