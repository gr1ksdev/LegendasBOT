package services

import (
	"testing"

	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/crypto"
)

func TestTemplateKeyChainReadsLegacyAndSecretKey(t *testing.T) {
	oldTpl, oldSecret := config.TemplateEncryptionKey, config.SecretKey
	defer func() { config.TemplateEncryptionKey, config.SecretKey = oldTpl, oldSecret }()
	config.TemplateEncryptionKey = "chave-dedicada-de-templates-32-chars!!"
	config.SecretKey = "secret-key-do-jwt-com-mais-de-32-chars"

	svc := NewUserPostTemplateService(nil)
	if svc.primaryKey() != config.TemplateEncryptionKey {
		t.Fatalf("primária deveria ser TEMPLATE_ENCRYPTION_KEY, veio %q", svc.primaryKey())
	}
	// Rascunho da era hardcoded e da era SECRET_KEY continuam abrindo.
	for _, key := range []string{legacyTemplateKey, config.SecretKey, config.TemplateEncryptionKey} {
		enc, err := crypto.CompressAndEncrypt([]byte(`{"texto":"oi"}`), key)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := svc.decrypt(enc)
		if err != nil || string(plain) != `{"texto":"oi"}` {
			t.Fatalf("decrypt com chave %q: %q, %v", key, plain, err)
		}
	}
	// Sem env dedicada, a primária deriva de SECRET_KEY.
	config.TemplateEncryptionKey = ""
	if svc.primaryKey() != config.SecretKey {
		t.Fatalf("sem env dedicada a primária é SECRET_KEY, veio %q", svc.primaryKey())
	}
}
