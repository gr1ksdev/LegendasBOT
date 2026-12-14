package telegram

import (
	"context"
	"testing"

	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/telegram/registry"
	"github.com/mymmrac/telego"
)

// TestHandlerRegistrationOrder trava a ordem de matching dos handlers
// do Telegram: é a ordem que o loader manual tinha antes do registro
// declarativo (Frente B4). Mudou a ordem de propósito? Atualize esta
// lista junto, sabendo que o primeiro predicate que casa vence.
func TestHandlerRegistrationOrder(t *testing.T) {
	dummy := func(context.Context, telego.Update) bool { return false }
	session := registry.SessionPredicates{
		AwaitingSeparator:      dummy,
		AwaitingTransferAccess: dummy,
		AwaitingCaption:        dummy,
		PostBuilder:            dummy,
	}
	regs, err := registry.ValidateSorted(handlerRegistrations(&container.AppContainer{}, session))
	if err != nil {
		t.Fatalf("registro inválido: %v", err)
	}

	want := []string{
		"event:channel-post",
		"event:add-channel-ask",
		"event:add-channel-update-info",
		"command:start",
		"command:cafe",
		"command:doacao",
		"command:help",
		"command:ouvidoria",
		"command:tutorial",
		"command:admin",
		"command:users",
		"command:channels",
		"command:user",
		"command:notice",
		"command:publi",
		"command:send",
		"command:allusers",
		"command:allchannels",
		"command:add",
		"command:remove",
		"command:transfer",
		"command:setadmin",
		"command:maintence",
		"command:backup",
		"command:checkbot",
		"command:getid",
		"command:info",
		"session:awaiting-separator",
		"session:awaiting-transfer-access",
		"session:awaiting-caption",
		"session:post-builder",
		"callback:start",
		"callback:check_subscription",
		"callback:profile-info",
		"callback:my-schedules",
		"callback:schedule-detail:",
		"callback:schedule-pause:",
		"callback:schedule-resume:",
		"callback:schedule-delete:",
		"callback:my-drafts",
		"callback:draft-detail:",
		"callback:draft-load:",
		"callback:draft-rename:",
		"callback:draft-delete:",
		"callback:profile-user-channels",
		"callback:config:",
		"callback:gc-info:",
		"callback:vote:",
		"callback:del",
		"callback:confirm-del:",
		"callback:about",
		"callback:accept-claim:",
		"callback:setcaption:",
		"callback:sptc",
		"callback:sptc-config",
		"callback:spex",
		"callback:paccess-info",
		"callback:transfer",
		"callback:help",
		"callback:add-yes:",
		"callback:add-not:",
		"callback:pb-",
		"inline:pb ",
		"inline:claim ",
		"chosen-inline-result",
	}
	if len(regs) != len(want) {
		t.Fatalf("registros = %d, quer %d", len(regs), len(want))
	}
	for i, r := range regs {
		if r.Name != want[i] {
			t.Errorf("posição %d = %s (Order %d), quer %s", i, r.Name, r.Order, want[i])
		}
	}

	// Escopos: grupo admin contíguo, /info no grupo separado logo
	// depois, ask-add no grupo addChannel.
	scopeOf := map[string]registry.Scope{}
	for _, r := range regs {
		scopeOf[r.Name] = r.Scope
	}
	if scopeOf["event:add-channel-ask"] != registry.ScopeAddChannel {
		t.Error("add-channel-ask fora do ScopeAddChannel")
	}
	if scopeOf["command:admin"] != registry.ScopeAdmin || scopeOf["command:getid"] != registry.ScopeAdmin {
		t.Error("comandos admin fora do ScopeAdmin")
	}
	if scopeOf["command:info"] != registry.ScopeAdminInfo {
		t.Error("/info fora do ScopeAdminInfo")
	}

}
