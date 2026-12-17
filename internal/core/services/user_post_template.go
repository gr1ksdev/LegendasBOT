package services

import (
	"context"
	"fmt"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/crypto"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"gorm.io/gorm"
)

// legacyTemplateKey é a chave hardcoded antiga. Ela NÃO cifra mais
// nada: só entra na cadeia de leitura para rascunho gravado antes
// desta correção continuar abrindo (migração compatível). Depois
// que todos os rascunhos forem regravados, pode sair.
const legacyTemplateKey = "freddybot-secure-draft-key-aes256"

type UserPostTemplateService struct {
	repo *repositories.UserPostTemplateRepository
	// secretKey: override explícito (SetSecretKey/teste). Vazio =
	// resolve da config a cada uso (env pode ser recarregada).
	secretKey string
}

func NewUserPostTemplateService(repo *repositories.UserPostTemplateRepository) *UserPostTemplateService {
	return &UserPostTemplateService{repo: repo}
}

// SetSecretKey fixa a chave primária (antes era o único caminho e
// ninguém chamava — a chave hardcoded valia para sempre).
func (s *UserPostTemplateService) SetSecretKey(key string) {
	if key != "" {
		s.secretKey = key
	}
}

// primaryKey é a chave que cifra rascunho novo:
// TEMPLATE_ENCRYPTION_KEY > SECRET_KEY (documentado no .env-example
// como chave dos rascunhos) > override. Sem nenhuma, cai na legada
// só para não quebrar dev sem env — com aviso no log.
func (s *UserPostTemplateService) primaryKey() string {
	if s.secretKey != "" {
		return s.secretKey
	}
	if config.TemplateEncryptionKey != "" {
		return config.TemplateEncryptionKey
	}
	if config.SecretKey != "" {
		return config.SecretKey
	}
	logger.Warn("TEMPLATES", "TEMPLATE_ENCRYPTION_KEY/SECRET_KEY vazias: rascunhos cifrados com a chave legada (defina a env)")
	return legacyTemplateKey
}

// decryptKeys é a cadeia de leitura: primária, SECRET_KEY (se a
// primária veio da env dedicada, rascunho da era SECRET_KEY abre) e
// a legada hardcoded (rascunho pré-correção).
func (s *UserPostTemplateService) decryptKeys() []string {
	seen := map[string]bool{}
	var keys []string
	for _, k := range []string{s.primaryKey(), config.SecretKey, legacyTemplateKey} {
		if k != "" && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	return keys
}

func (s *UserPostTemplateService) decrypt(data string) ([]byte, error) {
	var lastErr error
	for _, key := range s.decryptKeys() {
		plain, err := crypto.DecryptAndDecompress(data, key)
		if err == nil {
			return plain, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func (s *UserPostTemplateService) SaveTemplate(ctx context.Context, ownerID int64, name, templateData string) (*models.UserPostTemplate, error) {
	if len(templateData) > maxTemplateDataLen {
		return nil, errors.BadRequest("Template muito grande")
	}
	count, err := s.repo.CountByOwner(ctx, ownerID)
	if err != nil {
		return nil, errors.Internal(err)
	}
	if count >= maxPostTemplatesPerUser {
		return nil, errors.BadRequest("Limite de rascunhos por usuário atingido")
	}
	encryptedData, err := crypto.CompressAndEncrypt([]byte(templateData), s.primaryKey())
	if err != nil {
		return nil, errors.Internal(err)
	}

	template := &models.UserPostTemplate{
		ID:           fmt.Sprintf("tpl_%d_%d", time.Now().UnixNano(), ownerID),
		OwnerID:      ownerID,
		Name:         name,
		TemplateData: encryptedData,
	}

	// Teto + criação atômicos com lock por usuário.
	err = s.repo.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := repositories.AdvisoryLock(tx, fmt.Sprintf("post-templates:user:%d", ownerID)); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&models.UserPostTemplate{}).Where("owner_id = ?", ownerID).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxPostTemplatesPerUser {
			return errors.BadRequest("Limite de rascunhos por usuário atingido")
		}
		return tx.Create(template).Error
	})
	if err != nil {
		return nil, appErrorOrInternal(err)
	}

	// Retorna com os dados descomprimidos/decifrados para o chamador
	template.TemplateData = templateData
	return template, nil
}

func (s *UserPostTemplateService) ListTemplates(ctx context.Context, ownerID int64) ([]models.UserPostTemplate, error) {
	templates, err := s.repo.GetByOwner(ctx, ownerID)
	if err != nil {
		return nil, err
	}

	for i := range templates {
		decryptedBytes, err := s.decrypt(templates[i].TemplateData)
		if err == nil {
			templates[i].TemplateData = string(decryptedBytes)
		}
	}

	return templates, nil
}

func (s *UserPostTemplateService) DeleteTemplate(ctx context.Context, id string, ownerID int64) error {
	return s.repo.Delete(ctx, id, ownerID)
}

func (s *UserPostTemplateService) GetTemplateByID(ctx context.Context, id string) (*models.UserPostTemplate, error) {
	tpl, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, errors.ErrNotFound
	}

	decryptedBytes, err := s.decrypt(tpl.TemplateData)
	if err == nil {
		tpl.TemplateData = string(decryptedBytes)
	}

	return tpl, nil
}

func (s *UserPostTemplateService) UpdateTemplateName(ctx context.Context, id string, ownerID int64, newName string) error {
	return s.repo.UpdateName(ctx, id, ownerID, newName)
}
