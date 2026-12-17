package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

var (
	ErrBackupInProgress     = errors.New("já existe um backup em andamento")
	ErrInvalidConfiguration = errors.New("configuração de backup inválida ou incompleta")
	ErrPgDumpFailed         = errors.New("falha na execução do pg_dump")
	ErrValidationFailed     = errors.New("falha na validação do arquivo de backup")
	ErrUploadFailed         = errors.New("falha no envio para o Cloudflare R2")
	ErrPresignFailed        = errors.New("falha na geração da URL assinada")
)

type BackupConfig struct {
	DatabaseURL         string
	R2AccountID         string
	R2AccessKeyID       string
	R2SecretAccessKey   string
	R2BackupBucket      string
	R2BackupPrefix      string
	BackupURLExpiration time.Duration
	BackupTimeout       time.Duration
}

type BackupResult struct {
	Filename    string
	ObjectKey   string
	Size        int64
	SHA256      string
	DownloadURL string
	ExpiresAt   time.Time
	Duration    time.Duration
}

// DBDumper define a interface de geração e validação de dump para PostgreSQL.
type DBDumper interface {
	Dump(ctx context.Context, destFile string) error
	Validate(ctx context.Context, dumpFile string) error
}

// ObjectStorage define a interface de envio e assinatura de URLs no Cloudflare R2 / S3.
type ObjectStorage interface {
	Upload(ctx context.Context, key string, body io.Reader, size int64) error
	PresignGet(ctx context.Context, key string, expiration time.Duration) (string, error)
}

type PostgresDumper struct {
	databaseURL string
}

func NewPostgresDumper(databaseURL string) *PostgresDumper {
	return &PostgresDumper{databaseURL: databaseURL}
}

// pgDumpConn quebra a DSN em args + env do pg_dump SEM senha em
// argv (argv é visível em /proc para qualquer usuário da máquina):
// a senha vai em PGPASSWORD e o resto vira uma conninfo libpq em
// --dbname, preservando TODOS os parâmetros (sslmode, sslrootcert,
// connect_timeout, options, hostaddr, target_session_attrs...) —
// a versão anterior só repassava host/porta/user/db/sslmode e um
// Aiven com sslrootcert/connect_timeout quebrava ou conectava sem
// o parâmetro. Valores são citados no formato libpq ('...' com
// \' e \\ escapados), então senha/host com espaço não quebra o parse.
func pgDumpConn(databaseURL string) (args []string, env []string, err error) {
	dsn := strings.TrimSpace(databaseURL)
	var pairs [][2]string
	var password string
	if strings.Contains(dsn, "://") {
		u, perr := url.Parse(dsn)
		if perr != nil || (u.Host == "" && u.Query().Get("host") == "") {
			return nil, nil, fmt.Errorf("%w: DATABASE_URL inválida", ErrInvalidConfiguration)
		}
		if host := u.Hostname(); host != "" {
			pairs = append(pairs, [2]string{"host", host})
		}
		if port := u.Port(); port != "" {
			pairs = append(pairs, [2]string{"port", port})
		}
		if u.User != nil {
			if user := u.User.Username(); user != "" {
				pairs = append(pairs, [2]string{"user", user})
			}
			if pass, ok := u.User.Password(); ok {
				password = pass
			}
		}
		if db := strings.TrimPrefix(u.Path, "/"); db != "" {
			pairs = append(pairs, [2]string{"dbname", db})
		}
		// Query params viram pares da conninfo (ordenados para
		// determinismo); password na query também sai do argv.
		query := u.Query()
		keys := make([]string, 0, len(query))
		for k := range query {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			for _, v := range query[k] {
				if strings.EqualFold(k, "password") {
					password = v
					continue
				}
				pairs = append(pairs, [2]string{strings.ToLower(k), v})
			}
		}
	} else {
		// DSN chave=valor (libpq), com valores entre aspas simples
		// podendo conter espaços/escapes.
		parsed, perr := parseLibpqConninfo(dsn)
		if perr != nil || len(parsed) == 0 {
			return nil, nil, fmt.Errorf("%w: DATABASE_URL inválida", ErrInvalidConfiguration)
		}
		for _, kv := range parsed {
			if kv[0] == "password" {
				password = kv[1]
				continue
			}
			pairs = append(pairs, kv)
		}
	}
	if len(pairs) == 0 {
		return nil, nil, fmt.Errorf("%w: DATABASE_URL inválida", ErrInvalidConfiguration)
	}
	var conninfo strings.Builder
	for i, kv := range pairs {
		if i > 0 {
			conninfo.WriteByte(' ')
		}
		conninfo.WriteString(kv[0])
		conninfo.WriteByte('=')
		conninfo.WriteString(quoteLibpqValue(kv[1]))
	}
	args = append(args, "--dbname="+conninfo.String())
	if password != "" {
		env = append(env, "PGPASSWORD="+password)
	}
	return args, env, nil
}

