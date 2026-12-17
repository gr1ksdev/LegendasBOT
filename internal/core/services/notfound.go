package services

import (
	stderrors "errors"

	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"gorm.io/gorm"
)

// notFoundOrInternal separa "não existe" (404, definitivo) de erro
// de banco (500/retry): colapsar os dois fazia worker descartar job
// em falha transitória do Postgres e auth derrubar sessão válida
// como "usuário não encontrado".
func notFoundOrInternal(err error) error {
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return errors.ErrNotFound
	}
	return errors.Internal(err)
}

// IsNotFound diz se o erro é o 404 de domínio (para worker decidir
// descarte definitivo x retry).
func IsNotFound(err error) bool {
	return err == errors.ErrNotFound
}
