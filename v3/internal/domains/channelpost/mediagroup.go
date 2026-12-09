package channelpost

import (
	"context"
	"sync"
	"time"
)

const mediaGroupTTL = time.Hour

// MediaGroupCollector agrupa as mensagens de um álbum (media_group_id) com
// debounce e emite um único Context consolidado.
type MediaGroupCollector struct {
	mu        sync.Mutex
	groups    map[string]*pendingGroup
	processed map[string]time.Time
	window    func(items int) time.Duration
	emit      func(*Context)
}

type pendingGroup struct {
	first Post
	items []MediaItem
	timer *time.Timer
}

// DefaultWindow é o debounce da v2: 800ms + 200ms por item, no máximo 2s.
func DefaultWindow(items int) time.Duration {
	d := time.Duration(800+items*200) * time.Millisecond
	if d > 2*time.Second {
		d = 2 * time.Second
	}
	return d
}

// NewMediaGroupCollector cria o coletor. window define o debounce por
// quantidade de itens (nil usa DefaultWindow); emit recebe o álbum pronto.
func NewMediaGroupCollector(window func(items int) time.Duration, emit func(*Context)) *MediaGroupCollector {
	if window == nil {
		window = DefaultWindow
	}
	return &MediaGroupCollector{
		groups:    map[string]*pendingGroup{},
		processed: map[string]time.Time{},
		window:    window,
		emit:      emit,
	}
}

// Add agrupa o post. Retorna true se ele foi absorvido pelo coletor (o
// pipeline original deve parar) e false se não for álbum.
func (c *MediaGroupCollector) Add(ctx *Context) bool {
	post := ctx.Post
	if post.MediaGroupID == "" {
		return false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	for id, at := range c.processed {
		if now.Sub(at) > mediaGroupTTL {
			delete(c.processed, id)
		}
	}
	if _, done := c.processed[post.MediaGroupID]; done {
		return true
	}

	group, ok := c.groups[post.MediaGroupID]
	if !ok {
		group = &pendingGroup{first: post}
		c.groups[post.MediaGroupID] = group
	}

	group.items = append(group.items, MediaItem{
		MessageID:       post.MessageID,
		FileID:          post.MediaFileID,
		HasCaption:      post.Caption != "",
		Caption:         post.Caption,
		CaptionEntities: post.CaptionEntities,
	})

	if group.timer != nil {
		group.timer.Stop()
	}
	groupID := post.MediaGroupID
	group.timer = time.AfterFunc(c.window(len(group.items)), func() { c.flush(groupID) })
	return true
}

// flush consolida o álbum e emite, exatamente uma vez por grupo.
func (c *MediaGroupCollector) flush(groupID string) {
	c.mu.Lock()
	group, ok := c.groups[groupID]
	if !ok {
		c.mu.Unlock()
		return
	}
	delete(c.groups, groupID)
	c.processed[groupID] = time.Now()
	items := group.items
	post := group.first
	c.mu.Unlock()

	post.MediaGroupID = groupID
	post.GroupMessages = items
	post.MessageID = items[0].MessageID // a edição acontece na primeira mensagem
	post.Text = ""
	post.Caption = ""
	post.CaptionEntities = nil

	c.emit(&Context{Ctx: context.Background(), Post: post})
}
