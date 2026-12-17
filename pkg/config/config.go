package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

// isTestMode retorna true se o binario foi compilado com testes.
func isTestMode() bool {
	for _, arg := range os.Args {
		if strings.HasPrefix(arg, "-test.") {
			return true
		}
	}
	return false
}

// Bot-alvo da auditoria /checkbot (Telegram) e GET /api/admin/audit:
// os dois checam o MESMO bot. Antes a API checava o próprio bot
// (GetMe) e o Telegram o @XavolaBot — resultados divergentes.
const (
	AuditTargetBotID   int64 = 5986082367
	AuditTargetBotUser       = "@XavolaBot"
)

// Modos de transporte de updates do Telegram (variavel MODE).
const (
	ModePolling = "polling"
	ModeWebhook = "webhook"
)

const (
	defaultJWTIssuer    = "t.me/legendasbrbot"
	placeholderSecret   = "exemplo_chave_secreta_minimo_32_caracteres_12345"
	defaultRedisAddr    = "redis://localhost:6379"
	defaultSQLiteFile   = "database.db"
	defaultWebhookBytes = 32
	defaultDBMaxOpen    = 10
	defaultDBMaxIdle    = 3
)

var (
	TelegramBotToken      string
	DatabaseFile          string // legado: caminho SQLite em dev / alias da DSN em prod (use DATABASE_URL)
	RedisAddr             string
	OwnerID               int64
	SecretKey             string
	AppURL                string // URL publica do app (dashboard + base do webhook)
	Mode                  string // polling (default) | webhook
	WebhookURL            string // derivada: AppURL + "/webhook" quando MODE=webhook
	TelegramWebhookSecret string
	// webhookSecretFromEnv indica se o segredo veio de
	// TELEGRAM_WEBHOOK_SECRET (true) ou foi auto-gerado no boot (false).
	webhookSecretFromEnv bool
	AppPort              string
	AppEnv               string
	JWTIssuer            string
	CORSAllowOrigins     []string
	// TrustedProxies são os IPs/CIDRs de proxy reverso cujo
	// X-Forwarded-For o Gin pode confiar (TRUSTED_PROXIES, separados
	// por vírgula). Default: SOMENTE loopback. Confiar nas redes
	// privadas inteiras (default antigo) permitia forjar XFF de
	// qualquer host da rede interna se a porta do app vazasse.
	// Deploy com nginx em outro container: defina TRUSTED_PROXIES
	// com o CIDR da rede do proxy (o docker-compose deste repo já
	// faz isso com a sub-rede fixa do app-network).
	TrustedProxies []string
	DBMaxOpenConns int // pool do banco (DB_MAX_OPEN_CONNS, default 10)
	DBMaxIdleConns int // pool do banco (DB_MAX_IDLE_CONNS, default 3)
	// MetricsScrapeToken: token dedicado do Prometheus para GET /metrics
	// (METRICS_SCRAPE_TOKEN). Vazio = só JWT admin/owner, como antes.
	MetricsScrapeToken string

	// Cloudflare R2 & Backup PostgreSQL
	DatabaseURL         string
	R2AccountID         string
	R2AccessKeyID       string
	R2SecretAccessKey   string
	R2BackupBucket      string
	R2BackupPrefix      string
	BackupURLExpiration string
	BackupTimeout       string
	// TemplateEncryptionKey cifra os rascunhos (user_post_templates).
	// TEMPLATE_ENCRYPTION_KEY (mín. 32 chars) tem prioridade; vazio =
	// deriva de SECRET_KEY (como o .env-example já documentava).
	// A leitura tenta a chave atual, SECRET_KEY e a chave legada
	// hardcoded, então ligar a env não quebra rascunho antigo.
	TemplateEncryptionKey string
	// Backup diário agendado (A13): BACKUP_DAILY_ENABLED
	// (default: ligado quando o R2 está configurado; "false"
	// desliga), BACKUP_DAILY_TIME "HH:MM" em America/Sao_Paulo
	// (default 03:00) e BACKUP_DAILY_KIND essencial|full|both
	// (default both: pacote essencial + pg_dump quando houver
	// PostgreSQL).
	BackupDailyEnabled bool
	backupDailySet     bool
	BackupDailyTime    string
	BackupDailyKind    string
	// AuditRetentionDays: retenção da auditoria admin (admin_audit),
	// separada da retenção do log comum. Default 365 dias.
	AuditRetentionDays int
)

func init() {
	Load()
}

