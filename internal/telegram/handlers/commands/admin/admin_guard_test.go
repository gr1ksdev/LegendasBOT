package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"gorm.io/gorm"
)

const (
	tgOwnerID = int64(1001)
	tgAdminID = int64(2002)
	tgUserID  = int64(3003)
)

// fakeBotAPI captura as chamadas do Bot API e responde o mínimo que
// o telego espera (sendMessage/getMe). getMeFail simula erro no GetMe.
type fakeBotAPI struct {
	mu        sync.Mutex
	sent      []string // textos de sendMessage
	getMeFail bool
}

func (f *fakeBotAPI) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			if f.getMeFail {
				w.WriteHeader(http.StatusInternalServerError)
				fmt.Fprint(w, `{"ok":false,"error_code":500,"description":"boom"}`)
				return
			}
			fmt.Fprint(w, `{"ok":true,"result":{"id":999,"is_bot":true,"first_name":"Bot","username":"TestBot"}}`)
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			var params struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(body, &params)
			f.mu.Lock()
			f.sent = append(f.sent, params.Text)
			f.mu.Unlock()
			fmt.Fprint(w, `{"ok":true,"result":{"message_id":1,"date":1,"chat":{"id":1,"type":"private"}}}`)
		default:
			fmt.Fprint(w, `{"ok":true,"result":true}`)
		}
	})
}

func (f *fakeBotAPI) sentTexts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

func (f *fakeBotAPI) waitSent(t *testing.T, substr string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, text := range f.sentTexts() {
			if strings.Contains(text, substr) {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("nenhuma mensagem contendo %q; enviadas: %v", substr, f.sentTexts())
}

type fakeEnqueuer struct {
	mu   sync.Mutex
	jobs []container.BroadcastJob
}

func (f *fakeEnqueuer) Enqueue(_ context.Context, job container.BroadcastJob) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobs = append(f.jobs, job)
	return nil
}

func (f *fakeEnqueuer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.jobs)
}

type adminTgEnv struct {
	deps     Deps
	db       *gorm.DB
	api      *fakeBotAPI
	enqueuer *fakeEnqueuer
	updates  chan telego.Update
}