// quoteLibpqValue cita um valor de conninfo libpq.
func quoteLibpqValue(v string) string {
	if v != "" && !strings.ContainsAny(v, " '\\") {
		return v
	}
	r := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	return "'" + r.Replace(v) + "'"
}

// parseLibpqConninfo faz o parse de "host=h user='u s' password='a\'b'"
// no formato libpq: chave=valor, valor entre aspas simples com
// escapes \\ e \', ou sem aspas até o próximo espaço (backslash
// escapa o caractere seguinte nos dois casos).
func parseLibpqConninfo(dsn string) ([][2]string, error) {
	var pairs [][2]string
	i := 0
	for i < len(dsn) {
		for i < len(dsn) && (dsn[i] == ' ' || dsn[i] == '\t') {
			i++
		}
		if i >= len(dsn) {
			break
		}
		start := i
		for i < len(dsn) && dsn[i] != '=' && dsn[i] != ' ' && dsn[i] != '\t' {
			i++
		}
		key := strings.ToLower(dsn[start:i])
		for i < len(dsn) && (dsn[i] == ' ' || dsn[i] == '\t') {
			i++
		}
		if key == "" || i >= len(dsn) || dsn[i] != '=' {
			return nil, fmt.Errorf("conninfo sem '=' após %q", key)
		}
		i++ // '='
		for i < len(dsn) && (dsn[i] == ' ' || dsn[i] == '\t') {
			i++
		}
		var value strings.Builder
		if i < len(dsn) && dsn[i] == '\'' {
			i++
			closed := false
			for i < len(dsn) {
				if dsn[i] == '\\' && i+1 < len(dsn) {
					value.WriteByte(dsn[i+1])
					i += 2
					continue
				}
				if dsn[i] == '\'' {
					closed = true
					i++
					break
				}
				value.WriteByte(dsn[i])
				i++
			}
			if !closed {
				return nil, fmt.Errorf("conninfo com aspas não fechadas em %q", key)
			}
		} else {
			for i < len(dsn) && dsn[i] != ' ' && dsn[i] != '\t' {
				if dsn[i] == '\\' && i+1 < len(dsn) {
					value.WriteByte(dsn[i+1])
					i += 2
					continue
				}
				value.WriteByte(dsn[i])
				i++
			}
		}
		pairs = append(pairs, [2]string{key, value.String()})
	}
	return pairs, nil
}

func (d *PostgresDumper) Dump(ctx context.Context, destFile string) error {
	if d.databaseURL == "" {
		return fmt.Errorf("%w: DATABASE_URL não configurada", ErrInvalidConfiguration)
	}
	connArgs, connEnv, err := pgDumpConn(d.databaseURL)
	if err != nil {
		return err
	}

	args := []string{
		"--format=custom",
		"--compress=6",
		"--no-owner",
		"--no-privileges",
		"--exclude-table-data=public.channel_events",
		fmt.Sprintf("--file=%s", destFile),
	}
	args = append(args, connArgs...)

	cmd := exec.CommandContext(ctx, "pg_dump", args...)
	cmd.Env = append(os.Environ(), connEnv...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		// stderr ajuda a diagnosticar (versão do cliente x servidor,
		// auth) sem vazar credencial: passa pela redação.
		logger.ErrorCtx(ctx, "BACKUP", "Falha na execução do pg_dump: %v: %s",
			err, logger.Redact(strings.TrimSpace(stderr.String())))
		return fmt.Errorf("%w: %v", ErrPgDumpFailed, err)
	}

	return nil
}