// Load recarrega as variáveis de ambiente para a estrutura global do pacote.
func Load() {
	if err := godotenv.Load(); err != nil {
		logger.Warn("CONFIG", "⚠️  .env não encontrado — usando variáveis de ambiente do container")
	}
	// LOG_LEVEL/LOG_FORMAT/LOG_COLOR podem vir do .env recém-carregado.
	logger.ConfigureFromEnv()

	TelegramBotToken = os.Getenv("TELEGRAM_BOT_TOKEN")
	if TelegramBotToken == "" && isTestMode() {
		TelegramBotToken = "test_TELEGRAM_BOT_TOKEN"
	}

	RedisAddr = os.Getenv("REDIS_HOST")
	if RedisAddr == "" {
		RedisAddr = defaultRedisAddr
	}

	DatabaseFile = os.Getenv("DATABASE_FILE") // legado: caminho SQLite (dev) — automatico se vazio

	AppEnv = os.Getenv("APP_ENV")
	if AppEnv == "" {
		AppEnv = "dev"
	}
	if AppEnv == "dev" && DatabaseFile == "" {
		DatabaseFile = defaultSQLiteFile
	}

	ownerStr := os.Getenv("OWNER_ID")
	if ownerStr != "" {
		if id, err := strconv.ParseInt(ownerStr, 10, 64); err == nil {
			OwnerID = id
		}
	} else if isTestMode() {
		OwnerID = 123456789
	}

	AppPort = os.Getenv("APP_PORT")
	if AppPort == "" {
		AppPort = "7000"
	}

	SecretKey = os.Getenv("SECRET_KEY")
	if SecretKey == "" && isTestMode() {
		SecretKey = "test_secret_key_must_be_at_least_32_bytes_long_for_hs256!"
	}

	// APP_URL: URL publica do app (links do dashboard e, no modo webhook, base da URL do webhook).
	// WEBAPP_URL e aceita como alias legado apenas como fallback.
	AppURL = strings.TrimRight(strings.TrimSpace(os.Getenv("APP_URL")), "/")
	if AppURL == "" {
		if legacy := strings.TrimRight(strings.TrimSpace(os.Getenv("WEBAPP_URL")), "/"); legacy != "" {
			logger.Warn("CONFIG", "⚠️ WEBAPP_URL esta depreciada — renomeie para APP_URL")
			AppURL = legacy
		}
	}
	if AppURL == "" && AppEnv != "prod" {
		AppURL = "http://localhost:" + AppPort
	}

	// MODE: transporte de updates (polling = default, webhook = HTTPS).
	Mode = strings.ToLower(strings.TrimSpace(os.Getenv("MODE")))
	if Mode == "" {
		Mode = ModePolling
	}

	TelegramWebhookSecret = os.Getenv("TELEGRAM_WEBHOOK_SECRET")
	webhookSecretFromEnv = TelegramWebhookSecret != ""
	if Mode == ModeWebhook && TelegramWebhookSecret == "" {
		// Auto-gerado por boot (apenas dev): o bot registra o secret no
		// SetWebhook a cada inicializacao. Em producao o Validate exige
		// TELEGRAM_WEBHOOK_SECRET explicito, para o segredo ser estavel
		// entre restarts e igual entre instancias.
		raw := make([]byte, defaultWebhookBytes)
		if _, err := rand.Read(raw); err == nil {
			TelegramWebhookSecret = hex.EncodeToString(raw)
		} else {
			logger.Error("CONFIG", "⛔ Falha ao gerar TELEGRAM_WEBHOOK_SECRET automatico: %v", err)
		}
	}
	WebhookURL = ""
	if Mode == ModeWebhook && AppURL != "" {
		WebhookURL = AppURL + "/webhook"
	}

	JWTIssuer = defaultJWTIssuer
	CORSAllowOrigins = parseOrigins(os.Getenv("CORS_ALLOW_ORIGINS"), AppURL)
	TrustedProxies = parseTrustedProxies(os.Getenv("TRUSTED_PROXIES"))

	DBMaxOpenConns = parsePositiveIntEnv("DB_MAX_OPEN_CONNS", defaultDBMaxOpen)
	DBMaxIdleConns = parsePositiveIntEnv("DB_MAX_IDLE_CONNS", defaultDBMaxIdle)
	if DBMaxIdleConns > DBMaxOpenConns {
		// database/sql limitaria o idle ao open de qualquer forma;
		// normaliza aqui para o log do pool refletir o valor real.
		DBMaxIdleConns = DBMaxOpenConns
	}

	MetricsScrapeToken = strings.TrimSpace(os.Getenv("METRICS_SCRAPE_TOKEN"))

	DatabaseURL = os.Getenv("DATABASE_URL")
	if DatabaseURL == "" {
		DatabaseURL = DatabaseFile // alias legado (DSN em DATABASE_FILE)
	}
	R2AccountID = os.Getenv("R2_ACCOUNT_ID")
	R2AccessKeyID = os.Getenv("R2_ACCESS_KEY_ID")
	R2SecretAccessKey = os.Getenv("R2_SECRET_ACCESS_KEY")
	R2BackupBucket = os.Getenv("R2_BACKUP_BUCKET")
	R2BackupPrefix = getEnvDefault("R2_BACKUP_PREFIX", "postgres/backups")
	BackupURLExpiration = getEnvDefault("BACKUP_URL_EXPIRATION", "15m")
	BackupTimeout = getEnvDefault("BACKUP_TIMEOUT", "5m")
	TemplateEncryptionKey = strings.TrimSpace(os.Getenv("TEMPLATE_ENCRYPTION_KEY"))
	BackupDailyTime = getEnvDefault("BACKUP_DAILY_TIME", "03:00")
	BackupDailyKind = strings.ToLower(strings.TrimSpace(getEnvDefault("BACKUP_DAILY_KIND", "both")))
	backupDailySet = false
	BackupDailyEnabled = true
	if raw := strings.TrimSpace(os.Getenv("BACKUP_DAILY_ENABLED")); raw != "" {
		backupDailySet = true
		BackupDailyEnabled = raw == "true" || raw == "1" || strings.EqualFold(raw, "yes")
	}
	AuditRetentionDays = parsePositiveIntEnv("AUDIT_RETENTION_DAYS", 365)
}

