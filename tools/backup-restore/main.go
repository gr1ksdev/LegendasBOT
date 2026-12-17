// backup-restore importa o pacote essencial (JSON do Painel Admin /
// backup diário) num banco NOVO e confere o checksum antes de tocar
// em qualquer tabela. É o ensaio de restore do A13: rode contra um
// SQLite/Postgres descartável, nunca direto em produção sem ler
// docs/BACKUP-RESTORE.md.
//
// Uso:
//
//	go run ./tools/backup-restore -in legendasbot-essencial-....json \
//	    -dsn "file:ensaio.db" -confirm
//	go run ./tools/backup-restore -in pacote.json \
//	    -dsn "postgres://user:pass@host:5432/db_ensaio?sslmode=require" -confirm
//
// Sem -confirm, só verifica checksum e resume o pacote (dry-run).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/database/migrations"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// essentialPackage espelha o JSON do pacote (v1/v2). Campos de v2
// ausentes num pacote v1 importam como vazio.
type essentialPackage struct {
	Kind                   string                             `json:"kind"`
	Version                int                                `json:"version"`
	Users                  []models.User                      `json:"users"`
	Channels               []models.Channel                   `json:"channels"`
	Buttons                []models.Button                    `json:"buttons"`
	DefaultCaptions        []models.DefaultCaption            `json:"defaultCaptions"`
	Separators             []models.Separator                 `json:"separators"`
	CustomCaptions         []models.CustomCaption             `json:"customCaptions"`
	CustomCaptionButtons   []models.CustomCaptionButton       `json:"customCaptionButtons"`
	MessagePermissions     []models.MessagePermission         `json:"messagePermissions"`
	ButtonsPermissions     []models.ButtonsPermission         `json:"buttonsPermissions"`
	PostTemplates          []models.UserPostTemplate          `json:"postTemplates"`
	CaptionTemplates       []models.UserCaptionTemplate       `json:"captionTemplates"`
	CaptionTemplateButtons []models.UserCaptionTemplateButton `json:"captionTemplateButtons"`
	ScheduledPosts         []models.ScheduledPost             `json:"scheduledPosts"`
	AutoDeletePosts        []models.AutoDeletePost            `json:"autoDeletePosts"`
	Votes                  []models.Vote                      `json:"votes"`
	BroadcastBatches       []models.BroadcastBatch            `json:"broadcastBatches"`
	UserEmojiAccess        []models.UserEmojiAccess           `json:"userEmojiAccess"`
	ServerConfig           []models.ServerConfig              `json:"serverConfig"`
	AlertConfig            []models.AdminAlertConfig          `json:"alertConfig"`
	AuditEvents            []models.ChannelEvent              `json:"auditEvents"`
	DailySummary           []dailySummaryEntry                `json:"dailySummary"`
}

// dailySummaryEntry espelha o resumo diário do pacote; no restore
// ele volta para channel_event_daily_summaries (agregado
// persistido), para os 90 dias sobreviverem à troca de banco.
type dailySummaryEntry struct {
	Day            string `json:"day"`
	Posts          int64  `json:"posts"`
	Errors         int64  `json:"errors"`
	ActiveChannels int64  `json:"activeChannels"`
}

func (p *essentialPackage) summary() string {
	return fmt.Sprintf("versão %d: %d usuários, %d canais, %d botões, %d agendamentos, "+
		"%d auto-deletes, %d votos, %d templates, %d eventos de auditoria",
		p.Version, len(p.Users), len(p.Channels), len(p.Buttons),
		len(p.ScheduledPosts), len(p.AutoDeletePosts), len(p.Votes),
		len(p.PostTemplates)+len(p.CaptionTemplates), len(p.AuditEvents))
}

func openDB(dsn string) (*gorm.DB, error) {
	cfg := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") ||
		strings.Contains(dsn, "host=") {
		return gorm.Open(postgres.Open(dsn), cfg)
	}
	return gorm.Open(sqlite.Open(dsn), cfg)
}