func (d *PostgresDumper) Validate(ctx context.Context, dumpFile string) error {
	stat, err := os.Stat(dumpFile)
	if err != nil {
		return fmt.Errorf("%w: arquivo de dump não encontrado: %v", ErrValidationFailed, err)
	}
	if stat.Size() == 0 {
		return fmt.Errorf("%w: arquivo de dump está vazio", ErrValidationFailed)
	}

	cmd := exec.CommandContext(ctx, "pg_restore", "--list", dumpFile)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		logger.ErrorCtx(ctx, "BACKUP", "Falha na validação do pg_restore: %v: %s",
			err, logger.Redact(strings.TrimSpace(stderr.String())))
		return fmt.Errorf("%w: pg_restore --list falhou: %v", ErrValidationFailed, err)
	}

	toc := stdout.String()
	for _, line := range strings.Split(toc, "\n") {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "table data") && strings.Contains(lower, "channel_events") {
			logger.ErrorCtx(ctx, "BACKUP", "Validação falhou: dump contém dados proibidos de channel_events: %s", line)
			return fmt.Errorf("%w: dump contém dados da tabela channel_events", ErrValidationFailed)
		}
	}

	return nil
}

type R2Storage struct {
	client        *s3.Client
	presignClient *s3.PresignClient
	bucket        string
}

func NewR2Storage(ctx context.Context, accountID, accessKeyID, secretAccessKey, bucket string) (*R2Storage, error) {
	if accountID == "" || accessKeyID == "" || secretAccessKey == "" || bucket == "" {
		return nil, ErrInvalidConfiguration
	}

	r2Endpoint := fmt.Sprintf("https://%s.r2.cloudflarestorage.com", accountID)

	cfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(accessKeyID, secretAccessKey, "")),
		awsconfig.WithRegion("auto"),
	)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar configuração AWS/R2: %w", err)
	}

	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(r2Endpoint)
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
		o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
	})

	presignClient := s3.NewPresignClient(client, func(o *s3.PresignOptions) {
		o.ClientOptions = append(o.ClientOptions, func(so *s3.Options) {
			so.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
			so.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
		})
	})

	return &R2Storage{
		client:        client,
		presignClient: presignClient,
		bucket:        bucket,
	}, nil
}

func (r *R2Storage) Upload(ctx context.Context, key string, body io.Reader, size int64) error {
	_, err := r.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(r.bucket),
		Key:           aws.String(key),
		Body:          body,
		ContentLength: aws.Int64(size),
		ContentType:   aws.String("application/octet-stream"),
	})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUploadFailed, err)
	}
	return nil
}

func (r *R2Storage) PresignGet(ctx context.Context, key string, expiration time.Duration) (string, error) {
	req, err := r.presignClient.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(r.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(expiration))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrPresignFailed, err)
	}
	return req.URL, nil
}

type BackupService struct {
	cfg       BackupConfig
	dumper    DBDumper
	storage   ObjectStorage
	isRunning atomic.Bool
	// lockFn adquire o lock distribuído do backup (Frente D3). nil =
	// sem lock distribuído (construtor de teste); em produção,
	// acquireBackupLock. Erro do Redis = fail-open com o guard local.
	lockFn func(ctx context.Context) (release func(), acquired bool, err error)
}