// parsePositiveIntEnv lê um inteiro positivo da env; vazio, inválido ou
// não-positivo cai no default (com aviso) em vez de quebrar o boot.
func parsePositiveIntEnv(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		logger.Warn("CONFIG", "⚠️ %s=%q inválido (esperado inteiro positivo) — usando default %d", key, raw, fallback)
		return fallback
	}
	return n
}

// defaultTrustedProxies: só loopback (proxy na mesma máquina/rede
// do host). Proxy em container/rede separada exige TRUSTED_PROXIES
// explícito com o CIDR dele — nunca a rede privada inteira.
var defaultTrustedProxies = []string{
	"127.0.0.0/8",
	"::1/128",
}

func parseTrustedProxies(raw string) []string {
	var proxies []string
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry != "" {
			proxies = append(proxies, entry)
		}
	}
	if len(proxies) == 0 {
		return append([]string(nil), defaultTrustedProxies...)
	}
	return proxies
}

func getEnvDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseOrigins(raw string, fallback string) []string {
	var origins []string
	for _, origin := range strings.Split(raw, ",") {
		origin = strings.TrimSpace(origin)
		if origin != "" {
			origins = append(origins, origin)
		}
	}
	if len(origins) == 0 && fallback != "" {
		origins = append(origins, fallback)
	}
	return origins
}