// importPackage grava o pacote em ordem de FK, numa transação.
// Banco precisa estar vazio de usuários/canais (ensaio em banco
// novo); -force no chamador limpa antes, nunca aqui dentro.
func importPackage(db *gorm.DB, pkg *essentialPackage) error {
	if _, err := migrations.Run(db); err != nil {
		return fmt.Errorf("migrations no banco de destino: %w", err)
	}
	var existing int64
	if err := db.Model(&models.User{}).Count(&existing).Error; err != nil {
		return err
	}
	if existing > 0 {
		return fmt.Errorf("banco de destino já tem %d usuários: restore é em banco novo/vazio", existing)
	}

	// Claim morto não volta como processing: agendamento/auto-delete
	// em processamento no momento do backup volta para pending.
	for i := range pkg.ScheduledPosts {
		if pkg.ScheduledPosts[i].Status == "processing" {
			pkg.ScheduledPosts[i].Status = "pending"
			pkg.ScheduledPosts[i].ProcessingAt = nil
		}
	}
	for i := range pkg.AutoDeletePosts {
		if pkg.AutoDeletePosts[i].Status == "processing" {
			pkg.AutoDeletePosts[i].Status = "pending"
		}
	}
	// Acessos de emoji apontam para custom_emojis (bytes fora do
	// pacote): placeholder vazio satisfaz a FK e o download sob
	// demanda sobrescreve.
	emojiPlaceholders := map[string]bool{}
	for _, access := range pkg.UserEmojiAccess {
		emojiPlaceholders[access.EmojiID] = true
	}

	return db.Transaction(func(tx *gorm.DB) error {
		steps := []struct {
			name string
			rows any
			n    int
		}{
			{"users", pkg.Users, len(pkg.Users)},
			{"server_config", pkg.ServerConfig, len(pkg.ServerConfig)},
			{"channels", pkg.Channels, len(pkg.Channels)},
			{"default_captions", pkg.DefaultCaptions, len(pkg.DefaultCaptions)},
			{"message_permissions", pkg.MessagePermissions, len(pkg.MessagePermissions)},
			{"buttons_permissions", pkg.ButtonsPermissions, len(pkg.ButtonsPermissions)},
			{"buttons", pkg.Buttons, len(pkg.Buttons)},
			{"separators", pkg.Separators, len(pkg.Separators)},
			{"custom_captions", pkg.CustomCaptions, len(pkg.CustomCaptions)},
			{"custom_caption_buttons", pkg.CustomCaptionButtons, len(pkg.CustomCaptionButtons)},
			{"post_templates", pkg.PostTemplates, len(pkg.PostTemplates)},
			{"caption_templates", pkg.CaptionTemplates, len(pkg.CaptionTemplates)},
			{"caption_template_buttons", pkg.CaptionTemplateButtons, len(pkg.CaptionTemplateButtons)},
			{"scheduled_posts", pkg.ScheduledPosts, len(pkg.ScheduledPosts)},
			{"auto_delete_posts", pkg.AutoDeletePosts, len(pkg.AutoDeletePosts)},
			{"votes", pkg.Votes, len(pkg.Votes)},
			{"broadcast_batches", pkg.BroadcastBatches, len(pkg.BroadcastBatches)},
			{"alert_config", pkg.AlertConfig, len(pkg.AlertConfig)},
			{"audit_events", pkg.AuditEvents, len(pkg.AuditEvents)},
			{"user_emoji_access", pkg.UserEmojiAccess, len(pkg.UserEmojiAccess)},
		}
		for id := range emojiPlaceholders {
			if err := tx.Create(&models.CustomEmoji{EmojiID: id}).Error; err != nil {
				return fmt.Errorf("placeholder de emoji %s: %w", id, err)
			}
		}
		for _, step := range steps {
			if step.n == 0 {
				continue
			}
			if err := tx.Omit(clause.Associations).CreateInBatches(step.rows, 500).Error; err != nil {
				return fmt.Errorf("importar %s: %w", step.name, err)
			}
		}
		for _, day := range pkg.DailySummary {
			if len(day.Day) != 10 {
				continue
			}
			row := models.ChannelEventDailySummary{
				Day: day.Day, Posts: day.Posts, Errors: day.Errors,
				ActiveChannels: day.ActiveChannels,
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
				return fmt.Errorf("importar daily_summary %s: %w", day.Day, err)
			}
		}
		return nil
	})
}

func run() error {
	in := flag.String("in", "", "arquivo do pacote essencial (.json)")
	dsn := flag.String("dsn", "", "DSN do banco de destino (sqlite file:... ou postgres://...)")
	confirm := flag.Bool("confirm", false, "sem isto é dry-run (só verifica e resume)")
	flag.Parse()
	if *in == "" {
		return fmt.Errorf("uso: -in pacote.json [-dsn destino -confirm]")
	}
	content, err := os.ReadFile(*in)
	if err != nil {
		return err
	}
	version, err := services.VerifyEssentialBackup(content)
	if err != nil {
		return fmt.Errorf("verificação do pacote: %w", err)
	}
	var pkg essentialPackage
	if err := json.Unmarshal(content, &pkg); err != nil {
		return fmt.Errorf("pacote ilegível: %w", err)
	}
	fmt.Printf("Pacote OK (checksum confere, v%d): %s\n", version, pkg.summary())
	if !*confirm {
		fmt.Println("Dry-run: nada importado. Repita com -dsn <banco novo> -confirm para importar.")
		return nil
	}
	if *dsn == "" {
		return fmt.Errorf("-confirm exige -dsn do banco de destino")
	}
	db, err := openDB(*dsn)
	if err != nil {
		return fmt.Errorf("abrir destino: %w", err)
	}
	if err := importPackage(db, &pkg); err != nil {
		return err
	}
	fmt.Println("Restore concluído. Confira contagens e suba o bot apontando para este banco (ensaio) antes de qualquer troca em produção.")
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}
