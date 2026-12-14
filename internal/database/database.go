package database

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/database/migrations"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	customLogger "github.com/leirbagxis/FreddyBot/pkg/logger"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const defaultGlobalDefaultCaption = "🐈‍⠀៹ [t.me/legendasbot](https://t.me/{usernameBot})  ‹"

const defaultGlobalNewPackCaption = " `୨ৎ`  pack ˚₊· [click here to add]($link) ·₊˚\n\n `✧˖°`  $count stickers ˖°✧\n\n🐈⠀៹ [t.me/legendasbot](https://t.me/{usernameBot})  ‹"

const defaultFixedPostBuilderPayload = `{"media_type":"photo","media_file_id":"AgACAgEAAxkBAAIN1GoO7mINPlBGs_ydPnmkDPdxeQ8eAAKoC2sbf_d4RIZ9nu_0BSIiAQADAgADeAADOwQ","menu_message_id":0,"prompt_message_id":0,"title":"","body":"<tg-emoji emoji-id=\"5373026167722876724\">🤩</tg-emoji> Cansado de perder tempo editando postagens?\nO <a href=\"http://t.me/LegendasBrBot?start=start\">LegendasBOT</a> resolve isso pra você de forma simples e eficiente <tg-emoji emoji-id=\"5445284980978621387\">🚀</tg-emoji>","footer":"","reactions":"","buttons":[{"text":"🤖 Legendas BOT","url":"http://t.me/LegendasBrBot?start=start","custom_emoji_id":"5296447931627352804"},{"text":"📺 Central de Novidades","url":"https://t.me/LegendasBOTTopic","custom_emoji_id":"5373330964372004748"}],"step":""}`

func DefaultFixedPostBuilderPayload() string {
	return defaultFixedPostBuilderPayload
}

func validFixedPostBuilderPayload(payload string) bool {
	if strings.TrimSpace(payload) == "" {
		return false
	}
	var raw map[string]any
	return json.Unmarshal([]byte(payload), &raw) == nil
}

func InitDB() (*gorm.DB, error) {
	var dialector gorm.Dialector
	isSQLite := config.AppEnv == "dev"
	if isSQLite {
		customLogger.DB("📦 Usando banco de dados SQLite (modo dev)")
		dialector = sqlite.Open(config.DatabaseFile)
	} else {
		customLogger.DB("🐘 Usando banco de dados PostgreSQL (modo prod)")
		dialector = postgres.Open(config.DatabaseURL)
	}

	db, err := gorm.Open(dialector, &gorm.Config{})
	if err != nil {
		return nil, err
	}
	db.Config.Logger = logger.Default.LogMode(logger.Silent)
	if err := db.Use(metricsPlugin{}); err != nil {
		customLogger.Warn("DATABASE", "Plugin de metricas do banco nao registrado: %v", err)
	}

	// Habilitar Foreign Keys no SQLite
	if isSQLite {
		if err := db.Exec("PRAGMA foreign_keys = ON;").Error; err != nil {
			customLogger.Error("DATABASE", "Erro ao habilitar foreign keys no SQLite: %v", err)
			return nil, fmt.Errorf("enable foreign keys: %w", err)
		}
	}

	// Configurar Pool de Conexões (Crucial para produção)
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get underlying sql.DB: %w", err)
	}
	sqlDB.SetMaxIdleConns(config.DBMaxIdleConns)
	sqlDB.SetMaxOpenConns(config.DBMaxOpenConns)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	customLogger.DB("⚙️ Pool de conexões configurado (Idle: %d, Open: %d)", config.DBMaxIdleConns, config.DBMaxOpenConns)

	// Garante que a tabela schema_migrations exista para rastrear DDLs executadas
	if err := db.AutoMigrate(&models.SchemaMigration{}); err != nil {
		return nil, fmt.Errorf("auto-migrate schema_migrations: %w", err)
	}

	// Migrações manuais legadas (pré-versionamento), 1 vez na vida do
	// banco. Rodam antes da baseline, como sempre rodaram antes do
	// AutoMigrate (ex.: converter scheduled_posts.id de uuid p/ text).
	if err := runManualMigrations(db, isSQLite); err != nil {
		return nil, fmt.Errorf("executar migrações manuais: %w", err)
	}

	// Migrações versionadas: 0001_baseline (AutoMigrate congelado do
	// schema atual, só na primeira subida) + SQL numerado embutido.
	// Mudança de schema nova = arquivo NNNN_*.sql em
	// internal/database/migrations, nunca model novo esperando
	// AutoMigrate. Ver docs/CONVENCOES.md.
	applied, err := migrations.Run(db)
	if err != nil {
		return nil, fmt.Errorf("executar migrações versionadas: %w", err)
	}
	for _, id := range applied {
		customLogger.DB("✔️ Migração aplicada: %s", id)
	}

	if err := initServerConfig(db); err != nil {
		return nil, err
	}

	return db, nil
}