func NewBackupService(cfg BackupConfig) (*BackupService, error) {
	dumper := NewPostgresDumper(cfg.DatabaseURL)
	initCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second) // init no startup, sem ctx de request
	defer cancel()
	storage, err := NewR2Storage(initCtx, cfg.R2AccountID, cfg.R2AccessKeyID, cfg.R2SecretAccessKey, cfg.R2BackupBucket)
	if err != nil {
		logger.Warn("BACKUP", "Aviso: Cloudflare R2 não inicializado (%v). O serviço estará indisponível até configuração completa.", err)
		return &BackupService{
			cfg:    cfg,
			dumper: dumper,
			lockFn: acquireBackupLock,
		}, nil
	}

	return &BackupService{
		cfg:     cfg,
		dumper:  dumper,
		storage: storage,
		lockFn:  acquireBackupLock,
	}, nil
}

func NewBackupServiceWithCustom(cfg BackupConfig, dumper DBDumper, storage ObjectStorage) *BackupService {
	return &BackupService{
		cfg:     cfg,
		dumper:  dumper,
		storage: storage,
	}
}

func (s *BackupService) IsConfigured() bool {
	return s.storage != nil && s.cfg.DatabaseURL != ""
}

func (s *BackupService) GetURLExpirationString() string {
	return cappedBackupExpiration(s.cfg.BackupURLExpiration).String()
}

// PerformBackup executa o backup e registra métricas (resultado,
// duração, tamanho, idade do último sucesso persistida no Redis
// para sobreviver a restart e valer entre instâncias).
func (s *BackupService) PerformBackup(ctx context.Context) (result *BackupResult, err error) {
	start := time.Now()
	defer func() {
		outcome := "success"
		if err != nil {
			outcome = "failed"
			if errors.Is(err, ErrBackupInProgress) {
				outcome = "in_progress"
			}
		}
		metrics.Inc("backup_runs_total", "Execucoes de backup por resultado.", metrics.Labels{"result": outcome})
		metrics.ObserveJob("backup_duration_seconds", "Duracao do backup.", time.Since(start).Seconds(), metrics.Labels{"result": outcome})
		if err == nil && result != nil {
			metrics.SetGauge("backup_last_size_bytes", "Tamanho do ultimo backup com sucesso.", float64(result.Size), nil)
			now := time.Now().UTC()
			metrics.SetGauge("backup_last_success_timestamp_seconds", "Timestamp Unix do ultimo backup com sucesso.", float64(now.Unix()), nil)
			metrics.SetGauge("backup_last_success_age_seconds", "Idade em segundos do ultimo backup com sucesso.", 0, nil)
			if client := cache.PeekRedisClient(); client != nil {
				setCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
				_ = client.Set(setCtx, "backup:last_success:v1", now.Format(time.RFC3339), 0).Err()
				cancel()
			}
		}
	}()
	return s.performBackup(ctx)
}

