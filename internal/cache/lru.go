package cache

import (
	"container/list"
	"sync"
	"time"
)

// ByteLRU é um cache LRU com teto em BYTES (auditoria M1/M2): mídia e
// foto de canal não crescem a heap sem limite. Entrada maior que o
// teto total não é cacheada. Expiração é checada no acesso e na
// inserção (sem goroutine).
type ByteLRU struct {
	mu       sync.Mutex
	maxBytes int64
	ttl      time.Duration
	bytes    int64
	order    *list.List // frente = mais recente
	items    map[string]*list.Element
}

type byteLRUEntry struct {
	key         string
	contentType string
	etag        string
	data        []byte
	expiresAt   time.Time
}

// CachedBytes é o valor devolvido pelo ByteLRU.
type CachedBytes struct {
	ContentType string
	ETag        string
	Data        []byte
}

func NewByteLRU(maxBytes int64, ttl time.Duration) *ByteLRU {
	return &ByteLRU{
		maxBytes: maxBytes,
		ttl:      ttl,
		order:    list.New(),
		items:    make(map[string]*list.Element),
	}
}

func (l *ByteLRU) Get(key string) (*CachedBytes, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	el, ok := l.items[key]
	if !ok {
		return nil, false
	}
	entry := el.Value.(*byteLRUEntry)
	if time.Now().After(entry.expiresAt) {
		l.removeLocked(el)
		return nil, false
	}
	l.order.MoveToFront(el)
	return &CachedBytes{ContentType: entry.contentType, ETag: entry.etag, Data: entry.data}, true
}

// Put insere/atualiza e despeja os menos recentes até caber no teto.
// Retorna false se o item sozinho estoura o teto (não cacheado).
func (l *ByteLRU) Put(key, contentType, etag string, data []byte) bool {
	if int64(len(data)) > l.maxBytes {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if el, ok := l.items[key]; ok {
		l.removeLocked(el)
	}
	entry := &byteLRUEntry{
		key:         key,
		contentType: contentType,
		etag:        etag,
		data:        data,
		expiresAt:   time.Now().Add(l.ttl),
	}
	l.items[key] = l.order.PushFront(entry)
	l.bytes += int64(len(data))
	now := time.Now()
	for l.bytes > l.maxBytes {
		back := l.order.Back()
		if back == nil {
			break
		}
		l.removeLocked(back)
	}
	// Aproveita para limpar expirados da cauda.
	for {
		back := l.order.Back()
		if back == nil || now.Before(back.Value.(*byteLRUEntry).expiresAt) {
			break
		}
		l.removeLocked(back)
	}
	return true
}

func (l *ByteLRU) Delete(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if el, ok := l.items[key]; ok {
		l.removeLocked(el)
	}
}

// Bytes devolve o total atual (testes/métricas).
func (l *ByteLRU) Bytes() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.bytes
}

// Len devolve o número de entradas.
func (l *ByteLRU) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.items)
}

func (l *ByteLRU) removeLocked(el *list.Element) {
	entry := el.Value.(*byteLRUEntry)
	l.order.Remove(el)
	delete(l.items, entry.key)
	l.bytes -= int64(len(entry.data))
}
