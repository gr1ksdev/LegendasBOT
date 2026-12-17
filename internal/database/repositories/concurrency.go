package repositories

import (
	"errors"
	"fmt"

	"gorm.io/gorm"
)

// ErrLayoutConflict: layout referencia botão inexistente/de outro
// dono, ou a célula final colide com botão fora do layout parcial.
var ErrLayoutConflict = errors.New("layout conflita com os botões existentes")

// AdvisoryLock serializa, dentro da transação, operações
// count-then-create do mesmo pai (tetos por canal/usuário/template
// estouravam sob concorrência: duas requests contavam N-1 e ambas
// criavam). No Postgres é pg_advisory_xact_lock pela chave; no
// SQLite (testes) a transação de escrita já serializa.
func AdvisoryLock(tx *gorm.DB, key string) error {
	if tx == nil || tx.Dialector == nil || tx.Dialector.Name() != "postgres" {
		return nil
	}
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", key).Error
}

func layoutLockKey(kind string, id any) string {
	return fmt.Sprintf("layout:%s:%v", kind, id)
}

// LayoutPosition é uma célula pedida no layout.
type LayoutPosition struct {
	ID string
	X  int
	Y  int
}

// ApplyLayout aplica posições dentro da transação conferindo
// RowsAffected de cada update (antes: botão inexistente/de outro
// dono era no-op silencioso e o layout "salvava" parcial) e a
// colisão com botões FORA do layout (layout parcial movendo botão
// para a célula de um omitido deixava célula duplicada).
// existing mapeia button_id -> célula atual de todos os botões do pai.
func ApplyLayout(tx *gorm.DB, model any, ownerColumn string, ownerID any, positions []LayoutPosition, existing map[string][2]int) error {
	moving := make(map[string]bool, len(positions))
	for _, pos := range positions {
		if _, ok := existing[pos.ID]; !ok {
			return fmt.Errorf("%w: botão %s não existe neste pai", ErrLayoutConflict, pos.ID)
		}
		moving[pos.ID] = true
	}
	occupied := map[[2]int]string{}
	for id, cell := range existing {
		if !moving[id] {
			occupied[cell] = id
		}
	}
	for _, pos := range positions {
		cell := [2]int{pos.X, pos.Y}
		if other, ok := occupied[cell]; ok {
			return fmt.Errorf("%w: célula (%d,%d) já ocupada pelo botão %s fora do layout", ErrLayoutConflict, pos.X, pos.Y, other)
		}
		occupied[cell] = pos.ID
	}
	for _, pos := range positions {
		res := tx.Model(model).
			Where("button_id = ? AND "+ownerColumn+" = ?", pos.ID, ownerID).
			Updates(map[string]interface{}{
				"position_x": pos.X,
				"position_y": pos.Y,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("%w: botão %s não foi atualizado", ErrLayoutConflict, pos.ID)
		}
	}
	return nil
}
