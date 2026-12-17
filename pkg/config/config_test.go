package config

import (
	"os"
	"strings"
	"testing"
)

var configEnvKeys = []string{
	"TELEGRAM_BOT_TOKEN", "OWNER_ID", "SECRET_KEY", "REDIS_HOST",
	"APP_ENV", "APP_PORT", "DATABASE_FILE", "DATABASE_URL",
	"APP_URL", "WEBAPP_URL", "MODE", "TELEGRAM_WEBHOOK_SECRET",
	"DB_MAX_OPEN_CONNS", "DB_MAX_IDLE_CONNS", "TRUSTED_PROXIES",
	"BACKUP_URL_EXPIRATION", "TEMPLATE_ENCRYPTION_KEY",
	"BACKUP_DAILY_TIME", "BACKUP_DAILY_KIND", "BACKUP_DAILY_ENABLED",
}

// preserveConfigEnv salva os valores atuais das chaves de ambiente usadas
// pelo pacote e restaura tudo (com um novo Load) ao fim do teste.
func preserveConfigEnv(t *testing.T) {
	t.Helper()
	type entry struct {
		val string
		set bool
	}
	saved := map[string]entry{}
	for _, k := range configEnvKeys {
		v, ok := os.LookupEnv(k)
		saved[k] = entry{val: v, set: ok}
	}
	t.Cleanup(func() {
		for _, k := range configEnvKeys {
			if saved[k].set {
				os.Setenv(k, saved[k].val)
			} else {
				os.Unsetenv(k)
			}
		}
		Load()
	})
}

func setEnv(t *testing.T, kv map[string]string) {
	t.Helper()
	for k, v := range kv {
		os.Setenv(k, v)
	}
	Load()
}