func setupAdminTg(t *testing.T) *adminTgEnv {
	t.Helper()
	oldOwner := config.OwnerID
	config.OwnerID = tgOwnerID
	t.Cleanup(func() { config.OwnerID = oldOwner })

	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:admin-tg-%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Channel{}, &models.ChannelEvent{}, &models.ServerConfig{}, &models.BroadcastBatch{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, u := range []models.User{
		{UserId: tgOwnerID, FirstName: "Owner"},
		{UserId: tgAdminID, FirstName: "Admin", IsAdmin: true},
		{UserId: tgUserID, FirstName: "User"},
	} {
		if err := db.Create(&u).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if err := db.Create(&models.Channel{ID: -100999, Title: "Canal", OwnerID: tgUserID}).Error; err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	if err := db.Create(&models.ServerConfig{ID: 1}).Error; err != nil {
		t.Fatalf("seed config: %v", err)
	}

	api := &fakeBotAPI{}
	srv := httptest.NewServer(api.handler())
	t.Cleanup(srv.Close)
	bot, err := telego.NewBot("123456789:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		telego.WithAPIServer(srv.URL), telego.WithDiscardLogger())
	if err != nil {
		t.Fatalf("bot: %v", err)
	}

	enqueuer := &fakeEnqueuer{}
	userRepo := repositories.NewUserRepository(db)
	deps := Deps{
		UserService:         services.NewUserService(userRepo),
		ChannelService:      services.NewChannelService(repositories.NewChannelRepository(db), userRepo, repositories.NewSeparatorRepository(db), nil, nil),
		ServerService:       services.NewServerService(repositories.NewServerConfigRepository(db)),
		BroadcastQueue:      enqueuer,
		ChannelEventService: services.NewChannelEventService(repositories.NewChannelEventRepository(db)),
		AdminPanelService:   services.NewAdminPanelService(repositories.NewAdminPanelRepository(db), nil, nil),
	}

	updates := make(chan telego.Update, 16)
	bh, err := telegohandler.NewBotHandler(bot, updates)
	if err != nil {
		t.Fatalf("bot handler: %v", err)
	}
	bh.Handle(GetBackUpHandlerTelego(deps), telegohandler.CommandEqual("backup"))
	bh.Handle(SetAdminHandlerTelego(deps), telegohandler.CommandEqual("setadmin"))
	bh.Handle(ToggleMaintenceHandlerTelego(deps), telegohandler.CommandEqual("maintence"))
	bh.Handle(NoticeCommandHandlerTelego(deps), telegohandler.CommandEqual("notice"))
	bh.Handle(NoticeChannelsHandlerTelego(deps), telegohandler.CommandEqual("publi"))
	bh.Handle(NoticeUsersReplyHandlerTelego(deps), telegohandler.CommandEqual("allusers"))
	bh.Handle(NoticeChannelsReplyHandlerTelego(deps), telegohandler.CommandEqual("allchannels"))
	go func() { _ = bh.Start() }()
	t.Cleanup(func() { _ = bh.Stop() })

	return &adminTgEnv{deps: deps, db: db, api: api, enqueuer: enqueuer, updates: updates}
}

func (e *adminTgEnv) send(fromID int64, text string) {
	e.updates <- telego.Update{Message: &telego.Message{
		MessageID: 10,
		From:      &telego.User{ID: fromID, FirstName: "X"},
		Chat:      telego.Chat{ID: fromID, Type: telego.ChatTypePrivate},
		Text:      text,
	}}
}

func (e *adminTgEnv) sendReply(fromID int64, text, replyText string) {
	e.updates <- telego.Update{Message: &telego.Message{
		MessageID:      10,
		From:           &telego.User{ID: fromID, FirstName: "X"},
		Chat:           telego.Chat{ID: fromID, Type: telego.ChatTypePrivate},
		Text:           text,
		ReplyToMessage: &telego.Message{MessageID: 9, Text: replyText},
	}}
}

func (e *adminTgEnv) user(t *testing.T, id int64) models.User {
	t.Helper()
	var u models.User
	if err := e.db.Where("user_id = ?", id).First(&u).Error; err != nil {
		t.Fatalf("usuário %d: %v", id, err)
	}
	return u
}

// S1: /backup, /setadmin e /maintence são owner-only no Telegram.
func TestTelegramOwnerOnlyCommands(t *testing.T) {
	env := setupAdminTg(t)

	env.send(tgAdminID, "/backup")
	env.api.waitSent(t, "Apenas o dono do bot")

	env.send(tgAdminID, fmt.Sprintf("/setadmin %d", tgUserID))
	// Segunda negativa (waitSent acha a primeira; espera contar 2).
	deadline := time.Now().Add(3 * time.Second)
	for len(env.api.sentTexts()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if env.user(t, tgUserID).IsAdmin {
		t.Fatal("admin comum promoveu usuário via /setadmin")
	}

	env.send(tgAdminID, "/maintence")
	deadline = time.Now().Add(3 * time.Second)
	for len(env.api.sentTexts()) < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	var cfg models.ServerConfig
	if err := env.db.First(&cfg).Error; err != nil {
		t.Fatal(err)
	}
	if cfg.Maintence {
		t.Fatal("admin comum ativou manutenção")
	}
}

// S1: guardas de alvo do /setadmin (owner e si mesmo) + caminho feliz auditado.
func TestTelegramSetAdminGuards(t *testing.T) {
	env := setupAdminTg(t)

	env.send(tgOwnerID, fmt.Sprintf("/setadmin %d", tgOwnerID))
	env.api.waitSent(t, "não pode ser alterado")

	env.send(tgOwnerID, fmt.Sprintf("/setadmin %d", tgUserID))
	env.api.waitSent(t, "agora é administrador")
	if !env.user(t, tgUserID).IsAdmin {
		t.Fatal("owner não conseguiu promover terceiro")
	}

	var events []models.ChannelEvent
	env.db.Where("source = ? AND event_type = ?", services.ChannelEventSourceAdminAudit, "toggle_admin").Find(&events)
	if len(events) < 2 {
		t.Fatalf("auditoria toggle_admin = %d eventos, esperado >= 2 (negada + sucesso)", len(events))
	}
}

// B1: broadcast do Telegram enfileira na fila durável e responde a
// contagem, sem enviar direto aos destinatários.
func TestTelegramBroadcastEnqueues(t *testing.T) {
	env := setupAdminTg(t)

	env.send(tgAdminID, "/notice\nAviso importante")
	env.api.waitSent(t, "enfileirado para <b>3</b> usuários")
	if got := env.enqueuer.count(); got != 3 {
		t.Fatalf("jobs enfileirados = %d, esperado 3", got)
	}
	for _, text := range env.api.sentTexts() {
		if text == "Aviso importante" {
			t.Fatal("broadcast foi enviado direto, fora da fila")
		}
	}

	waitJobs := func(want int) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for env.enqueuer.count() < want && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got := env.enqueuer.count(); got != want {
			t.Fatalf("jobs enfileirados = %d, esperado %d", got, want)
		}
	}

	env.sendReply(tgAdminID, "/allusers", "Oi pessoal")
	waitJobs(6)

	env.sendReply(tgAdminID, "/allchannels", "Oi canais")
	waitJobs(7)
	env.api.waitSent(t, "enfileirado para <b>1</b> canais")

	env.send(tgAdminID, "/publi")
	waitJobs(8)
}

// B7: /publi com GetMe falhando não panica e avisa o admin.
func TestTelegramPubliGetMeFailure(t *testing.T) {
	env := setupAdminTg(t)
	env.api.getMeFail = true

	env.send(tgAdminID, "/publi")
	env.api.waitSent(t, "Não foi possível buscar os dados do bot")
	if got := env.enqueuer.count(); got != 0 {
		t.Fatalf("jobs = %d, esperado 0", got)
	}
}

// B7: commandArgs tolera /comando@Bot e texto curto.
func TestCommandArgs(t *testing.T) {
	cases := []struct{ text, cmd, want string }{
		{"/user 123", "user", "123"},
		{"/user@TestBot 123", "user", "123"},
		{"/user@TestBot", "user", ""},
		{"/user", "user", ""},
		{"/info -100999", "info", "-100999"},
		{"/remove@TestBot -100999", "remove", "-100999"},
	}
	for _, tc := range cases {
		if got := commandArgs(tc.text, tc.cmd); got != tc.want {
			t.Errorf("commandArgs(%q, %q) = %q, esperado %q", tc.text, tc.cmd, got, tc.want)
		}
	}
}
