package channelpost

import (
	"fmt"
	"strings"
	"sync"
	"time"

	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

type permissionCacheEntry struct {
	result    *PermissionCheckResult
	expiresAt time.Time
}

type PermissionManager struct {
	cache sync.Map // map[string]permissionCacheEntry
	// lastPrune limita a varredura oportunista de expirados.
	pruneMu   sync.Mutex
	lastPrune time.Time
}

var globalPermissionManager *PermissionManager
var oncePM sync.Once

func GetPermissionManager() *PermissionManager {
	oncePM.Do(func() {
		globalPermissionManager = &PermissionManager{}
	})
	return globalPermissionManager
}

func (pm *PermissionManager) CheckPermissions(channel *dbmodels.Channel, messageType MessageType) *PermissionCheckResult {
	if channel == nil {
		return pm.computePermissions(nil, messageType)
	}
	cacheKey := fmt.Sprintf("%d:%s:%d", channel.ID, messageType, channel.TokenVersion)

	now := time.Now()
	if val, ok := pm.cache.Load(cacheKey); ok {
		if entry, ok := val.(permissionCacheEntry); ok && now.Before(entry.expiresAt) {
			return entry.result
		}
		pm.cache.Delete(cacheKey)
	}

	result := pm.computePermissions(channel, messageType)
	pm.cache.Store(cacheKey, permissionCacheEntry{result: result, expiresAt: now.Add(CacheTTL)})
	pm.pruneExpired(now)

	return result
}

func (pm *PermissionManager) computePermissions(channel *dbmodels.Channel, messageType MessageType) *PermissionCheckResult {
	if channel == nil {
		return &PermissionCheckResult{Reason: "Canal nulo"}
	}

	// 1. Verificar permissões de mensagem (Edição/Legenda)
	canEdit := true
	useLinkPreview := true
	canAddReactions := true

	if channel.DefaultCaption != nil && channel.DefaultCaption.MessagePermission != nil {
		perm := channel.DefaultCaption.MessagePermission
		canAddReactions = perm.Reactions

		switch messageType {
		case MessageTypeText:
			canEdit = perm.Message
			useLinkPreview = perm.LinkPreview
		case MessageTypeAudio:
			canEdit = perm.Audio
		case MessageTypeVideo:
			canEdit = perm.Video
		case MessageTypePhoto:
			canEdit = perm.Photo
		case MessageTypeDocument:
			canEdit = perm.Document
		case MessageTypeSticker:
			canEdit = perm.Sticker
		case MessageTypeAnimation:
			canEdit = perm.GIF
		}
	}

	// 2. Verificar permissões de botões
	canAddButtons := true
	if channel.DefaultCaption != nil && channel.DefaultCaption.ButtonsPermission != nil {
		perm := channel.DefaultCaption.ButtonsPermission
		switch messageType {
		case MessageTypeText:
			canAddButtons = perm.Message
		case MessageTypeAudio:
			canAddButtons = perm.Audio
		case MessageTypeVideo:
			canAddButtons = perm.Video
		case MessageTypePhoto:
			canAddButtons = perm.Photo
		case MessageTypeDocument:
			canAddButtons = perm.Document
		case MessageTypeSticker:
			canAddButtons = perm.Sticker
		case MessageTypeAnimation:
			canAddButtons = perm.GIF
		}
	}

	return &PermissionCheckResult{
		CanEdit:           canEdit,
		CanAddButtons:     canAddButtons,
		CanEditButtons:    canAddButtons, // Por enquanto igual
		CanAddReactions:   canAddReactions,
		CanUseLinkPreview: useLinkPreview,
	}
}

// pruneExpired apaga entradas vencidas no máximo 1x/min (sem timer
// por entrada): TokenVersion antigo não acumula no mapa.
func (pm *PermissionManager) pruneExpired(now time.Time) {
	pm.pruneMu.Lock()
	if now.Sub(pm.lastPrune) < time.Minute {
		pm.pruneMu.Unlock()
		return
	}
	pm.lastPrune = now
	pm.pruneMu.Unlock()
	pm.cache.Range(func(key, value any) bool {
		if entry, ok := value.(permissionCacheEntry); ok && now.After(entry.expiresAt) {
			pm.cache.Delete(key)
		}
		return true
	})
}

func (pm *PermissionManager) InvalidateCache(channelID int64) {
	prefix := fmt.Sprintf("%d:", channelID)
	pm.cache.Range(func(key, _ any) bool {
		if k, ok := key.(string); ok && strings.HasPrefix(k, prefix) {
			pm.cache.Delete(key)
		}
		return true
	})
	logger.Bot("Invalidating permission cache for %d", channelID)
}
