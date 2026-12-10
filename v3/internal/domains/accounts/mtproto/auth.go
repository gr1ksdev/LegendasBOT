// Package mtproto autentica contas Telegram via MTProto (gotd) e entrega a
// sessão pronta para o domínio accounts persistir criptografada.
package mtproto

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gotd/log"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/accounts"
)

// AuthState é o estado temporário da autenticação de um usuário.
type AuthState struct {
	UserID        int64  `json:"userId"`
	PhoneNumber   string `json:"phoneNumber"`
	PhoneCodeHash string `json:"phoneCodeHash"`
	SessionHex    string `json:"sessionHex,omitempty"`
	HasPassword   bool   `json:"hasPassword"`
}

func (s *AuthState) sessionBytes() ([]byte, error) {
	if s.SessionHex == "" {
		return nil, nil
	}
	return hex.DecodeString(s.SessionHex)
}

func (s *AuthState) setSession(data []byte) {
	if len(data) == 0 {
		s.SessionHex = ""
		return
	}
	s.SessionHex = hex.EncodeToString(data)
}

// Passos do fluxo.
const (
	StepPhone    = "phone"
	StepCode     = "code"
	StepPassword = "password"
	StepDone     = "done"
	StepError    = "error"
)

// Status é o resultado de cada etapa.
type Status struct {
	Step        string `json:"step"`
	Error       string `json:"error,omitempty"`
	HasPassword bool   `json:"hasPassword,omitempty"`
}

// ErrStateNotFound indica que o estado expirou.
var ErrStateNotFound = errors.New("sessão de autenticação expirada")

// StateStore guarda o estado temporário do fluxo.
type StateStore interface {
	Save(ctx context.Context, state *AuthState) error
	Load(ctx context.Context, userID int64) (*AuthState, error)
	Delete(ctx context.Context, userID int64) error
}

// RedisStateStore guarda o estado no Redis com TTL curto.
type RedisStateStore struct {
	client *redis.Client
	ttl    time.Duration
}

// NewRedisStateStore cria o store (TTL padrão de 5 minutos).
func NewRedisStateStore(client *redis.Client, ttl time.Duration) *RedisStateStore {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &RedisStateStore{client: client, ttl: ttl}
}

func stateKey(userID int64) string {
	return fmt.Sprintf("mtproto_auth:%d", userID)
}

// Save grava o estado.
func (s *RedisStateStore) Save(ctx context.Context, state *AuthState) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return s.client.Set(ctx, stateKey(state.UserID), raw, s.ttl).Err()
}

// Load devolve ErrStateNotFound quando expirou.
func (s *RedisStateStore) Load(ctx context.Context, userID int64) (*AuthState, error) {
	raw, err := s.client.Get(ctx, stateKey(userID)).Bytes()
	if err != nil {
		if err == redis.Nil {
			return nil, ErrStateNotFound
		}
		return nil, err
	}
	var state AuthState
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, err
	}
	return &state, nil
}

// Delete remove o estado.
func (s *RedisStateStore) Delete(ctx context.Context, userID int64) error {
	return s.client.Del(ctx, stateKey(userID)).Err()
}

// AccountSaver persiste a sessão autenticada (implementado por
// *accounts.Repository).
type AccountSaver interface {
	SaveSession(ctx context.Context, acc accounts.ConnectedAccount, session []byte) (*accounts.ConnectedAccount, error)
}

// Service gerencia o fluxo de autenticação MTProto.
type Service struct {
	store   StateStore
	appID   int
	appHash string
	saver   AccountSaver
	log     *zap.Logger
}

// NewService cria o serviço de autenticação.
func NewService(store StateStore, appID int, appHash string, saver AccountSaver, log *zap.Logger) *Service {
	if log == nil {
		log = zap.NewNop()
	}
	return &Service{store: store, appID: appID, appHash: appHash, saver: saver, log: log}
}

// Configured indica se as credenciais MTProto estão presentes.
func (s *Service) Configured() bool {
	return s.appID > 0 && s.appHash != ""
}

// captureSession implementa telegram.SessionStorage capturando os dados da
// sessão (inclui DC) durante o fluxo.
type captureSession struct {
	data []byte
}

