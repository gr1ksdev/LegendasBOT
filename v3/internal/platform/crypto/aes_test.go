package crypto

import (
	"bytes"
	"errors"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	c, err := New("uma-chave-secreta-qualquer")
	if err != nil {
		t.Fatal(err)
	}

	secret := []byte("sessão MTProto sensível")
	enc, err := c.Encrypt(secret)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(enc, secret) {
		t.Fatal("ciphertext contém o texto original")
	}

	dec, err := c.Decrypt(enc)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(dec, secret) {
		t.Fatalf("dec = %q, quer %q", dec, secret)
	}
}

func TestNonceIsRandom(t *testing.T) {
	c, _ := New("segredo")
	a, _ := c.Encrypt([]byte("mesmo texto"))
	b, _ := c.Encrypt([]byte("mesmo texto"))
	if bytes.Equal(a, b) {
		t.Error("duas cifragens do mesmo texto não deveriam ser iguais")
	}
}

func TestTampered(t *testing.T) {
	c, _ := New("segredo")
	enc, _ := c.Encrypt([]byte("texto"))
	enc[len(enc)-1] ^= 0xFF

	if _, err := c.Decrypt(enc); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("esperava ErrInvalidCiphertext, obteve %v", err)
	}
	if _, err := c.Decrypt([]byte("curto")); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("esperava ErrInvalidCiphertext, obteve %v", err)
	}
}

func TestWrongSecret(t *testing.T) {
	a, _ := New("segredo-a")
	b, _ := New("segredo-b")

	enc, _ := a.Encrypt([]byte("texto"))
	if _, err := b.Decrypt(enc); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("esperava ErrInvalidCiphertext, obteve %v", err)
	}
}

func TestEmptySecret(t *testing.T) {
	if _, err := New(""); !errors.Is(err, ErrEmptySecret) {
		t.Fatalf("esperava ErrEmptySecret, obteve %v", err)
	}
}