func initServerConfig(db *gorm.DB) error {
	config := models.ServerConfig{
		ID:                      1,
		Maintence:               false,
		ForceJoin:               false,
		GlobalDefaultCaption:    defaultGlobalDefaultCaption,
		FixedPostBuilderEnabled: true,
		FixedPostBuilderKey:     "legendasbot",
		FixedPostBuilderPayload: defaultFixedPostBuilderPayload,
		GlobalNewPackCaption:    defaultGlobalNewPackCaption,
		LogRetentionDays:        30,
		LogsEnabled:             true,
	}

	if err := db.WithContext(context.Background()).FirstOrCreate(&config, models.ServerConfig{ID: 1}).Error; err != nil {
		return err
	}

	changed := false
	if strings.TrimSpace(config.GlobalDefaultCaption) == "" {
		config.GlobalDefaultCaption = defaultGlobalDefaultCaption
		changed = true
	}
	if strings.TrimSpace(config.GlobalNewPackCaption) == "" {
		config.GlobalNewPackCaption = defaultGlobalNewPackCaption
		changed = true
	}
	if config.FixedPostBuilderKey == "" {
		config.FixedPostBuilderKey = "legendasbot"
		changed = true
	}
	if !validFixedPostBuilderPayload(config.FixedPostBuilderPayload) {
		config.FixedPostBuilderPayload = defaultFixedPostBuilderPayload
		config.FixedPostBuilderEnabled = true
		changed = true
	}
	if config.LogRetentionDays <= 0 {
		config.LogRetentionDays = 30
		changed = true
	}
	if changed {
		if err := db.WithContext(context.Background()).Save(&config).Error; err != nil {
			return err
		}
	}

	customLogger.DB("✔️ ServerConfig iniciado criadas com sucesso.")
	return nil
}

// runManualMigrations executa DDLs manuais de forma idempotente, gravando o histórico em schema_migrations.
func runManualMigrations(db *gorm.DB, isSQLite bool) error {
	type manualMigration struct {
		id              string
		forPostgresOnly bool
		run             func(db *gorm.DB) error
	}

	migrations := []manualMigration{
		{
			id:              "2026_01_01_drop_legacy_idx_vote_user",
			forPostgresOnly: true,
			run: func(db *gorm.DB) error {
				return db.Exec("DROP INDEX IF EXISTS idx_vote_user").Error
			},
		},
		{
			id:              "2026_01_01_scheduled_posts_uuid_to_text",
			forPostgresOnly: true,
			run: func(db *gorm.DB) error {
				return db.Exec(`DO $$ BEGIN
					IF EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name='scheduled_posts') THEN
						IF EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='scheduled_posts' AND column_name='id' AND data_type='uuid') THEN
							ALTER TABLE scheduled_posts ALTER COLUMN id TYPE text;
						END IF;

						IF NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='scheduled_posts' AND column_name='pin_message') THEN
							ALTER TABLE scheduled_posts ADD COLUMN pin_message boolean NOT NULL DEFAULT false;
						END IF;
					END IF;
				END $$;`).Error
			},
		},
	}

	for _, m := range migrations {
		if m.forPostgresOnly && isSQLite {
			continue
		}

		var count int64
		if err := db.Model(&models.SchemaMigration{}).Where("id = ?", m.id).Count(&count).Error; err != nil {
			return fmt.Errorf("verificar migração %s: %w", m.id, err)
		}

		if count > 0 {
			// Já executada anteriormente, ignora
			continue
		}

		customLogger.DB("⚙️ Aplicando migração DDL manual única: %s...", m.id)
		if err := m.run(db); err != nil {
			return fmt.Errorf("executar migração %s: %w", m.id, err)
		}

		record := models.SchemaMigration{
			ID:        m.id,
			AppliedAt: time.Now().UTC(),
		}
		if err := db.Create(&record).Error; err != nil {
			return fmt.Errorf("salvar registro da migração %s: %w", m.id, err)
		}
		customLogger.DB("✔️ Migração manual %s gravada em schema_migrations", m.id)
	}

	return nil
}
