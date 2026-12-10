// Package config carrega e valida a configuração do processo a partir do
// ambiente. Nada de variáveis globais mutáveis: o resultado é injetado.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config é a configuração completa do processo.
type Config struct {
	AppEnv      string
	AppPort     string
	DatabaseURL string
	RedisURL    string

	TelegramBotToken string
	TelegramAPIURL   string // vazio = API oficial; usado no shadow harness
	WebhookURL       string
	WebhookSecret    string
	WebAppURL        string

	JWTSecret string
	JWTIssuer string
	OwnerID   int64

	MetricsAddr  string
	SentryDSN    string
	DashboardDir string

	MTProtoAppID   int
	MTProtoAppHash string

	// Login de desenvolvimento (somente APP_ENV=dev).
	DevAuthEnabled bool
	DevUserID      int64
	DevRole        string
}

const (
	EnvDev  = "dev"
	EnvProd = "prod"

	defaultPort = "7000"
)

// Load lê o ambiente, aplica defaults de desenvolvimento e valida o resultado.
func Load() (Config, error) {
	cfg := Config{
		AppEnv:           env("APP_ENV", EnvDev),
		AppPort:          env("APP_PORT", defaultPort),
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		RedisURL:         env("REDIS_URL", "redis://localhost:6379"),
		TelegramBotToken: os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramAPIURL:   os.Getenv("TELEGRAM_API_URL"),
		WebhookURL:       os.Getenv("WEBHOOK_URL"),
		WebhookSecret:    os.Getenv("TELEGRAM_WEBHOOK_SECRET"),
		WebAppURL:        os.Getenv("WEBAPP_URL"),
		JWTSecret:        os.Getenv("SECRET_KEY"),
		JWTIssuer:        env("JWT_ISSUER", "legendasbot-v3"),
		MetricsAddr:      env("METRICS_ADDR", "127.0.0.1:9090"),
		SentryDSN:        os.Getenv("SENTRY_DSN"),
		DashboardDir:     env("DASHBOARD_DIR", "./dashboard/dist"),
	}

	if cfg.DatabaseURL == "" && cfg.AppEnv != EnvProd {
		cfg.DatabaseURL = "postgres://postgres:postgres@localhost:5432/legendasbot?sslmode=disable"
	}

	cfg.DevRole = env("DEV_ROLE", "user")
	if raw := os.Getenv("DEV_AUTH_ENABLED"); raw != "" {
		enabled, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("DEV_AUTH_ENABLED inválido: %w", err)
		}
		cfg.DevAuthEnabled = enabled
	}
	if raw := os.Getenv("DEV_USER_ID"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return Config{}, fmt.Errorf("DEV_USER_ID inválido: %w", err)
		}
		cfg.DevUserID = id
	}

	cfg.MTProtoAppHash = os.Getenv("MTPROTO_APP_HASH")
	if raw := os.Getenv("MTPROTO_APP_ID"); raw != "" {
		if id, err := strconv.Atoi(raw); err == nil {
			cfg.MTProtoAppID = id
		}
	}

	if raw := os.Getenv("OWNER_ID"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return Config{}, fmt.Errorf("OWNER_ID inválido: %w", err)
		}
		cfg.OwnerID = id
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate retorna todos os problemas de configuração de uma vez.
func (c Config) Validate() error {
	var problems []string

	switch c.AppEnv {
	case EnvDev, EnvProd:
	default:
		problems = append(problems, "APP_ENV deve ser dev ou prod")
	}

	if _, err := strconv.Atoi(c.AppPort); err != nil {
		problems = append(problems, "APP_PORT deve ser numérico")
	}
	if c.DatabaseURL == "" {
		problems = append(problems, "DATABASE_URL é obrigatória")
	}
	if c.RedisURL == "" {
		problems = append(problems, "REDIS_URL é obrigatória")
	}
	if c.TelegramBotToken == "" {
		problems = append(problems, "TELEGRAM_BOT_TOKEN é obrigatória")
	}
	if c.WebhookURL != "" && c.WebhookSecret == "" {
		problems = append(problems, "TELEGRAM_WEBHOOK_SECRET é obrigatória quando WEBHOOK_URL está definida")
	}
	if c.JWTSecret == "" {
		problems = append(problems, "SECRET_KEY é obrigatória")
	}
	if c.AppEnv == EnvProd && len(c.JWTSecret) < 32 {
		problems = append(problems, "SECRET_KEY deve ter ao menos 32 caracteres em produção")
	}
	switch c.DevRole {
	case "user", "admin", "owner":
	default:
		problems = append(problems, "DEV_ROLE deve ser user, admin ou owner")
	}
	if c.DevAuthEnabled {
		if c.AppEnv != EnvDev {
			problems = append(problems, "DEV_AUTH_ENABLED só é permitido com APP_ENV=dev")
		}
		if c.DevUserID <= 0 {
			problems = append(problems, "DEV_USER_ID é obrigatório quando DEV_AUTH_ENABLED=true")
		}
	}

	if len(problems) > 0 {
		return fmt.Errorf("configuração inválida:\n- %s", strings.Join(problems, "\n- "))
	}
	return nil
}

// DevLoginEnabled indica se o endpoint de login de desenvolvimento está ativo.
// Dupla checagem defensiva: mesmo construída à mão em testes, prod nunca libera.
func (c Config) DevLoginEnabled() bool {
	return c.AppEnv == EnvDev && c.DevAuthEnabled && c.DevUserID > 0
}

// Addr é o endereço de escuta do servidor HTTP.
func (c Config) Addr() string {
	return ":" + c.AppPort
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
