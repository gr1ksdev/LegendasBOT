package cache

import (
	"bytes"
	"testing"
	"time"
)

func TestByteLRUEvictsLeastRecentByBytes(t *testing.T) {
	lru := NewByteLRU(100, time.Hour)
	lru.Put("a", "image/jpeg", "", bytes.Repeat([]byte{1}, 40))
	lru.Put("b", "image/jpeg", "", bytes.Repeat([]byte{2}, 40))
	// Toca "a": "b" vira o menos recente.
	if _, ok := lru.Get("a"); !ok {
		t.Fatal("a deveria estar no cache")
	}
	lru.Put("c", "image/jpeg", "", bytes.Repeat([]byte{3}, 40))
	if _, ok := lru.Get("b"); ok {
		t.Fatal("b (LRU) deveria ter sido despejado")
	}
	if _, ok := lru.Get("a"); !ok {
		t.Fatal("a deveria continuar")
	}
	if lru.Bytes() > 100 {
		t.Fatalf("bytes acima do teto: %d", lru.Bytes())
	}
}

func TestByteLRURejectsOversizedAndExpires(t *testing.T) {
	lru := NewByteLRU(10, 20*time.Millisecond)
	if lru.Put("big", "image/jpeg", "", bytes.Repeat([]byte{1}, 11)) {
		t.Fatal("item maior que o teto não pode cachear")
	}
	lru.Put("x", "image/jpeg", "", []byte{1, 2, 3})
	time.Sleep(30 * time.Millisecond)
	if _, ok := lru.Get("x"); ok {
		t.Fatal("item expirado não pode voltar")
	}
}

func TestChannelPhotoV2RoundTripRawBytes(t *testing.T) {
	data := []byte{0xff, 0xd8, 0xff, '\n', 0x00, 0x10}
	raw := encodeChannelPhoto(&CachedChannelPhoto{Data: data, ContentType: "image/jpeg", ETag: `"abc"`})
	// Sem base64: o payload cru aparece no final, sem inchar 33%.
	if !bytes.HasSuffix(raw, data) {
		t.Fatalf("payload não está cru: %q", raw)
	}
	photo, ok := decodeChannelPhoto(raw)
	if !ok || photo.ContentType != "image/jpeg" || photo.ETag != `"abc"` || !bytes.Equal(photo.Data, data) {
		t.Fatalf("round-trip falhou: %+v ok=%v", photo, ok)
	}
	if _, ok := decodeChannelPhoto([]byte(`{"data":"base64legado"}`)); ok {
		t.Fatal("formato legado não pode decodificar como v2")
	}
}
