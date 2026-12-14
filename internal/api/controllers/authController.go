package controllers

import (
	"encoding/json"
	"net/http"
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
	Username  string `json:"username"`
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

	// 2. Determinar Role
	role := auth.RoleUser
	isBlacklisted := false
	if req.UserID == config.OwnerID {
		role = auth.RoleOwner
	} else {
		user, err := ac.container.UserService.GetUserByID(ctx, req.UserID)
		if err != nil || user == nil {
			// Usuário novo: cria a partir dos dados do initData do Telegram.
			// UpsertUser preserva flags de admin/blacklist em conflito.
			{
				newUser := coretypes.UserUpsertInput{
					UserID:    tgUser.ID,
					FirstName: utils.RemoveHTMLTags(tgUser.FirstName),
				}
				if tgUser.Username != "" {
					newUser.Username = "@" + tgUser.Username
				}
				if upErr := ac.container.UserService.UpsertUser(ctx, newUser); upErr != nil {
					// Não bloqueia o login: o usuário pode já estar cadastrado
					// ou o banco pode ter falhado; o fluxo segue abaixo.
					logger.ErrorCtx(ctx.Request.Context(), "API", "Erro ao criar usuário no login: %v", upErr)
				}
				user, _ = ac.container.UserService.GetUserByID(ctx, req.UserID)
			}
		}
		if user != nil {
			if user.IsAdmin {
				role = auth.RoleAdmin
			}
			if user.IsBlacklisted {
				isBlacklisted = true
			}
		}
	}

	// 3. Gerar Token Seguro com a token_version atual do usuário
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

	// 4. Setar Cookie Seguro.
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
