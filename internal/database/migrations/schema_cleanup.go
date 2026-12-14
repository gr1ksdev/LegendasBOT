package migrations

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	customLogger "github.com/leirbagxis/FreddyBot/pkg/logger"
	"gorm.io/gorm"
)

// Migrações em Go da faxina de schema (plano-faxina-schema.md).
// 0005 arquiva e dropa users.features; 0006 saneia JSON inválido antes
// da conversão para jsonb/CHECK da 0007. Ambas precisam de lógica:
// condicional por schema existente (banco novo já nasce sem a coluna)
// e contagem de correções em log por tabela.
func init() {
	goMigrations = append(goMigrations,
		migration{version: 5, id: "0005_drop_users_features", run: dropUsersFeatures},
		migration{version: 6, id: "0006_sanitize_json_columns", run: sanitizeJSONColumns},
	)
}

// dropUsersFeatures arquiva valores não vazios de users.features em
// legacy_backup_2026_12 e dropa a coluna. Banco novo (baseline sem o
// campo no model) não tem a coluna: só cria a tabela de arquivo vazia,
// para o estado final ser igual nos dois caminhos. Remover
// legacy_backup_2026_12 depois de 30 dias estável em produção:
// DROP TABLE legacy_backup_2026_12;
func dropUsersFeatures(tx *gorm.DB) error {
	archivedAtType := "timestamptz"
	if tx.Dialector.Name() == "sqlite" {
		archivedAtType = "datetime"
	}
	if err := tx.Exec(fmt.Sprintf(
		"CREATE TABLE IF NOT EXISTS legacy_backup_2026_12 (user_id bigint, features text, archived_at %s)",
		archivedAtType)).Error; err != nil {
		return err
	}
	if !tx.Migrator().HasColumn("users", "features") {
		return nil
	}
	res := tx.Exec(
		"INSERT INTO legacy_backup_2026_12 (user_id, features, archived_at) "+
			"SELECT user_id, features, ? FROM users WHERE features IS NOT NULL AND features <> '' AND features <> '{}'",
		time.Now().UTC())
	if res.Error != nil {
		return res.Error
	}
	customLogger.DB("Migração 0005: %d valor(es) de users.features arquivados em legacy_backup_2026_12", res.RowsAffected)
	// ALTER cru: Migrator().DropColumn do driver SQLite quebra com tabela string.
	return tx.Exec("ALTER TABLE users DROP COLUMN features").Error
}

// jsonColumn é uma coluna de texto que guarda JSON de verdade.
// Fora da lista, de propósito (verificado no código): channels.reactions
// e native_reactions são emojis separados por vírgula, buttons.style é
// enum ("primary" etc.), user_caption_templates.reactions idem emojis e
// user_post_templates.template_data é criptografado — converter qualquer
// um deles para jsonb quebraria o dado.
type jsonColumn struct {
	table, column, pk, fallback string
}

var jsonColumns = []jsonColumn{
	{"scheduled_posts", "post_data", "id", "{}"},
	{"scheduled_posts", "schedule_days", "id", "[]"},
	{"channel_events", "metadata", "id", "{}"},
	{"default_captions", "entities", "caption_id", "[]"},
	{"separators", "emoji_entities_json", "id", "[]"},
	{"server_configs", "fixed_post_builder_payload", "id", "{}"},
}

// sanitizeJSONColumns corrige JSON inválido/vazio/nulo para o fallback
// da coluna, contando correções por tabela em log. Dado válido não é
// tocado. Sem isso, a conversão para jsonb (Postgres) falharia na
// primeira linha suja.
func sanitizeJSONColumns(tx *gorm.DB) error {
	for _, c := range jsonColumns {
		if !tx.Migrator().HasTable(c.table) || !tx.Migrator().HasColumn(c.table, c.column) {
			continue
		}
		type row struct {
			PK    string
			Value *string
		}
		var rows []row
		// pk pode ser texto ou inteiro; CAST para texto uniformiza.
		q := fmt.Sprintf("SELECT CAST(%s AS TEXT) AS pk, %s AS value FROM %s", c.pk, c.column, c.table)
		if err := tx.Raw(q).Scan(&rows).Error; err != nil {
			return fmt.Errorf("ler %s.%s: %w", c.table, c.column, err)
		}
		fixed := 0
		for _, r := range rows {
			v := ""
			if r.Value != nil {
				v = strings.TrimSpace(*r.Value)
			}
			if v != "" && json.Valid([]byte(v)) {
				continue
			}
			u := fmt.Sprintf("UPDATE %s SET %s = ? WHERE CAST(%s AS TEXT) = ?", c.table, c.column, c.pk)
			if err := tx.Exec(u, c.fallback, r.PK).Error; err != nil {
				return fmt.Errorf("sanear %s.%s pk=%s: %w", c.table, c.column, r.PK, err)
			}
			fixed++
		}
		if fixed > 0 {
			customLogger.DB("Migração 0006: %s.%s — %d linha(s) com JSON inválido/vazio corrigidas para %s",
				c.table, c.column, fixed, c.fallback)
		}
	}
	return nil
}