func TestConfigValidation(t *testing.T) {
	t.Run("Valid default test mode config", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{
			"APP_ENV": "dev", "MODE": "", "APP_URL": "", "WEBAPP_URL": "",
			"DATABASE_URL": "", "DATABASE_FILE": "",
		})
		if err := Validate(); err != nil {
			t.Errorf("Expected config to be valid in test mode, got error: %v", err)
		}
	})

	t.Run("Fails when SECRET_KEY is too short (< 32 chars)", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{"SECRET_KEY": "short_secret_key", "APP_ENV": "dev"})

		err := Validate()
		if err == nil {
			t.Error("Expected validation error for short SECRET_KEY, got nil")
		}
	})

	t.Run("Fails when SECRET_KEY is the .env-example placeholder", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{"SECRET_KEY": placeholderSecret, "APP_ENV": "dev"})

		err := Validate()
		if err == nil {
			t.Error("Expected validation error for placeholder SECRET_KEY, got nil")
		}
	})

	t.Run("Fails when MODE is invalid", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{"MODE": "websocket", "APP_ENV": "dev"})

		err := Validate()
		if err == nil || !strings.Contains(err.Error(), "MODE") {
			t.Errorf("Expected MODE validation error, got: %v", err)
		}
	})

	t.Run("Webhook mode derives URL from APP_URL and auto-generates secret", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{
			"MODE":                    "webhook",
			"APP_URL":                 "https://example.com/",
			"TELEGRAM_WEBHOOK_SECRET": "",
		})

		if WebhookURL != "https://example.com/webhook" {
			t.Errorf("Expected derived WebhookURL https://example.com/webhook, got %q", WebhookURL)
		}
		if len(TelegramWebhookSecret) != 64 {
			t.Errorf("Expected auto-generated 64-char hex secret, got %d chars", len(TelegramWebhookSecret))
		}
		if err := Validate(); err != nil {
			t.Errorf("Expected webhook config to be valid, got error: %v", err)
		}
	})

	t.Run("Prod webhook requires explicit TELEGRAM_WEBHOOK_SECRET", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{
			"APP_ENV":                 "prod",
			"MODE":                    "webhook",
			"APP_URL":                 "https://example.com",
			"TELEGRAM_WEBHOOK_SECRET": "",
			"DATABASE_URL":            "postgres://user:pass@localhost:5432/db",
		})

		err := Validate()
		if err == nil || !strings.Contains(err.Error(), "TELEGRAM_WEBHOOK_SECRET") {
			t.Errorf("Expected TELEGRAM_WEBHOOK_SECRET validation error in prod webhook, got: %v", err)
		}
	})

	t.Run("Webhook mode rejects non-HTTPS APP_URL", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{
			"MODE":    "webhook",
			"APP_URL": "http://example.com",
			"APP_ENV": "dev",
		})

		err := Validate()
		if err == nil || !strings.Contains(err.Error(), "APP_URL") {
			t.Errorf("Expected APP_URL https validation error, got: %v", err)
		}
	})

	t.Run("Webhook secret with invalid characters fails", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{
			"MODE":                    "webhook",
			"APP_URL":                 "https://example.com",
			"TELEGRAM_WEBHOOK_SECRET": "invalid secret with spaces!",
			"APP_ENV":                 "dev",
		})

		err := Validate()
		if err == nil {
			t.Error("Expected validation error for TELEGRAM_WEBHOOK_SECRET with spaces/invalid chars, got nil")
		}
	})

	t.Run("Prod requires DATABASE_URL and APP_URL", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{
			"APP_ENV":       "prod",
			"MODE":          "polling",
			"APP_URL":       "",
			"WEBAPP_URL":    "",
			"DATABASE_URL":  "",
			"DATABASE_FILE": "",
		})

		err := Validate()
		if err == nil {
			t.Fatal("Expected validation errors in prod without DATABASE_URL/APP_URL, got nil")
		}
		if !strings.Contains(err.Error(), "DATABASE_URL") || !strings.Contains(err.Error(), "APP_URL") {
			t.Errorf("Expected DATABASE_URL and APP_URL in error, got: %v", err)
		}
	})

	t.Run("Dev defaults are automatic", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{
			"APP_ENV":       "dev",
			"DATABASE_FILE": "",
			"DATABASE_URL":  "",
			"REDIS_HOST":    "",
			"APP_URL":       "",
			"WEBAPP_URL":    "",
			"APP_PORT":      "7000",
			"MODE":          "",
		})

		if DatabaseFile != defaultSQLiteFile {
			t.Errorf("Expected dev DatabaseFile %q, got %q", defaultSQLiteFile, DatabaseFile)
		}
		if RedisAddr != defaultRedisAddr {
			t.Errorf("Expected default RedisAddr %q, got %q", defaultRedisAddr, RedisAddr)
		}
		if AppURL != "http://localhost:7000" {
			t.Errorf("Expected dev AppURL http://localhost:7000, got %q", AppURL)
		}
		if Mode != ModePolling {
			t.Errorf("Expected default Mode %q, got %q", ModePolling, Mode)
		}
		if WebhookURL != "" {
			t.Errorf("Expected empty WebhookURL in polling mode, got %q", WebhookURL)
		}
	})

	t.Run("WEBAPP_URL legacy alias fills APP_URL", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{
			"APP_ENV":    "dev",
			"APP_URL":    "",
			"WEBAPP_URL": "https://legado.example.com/",
		})

		if AppURL != "https://legado.example.com" {
			t.Errorf("Expected AppURL from WEBAPP_URL alias, got %q", AppURL)
		}
	})

	t.Run("DATABASE_FILE legacy alias fills DATABASE_URL", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{
			"APP_ENV":       "prod",
			"DATABASE_URL":  "",
			"DATABASE_FILE": "host=localhost user=postgres dbname=freddybot",
			"APP_URL":       "https://example.com",
		})

		if DatabaseURL != "host=localhost user=postgres dbname=freddybot" {
			t.Errorf("Expected DatabaseURL from DATABASE_FILE alias, got %q", DatabaseURL)
		}
	})
}