func (c *captureSession) LoadSession(context.Context) ([]byte, error) {
	if len(c.data) == 0 {
		return nil, session.ErrNotFound
	}
	return c.data, nil
}

func (c *captureSession) StoreSession(_ context.Context, data []byte) error {
	c.data = data
	return nil
}

// withAuth executa uma operação que precisa de um client MTProto e devolve a
// sessão capturada (para reusar o mesmo DC nas etapas seguintes).
func (s *Service) withAuth(ctx context.Context, sessionInit []byte, fn func(ctx context.Context, api *tg.Client, authClient *auth.Client) error) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	storage := &captureSession{data: sessionInit}
	client := telegram.NewClient(s.appID, s.appHash, telegram.Options{
		Logger:         log.Nop,
		SessionStorage: storage,
	})

	err := client.Run(ctx, func(ctx context.Context) error {
		authClient := auth.NewClient(client.API(), rand.Reader, s.appID, s.appHash)
		return fn(ctx, client.API(), authClient)
	})
	return storage.data, err
}

// extractUser extrai ID, username e primeiro nome da autorização.
func extractUser(authResult *tg.AuthAuthorization) (telegramID int64, username string, firstName string) {
	if authResult == nil {
		return 0, "", ""
	}
	userClass := authResult.User
	if userClass == nil {
		return 0, "", ""
	}
	user, ok := userClass.(*tg.User)
	if !ok || user == nil {
		return 0, "", ""
	}
	return user.ID, user.Username, user.FirstName
}

// SendCode inicia o fluxo enviando o código para o telefone.
func (s *Service) SendCode(ctx context.Context, userID int64, phoneNumber string) (*Status, error) {
	if !s.Configured() {
		return &Status{Step: StepError, Error: "Conexão MTProto indisponível. Configure MTPROTO_APP_ID e MTPROTO_APP_HASH."}, nil
	}
	phoneNumber = normalizePhone(phoneNumber)
	if len(phoneNumber) < 8 || len(phoneNumber) > 20 {
		return &Status{Step: StepError, Error: "Número de telefone inválido"}, nil
	}

	var phoneCodeHash string
	sessionData, err := s.withAuth(ctx, nil, func(ctx context.Context, api *tg.Client, authClient *auth.Client) error {
		sentCode, err := authClient.SendCode(ctx, phoneNumber, auth.SendCodeOptions{})
		if err != nil {
			return fmt.Errorf("send code: %w", err)
		}
		code, ok := sentCode.(*tg.AuthSentCode)
		if !ok {
			return fmt.Errorf("tipo de código inesperado: %T", sentCode)
		}
		phoneCodeHash = code.PhoneCodeHash
		return nil
	})
	if err != nil {
		s.log.Error("enviar código MTProto", zap.Int64("user_id", userID), zap.Error(err))
		return &Status{Step: StepError, Error: "Erro ao enviar código. Verifique as credenciais MTProto e o número."}, nil
	}

	state := &AuthState{UserID: userID, PhoneNumber: phoneNumber, PhoneCodeHash: phoneCodeHash}
	state.setSession(sessionData)
	if err := s.store.Save(ctx, state); err != nil {
		return &Status{Step: StepError, Error: "Erro interno ao salvar estado"}, nil
	}
	return &Status{Step: StepCode}, nil
}

