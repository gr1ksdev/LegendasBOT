package crypto

import (
	"bytes"
	"testing"
)

// Gzip-bomb: plaintext gigante comprime pequeno, mas a descompressão
// tem teto e recusa em vez de estourar a memória.
func TestDecryptAndDecompressCap(t *testing.T) {
	secret := "test-secret-with-at-least-32-characters"
	big := bytes.Repeat([]byte("a"), maxDecompressedBytes+1024)
	encoded, err := CompressAndEncrypt(big, secret)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if _, err := DecryptAndDecompress(encoded, secret); err == nil {
		t.Fatal("descompressão acima do teto deveria falhar")
	}

	// Legado em texto puro acima do teto também é recusado.
	if _, err := DecryptAndDecompress(string(big), secret); err == nil {
		t.Fatal("legado acima do teto deveria falhar")
	}

	// Tamanho normal continua round-trip.
	small := []byte(`{"ok":true}`)
	encoded, err = CompressAndEncrypt(small, secret)
	if err != nil {
		t.Fatalf("encrypt small: %v", err)
	}
	out, err := DecryptAndDecompress(encoded, secret)
	if err != nil || !bytes.Equal(out, small) {
		t.Fatalf("round-trip: %q %v", out, err)
	}
}