func TestDBPoolConfig(t *testing.T) {
	t.Run("Defaults 10/3 sem env", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{"DB_MAX_OPEN_CONNS": "", "DB_MAX_IDLE_CONNS": ""})
		if DBMaxOpenConns != 10 || DBMaxIdleConns != 3 {
			t.Errorf("esperava defaults 10/3, veio %d/%d", DBMaxOpenConns, DBMaxIdleConns)
		}
	})

	t.Run("Valores customizados", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{"DB_MAX_OPEN_CONNS": "25", "DB_MAX_IDLE_CONNS": "5"})
		if DBMaxOpenConns != 25 || DBMaxIdleConns != 5 {
			t.Errorf("esperava 25/5, veio %d/%d", DBMaxOpenConns, DBMaxIdleConns)
		}
	})

	t.Run("Inválido ou não-positivo cai no default", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{"DB_MAX_OPEN_CONNS": "abc", "DB_MAX_IDLE_CONNS": "0"})
		if DBMaxOpenConns != 10 || DBMaxIdleConns != 3 {
			t.Errorf("esperava defaults 10/3, veio %d/%d", DBMaxOpenConns, DBMaxIdleConns)
		}
		setEnv(t, map[string]string{"DB_MAX_OPEN_CONNS": "-4", "DB_MAX_IDLE_CONNS": " 7 "})
		if DBMaxOpenConns != 10 || DBMaxIdleConns != 7 {
			t.Errorf("esperava 10/7, veio %d/%d", DBMaxOpenConns, DBMaxIdleConns)
		}
	})

	t.Run("Idle maior que open é limitado ao open", func(t *testing.T) {
		preserveConfigEnv(t)
		setEnv(t, map[string]string{"DB_MAX_OPEN_CONNS": "4", "DB_MAX_IDLE_CONNS": "9"})
		if DBMaxOpenConns != 4 || DBMaxIdleConns != 4 {
			t.Errorf("esperava 4/4, veio %d/%d", DBMaxOpenConns, DBMaxIdleConns)
		}
	})
}

// S2: TRUSTED_PROXIES default restrito (loopback/privadas) e
// validação de entradas inválidas.
func TestTrustedProxiesConfig(t *testing.T) {
	preserveConfigEnv(t)

	os.Unsetenv("TRUSTED_PROXIES")
	Load()
	if len(TrustedProxies) == 0 {
		t.Fatal("default de TrustedProxies vazio: Gin confiaria em qualquer XFF")
	}
	for _, p := range TrustedProxies {
		if p == "0.0.0.0/0" || p == "::/0" {
			t.Fatalf("default confia em tudo: %v", TrustedProxies)
		}
	}

	os.Setenv("TRUSTED_PROXIES", "203.0.113.10, 198.51.100.0/24")
	Load()
	if len(TrustedProxies) != 2 || TrustedProxies[0] != "203.0.113.10" {
		t.Fatalf("TrustedProxies = %v", TrustedProxies)
	}

	os.Setenv("TRUSTED_PROXIES", "não-é-ip")
	Load()
	if err := Validate(); err == nil || !strings.Contains(err.Error(), "TRUSTED_PROXIES") {
		t.Fatalf("Validate deveria rejeitar proxy inválido, veio: %v", err)
	}
	os.Unsetenv("TRUSTED_PROXIES")
	Load()
}

// Default de trusted proxies é só loopback (rede privada inteira
// permitia forjar XFF de qualquer host interno).
func TestTrustedProxiesDefaultLoopbackOnly(t *testing.T) {
	preserveConfigEnv(t)
	os.Unsetenv("TRUSTED_PROXIES")
	Load()
	for _, p := range TrustedProxies {
		if p != "127.0.0.0/8" && p != "::1/128" {
			t.Fatalf("default fora do loopback: %v", TrustedProxies)
		}
	}
}

func TestBackupAndTemplateConfigValidation(t *testing.T) {
	preserveConfigEnv(t)
	setEnv(t, map[string]string{
		"BACKUP_URL_EXPIRATION":   "720h",
		"TEMPLATE_ENCRYPTION_KEY": "curta",
		"BACKUP_DAILY_TIME":       "25:99",
		"BACKUP_DAILY_KIND":       "tudo",
	})
	err := Validate()
	if err == nil {
		t.Fatal("Validate deveria rejeitar expiração/chave/horário/kind inválidos")
	}
	for _, want := range []string{"BACKUP_URL_EXPIRATION", "TEMPLATE_ENCRYPTION_KEY", "BACKUP_DAILY_TIME", "BACKUP_DAILY_KIND"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("erro sem %s: %v", want, err)
		}
	}
	if got := BackupURLExpirationDuration(); got.Hours() != 1 {
		t.Errorf("expiração com teto = %v, quer 1h", got)
	}
}
