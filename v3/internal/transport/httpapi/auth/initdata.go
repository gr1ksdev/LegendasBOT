// Package auth valida o initData do Telegram WebApp e emite/valida JWTs.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	ErrMissingHash = errors.New("initData sem hash")
	ErrInvalidHash = errors.New("assinatura do initData inválida")
	ErrExpired     = errors.New("initData expirado")
	ErrMissingUser = errors.New("initData sem usuário")
)

// User são os dados do usuário Telegram presentes no initData.
type User struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

// InitData é o resultado validado do initData.
type InitData struct {
	User     User
	AuthDate time.Time
	QueryID  string
}

// ValidateInitData confere a assinatura HMAC do initData do Telegram WebApp
// e a idade de auth_date. maxAge <= 0 desabilita a checagem de idade.
//
// Algoritmo oficial:
//
//	secret = HMAC_SHA256(key="WebAppData", msg=bot_token)
//	hash   = hex(HMAC_SHA256(key=secret, msg=data_check_string))
func ValidateInitData(raw, botToken string, maxAge time.Duration) (*InitData, error) {
	if botToken == "" {
		return nil, errors.New("bot token não configurado")
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, fmt.Errorf("initData inválido: %w", err)
	}
	gotHash := values.Get("hash")
	if gotHash == "" {
		return nil, ErrMissingHash
	}
	values.Del("hash")

	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var check strings.Builder
	for i, k := range keys {
		if i > 0 {
			check.WriteByte('\n')
		}
		check.WriteString(k)
		check.WriteByte('=')
		check.WriteString(values.Get(k))
	}

	secret := hmacSHA256([]byte("WebAppData"), []byte(botToken))
	expected := hex.EncodeToString(hmacSHA256(secret, []byte(check.String())))
	if subtle.ConstantTimeCompare([]byte(expected), []byte(gotHash)) != 1 {
		return nil, ErrInvalidHash
	}

	authUnix, err := strconv.ParseInt(values.Get("auth_date"), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("initData com auth_date inválido: %w", err)
	}
	authDate := time.Unix(authUnix, 0).UTC()

	now := time.Now()
	if authDate.After(now.Add(time.Minute)) {
		return nil, ErrExpired
	}
	if maxAge > 0 && now.Sub(authDate) > maxAge {
		return nil, ErrExpired
	}

	var user User
	if rawUser := values.Get("user"); rawUser != "" {
		if err := json.Unmarshal([]byte(rawUser), &user); err != nil {
			return nil, fmt.Errorf("initData com user inválido: %w", err)
		}
	}
	if user.ID == 0 {
		return nil, ErrMissingUser
	}

	return &InitData{User: user, AuthDate: authDate, QueryID: values.Get("query_id")}, nil
}

func hmacSHA256(key, msg []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(msg)
	return mac.Sum(nil)
}