// VerifyCode confirma o código recebido; se houver 2FA, passa para a senha.
func (s *Service) VerifyCode(ctx context.Context, userID int64, code string) (*Status, error) {
	if !s.Configured() {
		return &Status{Step: StepError, Error: "Conexão MTProto indisponível. Configure MTPROTO_APP_ID e MTPROTO_APP_HASH."}, nil
	}

	state, err := s.store.Load(ctx, userID)
	if err != nil {
		return &Status{Step: StepError, Error: "Sessão expirada. Inicie a conexão novamente."}, nil
	}

	var (
		tgUserID     int64
		username     string
		firstName    string
		needPassword bool
	)

	initData, _ := state.sessionBytes()
	sessionData, err := s.withAuth(ctx, initData, func(ctx context.Context, api *tg.Client, authClient *auth.Client) error {
		authResult, signInErr := authClient.SignIn(ctx, state.PhoneNumber, code, state.PhoneCodeHash)
		if signInErr != nil {
			if errors.Is(signInErr, auth.ErrPasswordAuthNeeded) {
				needPassword = true
				return nil
			}
			return signInErr
		}
		tgUserID, username, firstName = extractUser(authResult)
		return nil
	})
	if err != nil {
		s.log.Error("verificar código MTProto", zap.Int64("user_id", userID), zap.Error(err))
		return &Status{Step: StepError, Error: "Código inválido ou expirado"}, nil
	}

	if needPassword {
		state.HasPassword = true
		if err := s.store.Save(ctx, state); err != nil {
			s.log.Error("salvar estado 2FA", zap.Error(err))
		}
		return &Status{Step: StepPassword, HasPassword: true}, nil
	}

	if _, err := s.saver.SaveSession(ctx, accounts.ConnectedAccount{
		UserID:         userID,
		TelegramUserID: tgUserID,
		Username:       username,
		FirstName:      firstName,
	}, sessionData); err != nil {
		s.log.Error("salvar sessão MTProto", zap.Int64("user_id", userID), zap.Error(err))
		return &Status{Step: StepError, Error: "Erro ao salvar sessão"}, nil
	}

	_ = s.store.Delete(ctx, userID)
	return &Status{Step: StepDone}, nil
}

// VerifyPassword conclui o fluxo quando a conta tem 2FA.
func (s *Service) VerifyPassword(ctx context.Context, userID int64, password string) (*Status, error) {
	if !s.Configured() {
		return &Status{Step: StepError, Error: "Conexão MTProto indisponível. Configure MTPROTO_APP_ID e MTPROTO_APP_HASH."}, nil
	}

	state, err := s.store.Load(ctx, userID)
	if err != nil {
		return &Status{Step: StepError, Error: "Sessão expirada. Inicie a conexão novamente."}, nil
	}

	var (
		tgUserID  int64
		username  string
		firstName string
	)

	initData, _ := state.sessionBytes()
	sessionData, err := s.withAuth(ctx, initData, func(ctx context.Context, api *tg.Client, authClient *auth.Client) error {
		authResult, passErr := authClient.Password(ctx, password)
		if passErr != nil {
			return passErr
		}
		tgUserID, username, firstName = extractUser(authResult)
		return nil
	})
	if err != nil {
		s.log.Error("verificar senha MTProto", zap.Int64("user_id", userID), zap.Error(err))
		return &Status{Step: StepError, Error: "Senha inválida"}, nil
	}

	if _, err := s.saver.SaveSession(ctx, accounts.ConnectedAccount{
		UserID:         userID,
		TelegramUserID: tgUserID,
		Username:       username,
		FirstName:      firstName,
	}, sessionData); err != nil {
		s.log.Error("salvar sessão MTProto", zap.Int64("user_id", userID), zap.Error(err))
		return &Status{Step: StepError, Error: "Erro ao salvar sessão"}, nil
	}

	_ = s.store.Delete(ctx, userID)
	return &Status{Step: StepDone}, nil
}

// GetStatus informa em que etapa o usuário está.
func (s *Service) GetStatus(ctx context.Context, userID int64) (*Status, error) {
	if !s.Configured() {
		return &Status{Step: StepError, Error: "Conexão MTProto indisponível. Configure MTPROTO_APP_ID e MTPROTO_APP_HASH."}, nil
	}

	state, err := s.store.Load(ctx, userID)
	if err != nil {
		return &Status{Step: StepPhone}, nil
	}
	if state.HasPassword {
		return &Status{Step: StepPassword, HasPassword: true}, nil
	}
	return &Status{Step: StepCode}, nil
}

// normalizePhone remove espaços e parênteses mantendo o +.
func normalizePhone(raw string) string {
	out := make([]rune, 0, len(raw))
	for _, r := range raw {
		if r == '+' || (r >= '0' && r <= '9') {
			out = append(out, r)
		}
	}
	return string(out)
}