func isValidWebhookSecret(secret string) bool {
	if len(secret) < 1 || len(secret) > 256 {
		return false
	}
	for _, r := range secret {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func isLocalHost(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// Validate verifica se todas as configurações obrigatórias foram carregadas corretamente.
func Validate() error {
	var missing []string

	if TelegramBotToken == "" {
		missing = append(missing, "TELEGRAM_BOT_TOKEN")
	}
	if RedisAddr == "" {
		missing = append(missing, "REDIS_HOST")
	}
	if OwnerID <= 0 {
		missing = append(missing, "OWNER_ID (deve ser um inteiro positivo > 0)")
	}
	if SecretKey == "" {
		missing = append(missing, "SECRET_KEY")
	} else if len(SecretKey) < 32 {
		missing = append(missing, "SECRET_KEY (deve ter pelo menos 32 caracteres/bytes)")
	}
	if SecretKey == placeholderSecret {
		missing = append(missing, "SECRET_KEY (o valor de exemplo do .env-example nao pode ser usado — gere uma chave propria)")
	}

	if AppEnv != "dev" && AppEnv != "prod" {
		missing = append(missing, "APP_ENV (deve ser 'dev' ou 'prod')")
	}

	if Mode != ModePolling && Mode != ModeWebhook {
		missing = append(missing, fmt.Sprintf("MODE (deve ser %q ou %q, recebido %q)", ModePolling, ModeWebhook, Mode))
	}

	if AppEnv == "prod" && DatabaseURL == "" {
		missing = append(missing, "DATABASE_URL (DSN de conexão com PostgreSQL é obrigatória em produção)")
	}
	if AppEnv == "prod" && AppURL == "" {
		missing = append(missing, "APP_URL (obrigatória em produção: links/botões do dashboard)")
	}

	if Mode == ModeWebhook {
		if AppURL == "" {
			missing = append(missing, "APP_URL (obrigatória no modo webhook: a URL do webhook é derivada dela)")
		} else if parsed, err := url.Parse(AppURL); err != nil || parsed.Host == "" {
			missing = append(missing, "APP_URL (URL inválida para derivar o webhook)")
		} else if parsed.Scheme != "https" && !isLocalHost(parsed.Hostname()) {
			missing = append(missing, "APP_URL (modo webhook exige https:// — o Telegram só chama endpoints HTTPS públicos)")
		}
		if TelegramWebhookSecret == "" {
			missing = append(missing, "TELEGRAM_WEBHOOK_SECRET (vazio: a geração automática falhou ou o override foi esvaziado)")
		} else if AppEnv == "prod" && !webhookSecretFromEnv {
			missing = append(missing, "TELEGRAM_WEBHOOK_SECRET (obrigatória em produção no modo webhook: o segredo auto-gerado muda a cada boot e diverge entre instancias)")
		}
	}
	if TelegramWebhookSecret != "" {
		if len(TelegramWebhookSecret) < 32 || len(TelegramWebhookSecret) > 256 {
			missing = append(missing, "TELEGRAM_WEBHOOK_SECRET (deve ter entre 32 e 256 caracteres)")
		} else if !isValidWebhookSecret(TelegramWebhookSecret) {
			missing = append(missing, "TELEGRAM_WEBHOOK_SECRET (deve conter apenas caracteres permitidos A-Z, a-z, 0-9, _ ou -)")
		}
	}

	for _, proxy := range TrustedProxies {
		if net.ParseIP(proxy) == nil {
			if _, _, err := net.ParseCIDR(proxy); err != nil {
				missing = append(missing, fmt.Sprintf("TRUSTED_PROXIES (entrada inválida %q: esperado IP ou CIDR)", proxy))
			}
		}
	}
	// CORS com credenciais nunca pode ser curinga: cookie de sessão
	// vazaria para qualquer origem.
	for _, origin := range CORSAllowOrigins {
		if origin == "*" {
			missing = append(missing, "CORS_ALLOW_ORIGINS (não pode conter '*' com credenciais; liste as origens)")
		}
	}
	if TemplateEncryptionKey != "" && len(TemplateEncryptionKey) < 32 {
		missing = append(missing, "TEMPLATE_ENCRYPTION_KEY (deve ter pelo menos 32 caracteres — gere com: openssl rand -hex 32)")
	}
	if TemplateEncryptionKey == placeholderSecret {
		missing = append(missing, "TEMPLATE_ENCRYPTION_KEY (o valor de exemplo nao pode ser usado)")
	}
	if !validDailyTime(BackupDailyTime) {
		missing = append(missing, "BACKUP_DAILY_TIME (esperado HH:MM, ex.: 03:00)")
	}
	switch BackupDailyKind {
	case "essencial", "full", "both":
	default:
		missing = append(missing, "BACKUP_DAILY_KIND (use essencial, full ou both)")
	}
	if exp, err := parseBackupExpiration(BackupURLExpiration); err != nil {
		missing = append(missing, "BACKUP_URL_EXPIRATION (duração inválida, ex.: 15m)")
	} else if exp > maxBackupURLExpiration {
		missing = append(missing, "BACKUP_URL_EXPIRATION (máximo de 1h: URL assinada de backup não pode viver mais que isso)")
	}
	if MetricsScrapeToken != "" && len(MetricsScrapeToken) < 16 {
		missing = append(missing, "METRICS_SCRAPE_TOKEN (deve ter pelo menos 16 caracteres — gere com: openssl rand -hex 32)")
	}

	if len(missing) > 0 {
		return fmt.Errorf("configuração de ambiente inválida: %s", strings.Join(missing, "; "))
	}
	return nil
}

// maxBackupURLExpiration é o teto da URL assinada de download do
// backup (auditoria: sem teto, um BACKUP_URL_EXPIRATION=720h deixava
// o link do dump válido por um mês).
const maxBackupURLExpiration = time.Hour

func parseBackupExpiration(raw string) (time.Duration, error) {
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("duração inválida: %q", raw)
	}
	return d, nil
}

// BackupURLExpirationDuration devolve a expiração já com teto de 1h
// aplicado (defesa mesmo se Validate não rodou).
func BackupURLExpirationDuration() time.Duration {
	d, err := parseBackupExpiration(BackupURLExpiration)
	if err != nil {
		return 15 * time.Minute
	}
	if d > maxBackupURLExpiration {
		return maxBackupURLExpiration
	}
	return d
}

func validDailyTime(raw string) bool {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return false
	}
	h, errH := strconv.Atoi(parts[0])
	m, errM := strconv.Atoi(parts[1])
	return errH == nil && errM == nil && h >= 0 && h <= 23 && m >= 0 && m <= 59
}

// DailyBackupEnabled resolve o liga/desliga do backup agendado:
// env explícita manda; sem env, liga só com R2 configurado (sem
// destino, o agendamento não teria para onde subir).
func DailyBackupEnabled() bool {
	if backupDailySet {
		return BackupDailyEnabled
	}
	return R2AccountID != "" && R2AccessKeyID != "" && R2SecretAccessKey != "" && R2BackupBucket != ""
}