func (s *BackupService) performBackup(ctx context.Context) (*BackupResult, error) {
	if !s.isRunning.CompareAndSwap(false, true) {
		return nil, ErrBackupInProgress
	}
	defer s.isRunning.Store(false)

	// Lock distribuído (Frente D3): outra instância fazendo backup ao
	// mesmo tempo recebe ErrBackupInProgress. Redis fora = fail-open:
	// o guard local continua valendo e backup não fica refém do Redis
	// (dois backups simultâneos desperdiçam recurso, não corrompem).
	if s.lockFn != nil {
		release, acquired, err := s.lockFn(ctx)
		switch {
		case err != nil:
			logger.WarnCtx(ctx, "BACKUP", "Lock distribuído indisponível (%v), seguindo com guard local (fail-open)", err)
		case !acquired:
			return nil, ErrBackupInProgress
		default:
			defer release()
		}
	}

	startTime := time.Now()

	if s.dumper == nil || s.storage == nil {
		return nil, ErrInvalidConfiguration
	}

	tempDir, err := os.MkdirTemp("", "freddybot-backup-*")
	if err != nil {
		logger.ErrorCtx(ctx, "BACKUP", "Erro ao criar diretório temporário: %v", err)
		return nil, fmt.Errorf("criar diretório temporário: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(tempDir)
	}()

	now := time.Now().UTC()
	filename := fmt.Sprintf("legendasbot-%s.dmp", now.Format("2006-01-02_15-04-05"))
	filePath := filepath.Join(tempDir, filename)

	timeout := s.cfg.BackupTimeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	backupCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	logger.InfoCtx(ctx, "BACKUP", "Iniciando geração de backup: %s", filename)

	// 1. Executar pg_dump
	if err := s.dumper.Dump(backupCtx, filePath); err != nil {
		logger.ErrorCtx(ctx, "BACKUP", "Falha na etapa pg_dump: %v", err)
		return nil, err
	}

	// 2. Validar dump
	if err := s.dumper.Validate(backupCtx, filePath); err != nil {
		logger.ErrorCtx(ctx, "BACKUP", "Falha na validação do dump: %v", err)
		return nil, err
	}

	// 3. Obter tamanho e SHA-256
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("abrir dump para leitura: %w", err)
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("obter tamanho do dump: %w", err)
	}
	size := stat.Size()

	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return nil, fmt.Errorf("calcular sha256 do dump: %w", err)
	}
	sha256Hex := hex.EncodeToString(hasher.Sum(nil))

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek arquivo dump: %w", err)
	}

	// 4. Upload para o Cloudflare R2
	prefix := strings.Trim(s.cfg.R2BackupPrefix, "/")
	var objectKey string
	if prefix != "" {
		objectKey = fmt.Sprintf("%s/%s", prefix, filename)
	} else {
		objectKey = filename
	}

	logger.InfoCtx(ctx, "BACKUP", "Enviando backup para Cloudflare R2: %s (%d bytes)", objectKey, size)
	if err := s.storage.Upload(backupCtx, objectKey, file, size); err != nil {
		logger.ErrorCtx(ctx, "BACKUP", "Falha no upload para R2: %v", err)
		return nil, err
	}

	// 5. Gerar Presigned GET URL
	expiration := cappedBackupExpiration(s.cfg.BackupURLExpiration)
	presignedURL, err := s.storage.PresignGet(backupCtx, objectKey, expiration)
	if err != nil {
		logger.ErrorCtx(ctx, "BACKUP", "Falha ao gerar presigned URL: %v", err)
		return nil, err
	}

	duration := time.Since(startTime)
	logger.InfoCtx(ctx, "BACKUP", "Backup concluído com sucesso em %v. SHA256: %s", duration, sha256Hex)

	return &BackupResult{
		Filename:    filename,
		ObjectKey:   objectKey,
		Size:        size,
		SHA256:      sha256Hex,
		DownloadURL: presignedURL,
		ExpiresAt:   time.Now().Add(expiration),
		Duration:    duration,
	}, nil
}

// UploadEssential sobe o pacote essencial do Painel Admin para o
// mesmo R2 do /backup (prefixo "essencial/") e devolve a URL
// assinada. ErrInvalidConfiguration quando o R2 não está
// configurado — o chamador cai para download direto na resposta.
func (s *BackupService) UploadEssential(ctx context.Context, filename string, content []byte) (string, error) {
	if s == nil || s.storage == nil {
		return "", ErrInvalidConfiguration
	}
	prefix := strings.Trim(s.cfg.R2BackupPrefix, "/")
	key := "essencial/" + filename
	if prefix != "" {
		key = prefix + "/" + key
	}
	timeout := s.cfg.BackupTimeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	uploadCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := s.storage.Upload(uploadCtx, key, bytes.NewReader(content), int64(len(content))); err != nil {
		return "", err
	}
	expiration := cappedBackupExpiration(s.cfg.BackupURLExpiration)
	return s.storage.PresignGet(uploadCtx, key, expiration)
}

// EssentialConfigured diz se o upload do pacote essencial tem R2.
func (s *BackupService) EssentialConfigured() bool {
	return s != nil && s.storage != nil
}

// cappedBackupExpiration aplica o teto de 1h da URL assinada mesmo
// se a config veio maior (Validate também barra no boot).
func cappedBackupExpiration(d time.Duration) time.Duration {
	if d <= 0 {
		return 15 * time.Minute
	}
	if d > time.Hour {
		return time.Hour
	}
	return d
}
