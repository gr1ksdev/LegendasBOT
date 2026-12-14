package controllers

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/auth"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
	"github.com/leirbagxis/FreddyBot/internal/api/middleware"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

type AuthController struct {
	container Deps
	tokens    *auth.TokenService
}

func NewAuthController(c Deps, tokens *auth.TokenService) *AuthController {
	return &AuthController{container: c, tokens: tokens}
}

type LoginRequest struct {
	UserID int64 `json:"userID"`
}

type telegramLoginUser struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
	PhotoURL  string `json:"photo_url"`
}

// validTelegramPhotoURL aceita só a foto de perfil servida pelo
// Telegram (https em t.me/telegram.org), sem credenciais na URL.
// Qualquer outra coisa é descartada e a dashboard usa as iniciais.
func validTelegramPhotoURL(raw string) string {
	if raw == "" || len(raw) > 2048 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != "t.me" && host != "telegram.org" && !strings.HasSuffix(host, ".telegram.org") {
		return ""
	}
	return raw
}

func parseTelegramLoginUser(raw string) (telegramLoginUser, error) {
	var user telegramLoginUser
	if err := json.Unmarshal([]byte(raw), &user); err != nil {
		return telegramLoginUser{}, err
	}
	return user, nil
}

func telegramUserMatches(raw string, userID int64) bool {
	user, err := parseTelegramLoginUser(raw)
	return err == nil && user.ID == userID
}

func (ac *AuthController) Login(ctx *gin.Context) {
	var req LoginRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		metrics.RecordAuthFailure("login", "bad_request")
		ctx.Error(errors.BadRequest("Dados inválidos"))
		return
	}

	authData := ctx.GetHeader("x-telegram-init-data")
	if authData == "" {
		metrics.RecordAuthFailure("login", "missing_init_data")
		ctx.Error(errors.New(http.StatusUnauthorized, "InitData ausente"))
		return
	}

	// 1. Validação RIGOROSA do Telegram
	validateResult := auth.ValidateTelegramInitData(authData, 3600)
	if !validateResult.IsValid {
		metrics.RecordAuthFailure("login", "invalid_init_data")
		ctx.Error(errors.New(http.StatusUnauthorized, "Autenticação do Telegram falhou"))
		return
	}

	// 1.1 Verificar se o userID do InitData condiz com o userID do Request
	userDataRaw, ok := validateResult.Data["user"]
	if !ok {
		metrics.RecordAuthFailure("login", "missing_user_data")
		ctx.Error(errors.New(http.StatusUnauthorized, "Dados de usuário ausentes no Telegram"))
		return
	}

	if !telegramUserMatches(userDataRaw, req.UserID) {
		metrics.RecordAuthFailure("login", "user_mismatch")
		ctx.Error(errors.ErrForbidden)
		return
	}
	tgUser, _ := parseTelegramLoginUser(userDataRaw)

	// 2. Sincronizar nome/foto do Telegram (InitData já validado acima)
	// a cada login: nome e photo_url mudam com o tempo. UpsertUser
	// preserva flags de admin/blacklist e não apaga foto/sobrenome
	// quando este login não os traz.
	profile := coretypes.UserUpsertInput{
		UserID:    tgUser.ID,
		FirstName: utils.RemoveHTMLTags(tgUser.FirstName),
		LastName:  utils.RemoveHTMLTags(tgUser.LastName),
		PhotoURL:  validTelegramPhotoURL(tgUser.PhotoURL),
	}
	if tgUser.Username != "" {
		profile.Username = "@" + tgUser.Username
	}
	if upErr := ac.container.UserService.UpsertUser(ctx, profile); upErr != nil {
		// Não bloqueia o login: o fluxo segue com o cadastro existente.
		logger.ErrorCtx(ctx.Request.Context(), "API", "Erro ao sincronizar usuário no login: %v", upErr)
	}

	// 3. Determinar Role
	role := auth.RoleUser
	isBlacklisted := false
	if req.UserID == config.OwnerID {
		role = auth.RoleOwner
	} else if user, err := ac.container.UserService.GetUserByID(ctx, req.UserID); err == nil && user != nil {
		if user.IsAdmin {
			role = auth.RoleAdmin
		}
		isBlacklisted = user.IsBlacklisted
	}

	// 4. Gerar Token Seguro com a token_version atual do usuário
	// (claim `tv` conferido a cada request; logout revoga).
	tv := int64(1)
	if existing, err := ac.container.UserService.GetUserByID(ctx, req.UserID); err == nil && existing != nil && existing.TokenVersion > 0 {
		tv = existing.TokenVersion
	}
	token, err := ac.tokens.GenerateToken(req.UserID, role, tv, 12*time.Hour)
	if err != nil {
		metrics.RecordAuthFailure("login", "token_generation")
		ctx.Error(errors.Internal(err))
		return
	}

	// 5. Setar Cookie Seguro.
	// Telegram Mini Apps rodam em WebView/iframe de terceiros: cookies
	// SameSite=Strict são descartados e a primeira autenticação de usuários
	// novos falha. Em prod usamos SameSite=None+Secure (requer HTTPS); em dev,
	// SameSite=Lax para funcionar em HTTP local.
	sameSite := http.SameSiteLaxMode
	if config.AppEnv != "dev" {
		sameSite = http.SameSiteNoneMode
	}
	http.SetCookie(ctx.Writer, &http.Cookie{
		Name:     "token",
		Value:    token,
		Path:     "/",
		MaxAge:   43200, // 12h
		HttpOnly: true,
		Secure:   config.AppEnv != "dev",
		SameSite: sameSite,
	})

	// Cookie do double-submit CSRF (legível pelo dashboard).
	middleware.SetCSRFCookie(ctx)

	metrics.Inc("auth_logins_total", "Logins com sucesso por role.", metrics.Labels{"role": string(role)})
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.LoginDataDTO{
		IsBlacklisted: isBlacklisted,
		Role:          string(role),
		FirstName:     profile.FirstName,
		LastName:      profile.LastName,
		Username:      profile.Username,
		PhotoURL:      profile.PhotoURL,
	}, "Login realizado com sucesso"))
}

// Logout revoga todos os JWTs do usuário (token_version+1) e limpa os
// cookies. Rota protegida: exige sessão válida para revogar a própria.
func (ac *AuthController) Logout(ctx *gin.Context) {
	userID := auth.GetUserID(ctx)
	if userID == 0 {
		ctx.Error(errors.ErrUnauthorized)
		return
	}
	if err := ac.container.UserService.RevokeSessions(ctx, userID); err != nil {
		ctx.Error(err)
		return
	}
	sameSite := http.SameSiteLaxMode
	if config.AppEnv != "dev" {
		sameSite = http.SameSiteNoneMode
	}
	for _, name := range []string{"token", middleware.CSRFCookieName} {
		http.SetCookie(ctx.Writer, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: name == "token",
			Secure:   config.AppEnv != "dev",
			SameSite: sameSite,
		})
	}
	ctx.JSON(http.StatusOK, types.NewSuccessResponse[any](nil, "Logout realizado com sucesso"))
}
