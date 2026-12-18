package container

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
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestNextDailyBackup(t *testing.T) {
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	now := time.Date(2026, 12, 17, 2, 0, 0, 0, loc)
	next := nextDailyBackup(now, "03:00", loc)
	if next.Day() != 17 || next.Hour() != 3 {
		t.Fatalf("next = %v, quer hoje 03:00", next)
	}
	now = time.Date(2026, 12, 17, 3, 0, 0, 0, loc)
	next = nextDailyBackup(now, "03:00", loc)
	if next.Day() != 18 {
		t.Fatalf("next = %v, quer amanhã", next)
	}
	if got := nextDailyBackup(now, "lixo", loc); got.Hour() != 3 {
		t.Fatalf("horário inválido deveria cair no default 03:00, veio %v", got)
	}
}

// Revalidação na execução: blacklist/desconexão/rebaixamento entre
// enqueue e envio descartam o job (inclusive replay).
func TestValidateBroadcastJobRevalidates(t *testing.T) {
	dsn := fmt.Sprintf("file:broadcast-revalidate-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.User{}, &models.Channel{}); err != nil {
		t.Fatal(err)
	}
	users := []models.User{
		{UserId: 1, FirstName: "Owner"},
		{UserId: 2, FirstName: "Admin", IsAdmin: true},
		{UserId: 3, FirstName: "Bloqueado", IsBlacklisted: true},
		{UserId: 4, FirstName: "Comum"},
		{UserId: 5, FirstName: "DonoCanal"},
		{UserId: 6, FirstName: "DonoBloqueado", IsBlacklisted: true},
	}
	if err := db.Create(&users).Error; err != nil {
		t.Fatal(err)
	}
	channels := []models.Channel{
		{ID: -1001, Title: "Ok", OwnerID: 5},
		{ID: -1002, Title: "Bloqueado", OwnerID: 6},
	}
	if err := db.Create(&channels).Error; err != nil {
		t.Fatal(err)
	}
	oldOwner := config.OwnerID
	config.OwnerID = 1
	defer func() { config.OwnerID = oldOwner }()

	userRepo := repositories.NewUserRepository(db)
	c := &AppContainer{
		UserService:    services.NewUserService(userRepo),
		ChannelService: services.NewChannelService(repositories.NewChannelRepository(db), userRepo, nil, nil, nil),
	}
	ctx := context.Background()
	cases := []struct {
		name string
		job  BroadcastJob
		want bool
	}{
		{"usuário ok", BroadcastJob{ChatID: 4, ActorID: 2}, true},
		{"usuário blacklistado", BroadcastJob{ChatID: 3, ActorID: 2}, false},
		{"usuário não registrado", BroadcastJob{ChatID: 999, ActorID: 2}, false},
		{"canal ok", BroadcastJob{ChatID: -1001, ActorID: 2}, true},
		{"canal de dono blacklistado", BroadcastJob{ChatID: -1002, ActorID: 2}, false},
		{"canal desconectado", BroadcastJob{ChatID: -1999, ActorID: 2}, false},
		{"ator rebaixado", BroadcastJob{ChatID: 4, ActorID: 4}, false},
		{"ator owner", BroadcastJob{ChatID: 4, ActorID: 1}, true},
		{"legado sem ator", BroadcastJob{ChatID: 4}, true},
	}
	for _, tc := range cases {
		reason, err := c.validateBroadcastJob(ctx, tc.job)
		if err != nil {
			t.Fatalf("%s: erro %v", tc.name, err)
		}
		if ok := reason == ""; ok != tc.want {
			t.Errorf("%s: ok=%v (motivo %q), quer %v", tc.name, ok, reason, tc.want)
		}
	}
}

// Erro transitório de banco na revalidação NÃO descarta o job:
// volta como erro para a fila tentar de novo.
func TestValidateBroadcastJobTransientErrorRetries(t *testing.T) {
	dsn := fmt.Sprintf("file:broadcast-transient-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.User{}, &models.Channel{}); err != nil {
		t.Fatal(err)
	}
	userRepo := repositories.NewUserRepository(db)
	c := &AppContainer{
		UserService:    services.NewUserService(userRepo),
		ChannelService: services.NewChannelService(repositories.NewChannelRepository(db), userRepo, nil, nil, nil),
	}
	// Banco fechado = falha transitória de infraestrutura.
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	reason, err := c.validateBroadcastJob(context.Background(), BroadcastJob{ChatID: 4, ActorID: 2})
	if reason != "" || err == nil {
		t.Fatalf("erro transitório deveria voltar como erro (retry), motivo=%q err=%v", reason, err)
	}
	if services.IsNotFound(err) {
		t.Fatalf("erro de banco não pode virar not-found: %v", err)
	}
}
