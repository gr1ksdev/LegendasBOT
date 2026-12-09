package auth

import (
	"testing"
	"time"
)

const testSecret = "chave-de-teste-com-mais-de-32-caracteres!"

func TestJWT_RoundTrip(t *testing.T) {
	issuer, err := NewIssuer(testSecret, "teste", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	token, expiresAt, err := issuer.Issue(123456789, RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if !expiresAt.After(time.Now()) {
		t.Error("expiração deveria ser futura")
	}

	claims, err := issuer.Verify(token)
	if err != nil {
		t.Fatal(err)
	}
	if claims.UserID != 123456789 || claims.Role != RoleAdmin {
		t.Errorf("claims = %+v", claims)
	}
}

func TestJWT_Expired(t *testing.T) {
	issuer, err := NewIssuer(testSecret, "teste", time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := issuer.Issue(1, RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if _, err := issuer.Verify(token); err == nil {
		t.Fatal("esperava erro para token expirado")
	}
}

func TestJWT_WrongIssuer(t *testing.T) {
	a, _ := NewIssuer(testSecret, "emissor-a", time.Hour)
	b, _ := NewIssuer(testSecret, "emissor-b", time.Hour)

	token, _, err := a.Issue(1, RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Verify(token); err == nil {
		t.Fatal("esperava erro de issuer")
	}
}

func TestJWT_Tampered(t *testing.T) {
	issuer, _ := NewIssuer(testSecret, "teste", time.Hour)
	token, _, _ := issuer.Issue(1, RoleUser)

	if _, err := issuer.Verify(token + "x"); err == nil {
		t.Fatal("esperava erro para token adulterado")
	}
}

func TestNewIssuerValidation(t *testing.T) {
	if _, err := NewIssuer("", "x", time.Hour); err == nil {
		t.Error("esperava erro para secret vazio")
	}
	if _, err := NewIssuer("secret", "x", 0); err == nil {
		t.Error("esperava erro para ttl zero")
	}
}
