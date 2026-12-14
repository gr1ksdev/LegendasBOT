package telegram

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/mymmrac/telego"
	"gorm.io/gorm"
)

// S1: comando admin só casa em chat privado.
func TestMatchAdminOrOwnerPrivateOnly(t *testing.T) {
	oldOwner := config.OwnerID
	config.OwnerID = 1001
	t.Cleanup(func() { config.OwnerID = oldOwner })

	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:loader-test-%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	db.Create(&models.User{UserId: 2002, FirstName: "Admin", IsAdmin: true})
	db.Create(&models.User{UserId: 3003, FirstName: "User"})

	deps := loaderDeps{UserService: services.NewUserService(repositories.NewUserRepository(db))}
	match := matchAdminOrOwnerTelego(deps)
	ctx := context.Background()

	update := func(fromID int64, chatType string) telego.Update {
		return telego.Update{Message: &telego.Message{
			From: &telego.User{ID: fromID},
			Chat: telego.Chat{ID: fromID, Type: chatType},
			Text: "/users",
		}}
	}

	if !match(ctx, update(1001, telego.ChatTypePrivate)) {
		t.Error("owner no privado deveria casar")
	}
	if !match(ctx, update(2002, telego.ChatTypePrivate)) {
		t.Error("admin no privado deveria casar")
	}
	if match(ctx, update(1001, telego.ChatTypeGroup)) {
		t.Error("owner em grupo NÃO deveria casar comando admin")
	}
	if match(ctx, update(2002, telego.ChatTypeSupergroup)) {
		t.Error("admin em supergrupo NÃO deveria casar comando admin")
	}
	if match(ctx, update(2002, telego.ChatTypeChannel)) {
		t.Error("admin em canal NÃO deveria casar comando admin")
	}
	if match(ctx, update(3003, telego.ChatTypePrivate)) {
		t.Error("usuário comum não deveria casar")
	}
	if match(ctx, telego.Update{}) {
		t.Error("update sem mensagem não deveria casar")
	}
}
