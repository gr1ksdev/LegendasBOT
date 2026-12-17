package migrations

import (
	customLogger "github.com/leirbagxis/FreddyBot/pkg/logger"
	"gorm.io/gorm"
)

// 0018: posição única na fila de agendamentos.
//
// A criação concorrente de itens de fila lia o grupo e gravava a
// posição sem lock: duas criações pegavam a mesma posição. O
// service agora serializa com advisory lock + transação, e esta
// migração é o backstop no banco: renumera os itens vivos/enviados
// de cada grupo (ordem atual preservada: posição, created_at, id)
// para fechar duplicadas legadas e cria o índice único parcial.
// Grupo legado ” fica fora do índice (vale o grupo implícito
// dono+canal no claim); sent entra na renumeração para o reset de
// fila em loop não colidir com item vivo.
func init() {
	goMigrations = append(goMigrations,
		migration{version: 18, id: "0018_queue_position_unique", run: queuePositionUnique},
	)
}

func queuePositionUnique(tx *gorm.DB) error {
	if !tx.Migrator().HasTable("scheduled_posts") {
		return nil
	}
	type row struct {
		ID            string
		QueueGroupID  string
		QueuePosition int
	}
	var rows []row
	if err := tx.Table("scheduled_posts").
		Select("id, queue_group_id, queue_position").
		Where("schedule_type = 'queue' AND queue_group_id <> '' AND status IN ('pending', 'paused', 'processing', 'sent')").
		Order("queue_group_id ASC, queue_position ASC, created_at ASC, id ASC").
		Scan(&rows).Error; err != nil {
		return err
	}
	// Renumera em duas passadas (posições temporárias negativas)
	// para não colidir consigo mesmo se um índice parcial já
	// existir de uma tentativa anterior.
	next := map[string]int{}
	changed := 0
	for _, r := range rows {
		next[r.QueueGroupID]++
		if r.QueuePosition != next[r.QueueGroupID] {
			changed++
		}
	}
	if changed > 0 {
		next = map[string]int{}
		for _, r := range rows {
			next[r.QueueGroupID]++
			if err := tx.Exec("UPDATE scheduled_posts SET queue_position = ? WHERE id = ?",
				-next[r.QueueGroupID], r.ID).Error; err != nil {
				return err
			}
		}
		for _, r := range rows {
			if err := tx.Exec("UPDATE scheduled_posts SET queue_position = -queue_position WHERE id = ?", r.ID).Error; err != nil {
				return err
			}
		}
		customLogger.DB("Migração 0018: %d posição(ões) de fila renumeradas", changed)
	}
	return tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_schedule_queue_pos_unique
		ON scheduled_posts (queue_group_id, queue_position)
		WHERE schedule_type = 'queue' AND queue_group_id <> '' AND queue_position > 0
		  AND status IN ('pending', 'paused', 'processing')`).Error
}
