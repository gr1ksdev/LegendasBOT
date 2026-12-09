package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testBotToken = "123456:test-token"

// buildInitData gera um initData válido de forma independente da implementação
// (oráculo do teste).
func buildInitData(t *testing.T, botToken string, userID int64, authDate time.Time) string {
	t.Helper()

	values := url.Values{}
	values.Set("auth_date", strconv.FormatInt(authDate.Unix(), 10))
	values.Set("query_id", "AAH")
	values.Set("user", fmt.Sprintf(`{"id":%d,"first_name":"Ana","username":"aninha"}`, userID))

	keys := []string{"auth_date", "query_id", "user"}
	var check strings.Builder
	for i, k := range keys {
		if i > 0 {
			check.WriteByte('\n')
		}
		check.WriteString(k)
		check.WriteByte('=')
		check.WriteString(values.Get(k))
	}

	secret := hmac.New(sha256.New, []byte("WebAppData"))
	secret.Write([]byte(botToken))
	h := hmac.New(sha256.New, secret.Sum(nil))
	h.Write([]byte(check.String()))
	values.Set("hash", hex.EncodeToString(h.Sum(nil)))

	return values.Encode()
}

func TestValidateInitDataOK(t *testing.T) {
	raw := buildInitData(t, testBotToken, 123456789, time.Now())

	data, err := ValidateInitData(raw, testBotToken, time.Hour)
	if err != nil {
		t.Fatalf("ValidateInitData: %v", err)
	}
	if data.User.ID != 123456789 {
		t.Errorf("User.ID = %d", data.User.ID)
	}
	if data.User.Username != "aninha" {
		t.Errorf("User.Username = %q", data.User.Username)
	}
}

func TestValidateInitDataTampered(t *testing.T) {
	raw := buildInitData(t, testBotToken, 123456789, time.Now())
	values, _ := url.ParseQuery(raw)
	values.Set("user", `{"id":999,"first_name":"Hacker"}`)
	values.Del("hash")
	values.Set("hash", "00")

	if _, err := ValidateInitData(values.Encode(), testBotToken, time.Hour); !errors.Is(err, ErrInvalidHash) {
		t.Fatalf("esperava ErrInvalidHash, obteve %v", err)
	}
}

func TestValidateInitDataWrongToken(t *testing.T) {
	raw := buildInitData(t, testBotToken, 123456789, time.Now())
	if _, err := ValidateInitData(raw, "outro:token", time.Hour); !errors.Is(err, ErrInvalidHash) {
		t.Fatalf("esperava ErrInvalidHash, obteve %v", err)
	}
}

func TestValidateInitDataExpired(t *testing.T) {
	raw := buildInitData(t, testBotToken, 123456789, time.Now().Add(-2*time.Hour))
	if _, err := ValidateInitData(raw, testBotToken, time.Hour); !errors.Is(err, ErrExpired) {
		t.Fatalf("esperava ErrExpired, obteve %v", err)
	}
}

func TestValidateInitDataMissingHash(t *testing.T) {
	raw := url.Values{"auth_date": {"1"}, "user": {`{"id":1}`}}.Encode()
	if _, err := ValidateInitData(raw, testBotToken, time.Hour); !errors.Is(err, ErrMissingHash) {
		t.Fatalf("esperava ErrMissingHash, obteve %v", err)
	}
}
