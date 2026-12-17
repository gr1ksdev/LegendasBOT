package repositories

import (
	"context"

	"gorm.io/gorm"
)

// deleteInBatches apaga em lotes de IDs (retenção): DELETE único de
// centenas de milhares de linhas trava a tabela e estoura o WAL;
// lote de 1000 com teto de lotes por passada mantém a limpeza
// horária curta e o resto sai na próxima janela.
const (
	retentionBatchSize  = 1000
	retentionMaxBatches = 100
)

func deleteInBatches(ctx context.Context, db *gorm.DB, model any, where string, args ...any) (int64, error) {
	var total int64
	for batch := 0; batch < retentionMaxBatches; batch++ {
		var ids []any
		q := db.WithContext(ctx).Model(model)
		if where != "" {
			q = q.Where(where, args...)
		}
		if err := q.Limit(retentionBatchSize).Pluck("id", &ids).Error; err != nil {
			return total, err
		}
		if len(ids) == 0 {
			break
		}
		res := db.WithContext(ctx).Where("id IN ?", ids).Delete(model)
		if res.Error != nil {
			return total, res.Error
		}
		total += res.RowsAffected
		if len(ids) < retentionBatchSize {
			break
		}
	}
	return total, nil
}
