// Package miniapp concentra a assinatura e a URL do mini-app/dashboard.
// Fica fora de internal/api para os handlers do Telegram poderem usar
// sem importar a camada HTTP.
package miniapp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/leirbagxis/FreddyBot/pkg/config"
)

func GenerateSignature(ownerID, channelID, secret string) string {
	sum := ownerID + channelID
	data := fmt.Sprintf("signaturePayload:%s", sum)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(data))
	return hex.EncodeToString(mac.Sum(nil))
}

func ValidateSignature(ownerID, channelID, receivedSig, secret string) bool {
	expectedSig := GenerateSignature(ownerID, channelID, secret)
	return hmac.Equal([]byte(expectedSig), []byte(receivedSig))
}

func GenerateMiniAppUrl(userID, channelID string) string {
	return fmt.Sprintf("%s/dashboard/%s", config.AppURL, channelID)
}
