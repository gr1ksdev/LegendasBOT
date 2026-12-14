package migrations

import (
	"fmt"
	"testing"
	"testing/fstest"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var dbCounter int

func openMemory(t *testing.T) *gorm.DB {
	t.Helper()
	dbCounter++
	dsn := fmt.Sprintf("file:migrations-test-%d?mode=memory&cache=shared", dbCounter)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("abrir sqlite memória: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	return db
}

func TestRunFreshDatabase(t *testing.T) {
	db := openMemory(t)

	applied, err := Run(db)
	if err != nil {
		t.Fatalf("Run em banco novo: %v", err)
	}
	want := []string{"0001_baseline", "0002_hot_query_indexes", "0003_status_constraints", "0004_token_version_retention"}
	if fmt.Sprint(applied) != fmt.Sprint(want) {
		t.Fatalf("aplicadas = %v, quer %v", applied, want)
	}

	// Tabelas da baseline e índices da 0002 existem.
	for _, table := range []string{"users", "channels", "scheduled_posts", "auto_delete_posts", "schema_migrations"} {
		if !db.Migrator().HasTable(table) {
			t.Errorf("tabela %s não criada", table)
		}
	}
	var indexes []string
	if err := db.Raw("SELECT name FROM sqlite_master WHERE type='index'").Scan(&indexes).Error; err != nil {
		t.Fatalf("listar índices: %v", err)
	}
	have := map[string]bool{}
	for _, idx := range indexes {
		have[idx] = true
	}
	for _, idx := range []string{
		"idx_channels_owner_updated", "idx_buttons_channel_pos",
		"idx_custom_captions_channel", "idx_custom_caption_buttons_pos",
		"idx_scheduled_due", "idx_scheduled_owner_status_next",
		"idx_autodel_due_status",
	} {
		if !have[idx] {
			t.Errorf("índice %s não criado", idx)
		}
	}
}

func TestRunIdempotent(t *testing.T) {
	db := openMemory(t)
	if _, err := Run(db); err != nil {
		t.Fatalf("primeira Run: %v", err)
	}
	applied, err := Run(db)
	if err != nil {
		t.Fatalf("segunda Run: %v", err)
	}
	if len(applied) != 0 {
		t.Fatalf("segunda Run reaplicou %v, quer nada", applied)
	}
	var count int64
	if err := db.Model(&models.SchemaMigration{}).Count(&count).Error; err != nil {
		t.Fatalf("contar schema_migrations: %v", err)
	}
	if count != 4 {
		t.Fatalf("schema_migrations = %d registros, quer 4", count)
	}
}

// Banco pré-existente: schema criado pelo AutoMigrate antigo, com dado
// legado (inclusive status fora do enum) e registros das migrações
// manuais legadas. Run não pode quebrar, apagar nem reaplicar baseline
// por cima do dado.
func TestRunPreExistingDatabase(t *testing.T) {
	db := openMemory(t)

	if err := db.AutoMigrate(&models.SchemaMigration{}); err != nil {
		t.Fatalf("schema_migrations legado: %v", err)
	}
	legacy := models.SchemaMigration{ID: "2026_01_01_drop_legacy_idx_vote_user", AppliedAt: time.Now().UTC()}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatalf("registro legado: %v", err)
	}
	if err := db.AutoMigrate(baselineModels()...); err != nil {
		t.Fatalf("automigrate legado: %v", err)
	}
	// Dado legado, inclusive status que a 0003 passaria a barrar.
	if err := db.Create(&models.User{UserId: 42, FirstName: "Legado"}).Error; err != nil {
		t.Fatalf("usuário legado: %v", err)
	}
	legacyPost := &models.ScheduledPost{
		ID: "legacy-1", OwnerID: 42, ChannelID: -100, ScheduleType: "once",
		NextRunAt: time.Now(), Status: "status_antigo",
	}
	if err := db.Create(legacyPost).Error; err != nil {
		t.Fatalf("post legado: %v", err)
	}

	applied, err := Run(db)
	if err != nil {
		t.Fatalf("Run em banco pré-existente: %v", err)
	}
	if len(applied) != 4 {
		t.Fatalf("aplicadas = %v, quer baseline+0002+0003+0004", applied)
	}

	var user models.User
	if err := db.First(&user, 42).Error; err != nil || user.FirstName != "Legado" {
		t.Fatalf("dado legado sumiu: %+v err=%v", user, err)
	}
	// 0004: token_version entra com default 1 (casa com o `tv` dos
	// tokens já emitidos) mesmo para usuário pré-existente.
	if user.TokenVersion != 1 {
		t.Fatalf("token_version do legado = %d, quer 1", user.TokenVersion)
	}
	if !db.Migrator().HasColumn(&models.CustomEmoji{}, "last_accessed_at") {
		t.Fatal("custom_emojis.last_accessed_at não criada pela 0004")
	}
	var post models.ScheduledPost
	if err := db.First(&post, "id = ?", "legacy-1").Error; err != nil || post.Status != "status_antigo" {
		t.Fatalf("post legado alterado: %+v err=%v", post, err)
	}

	// Reaplicação: nada de novo, dado intacto.
	applied, err = Run(db)
	if err != nil || len(applied) != 0 {
		t.Fatalf("segunda Run = %v, %v; quer vazio sem erro", applied, err)
	}
}

func TestStatusConstraintsEnforced(t *testing.T) {
	db := openMemory(t)
	if _, err := Run(db); err != nil {
		t.Fatalf("Run: %v", err)
	}

	valid := &models.ScheduledPost{
		ID: "ok-1", OwnerID: 1, ChannelID: -1, ScheduleType: "daily",
		NextRunAt: time.Now(), Status: "pending",
	}
	if err := db.Create(valid).Error; err != nil {
		t.Fatalf("insert válido barrado: %v", err)
	}

	invalid := &models.ScheduledPost{
		ID: "bad-1", OwnerID: 1, ChannelID: -1, ScheduleType: "daily",
		NextRunAt: time.Now(), Status: "inventado",
	}
	if err := db.Create(invalid).Error; err == nil {
		t.Fatal("insert com status inválido passou")
	}

	if err := db.Model(&models.ScheduledPost{}).Where("id = ?", "ok-1").
		Update("status", "inventado").Error; err == nil {
		t.Fatal("update com status inválido passou")
	}
	if err := db.Model(&models.ScheduledPost{}).Where("id = ?", "ok-1").
		Update("status", "paused").Error; err != nil {
		t.Fatalf("update válido barrado: %v", err)
	}

	badAutoDelete := &models.AutoDeletePost{
		ChannelID: -1, MessageID: 7, DeleteAt: time.Now(), Status: "sumiu",
	}
	if err := db.Create(badAutoDelete).Error; err == nil {
		t.Fatal("auto_delete com status inválido passou")
	}

	// Enum legado tolerado: schedule_type vazio continua aceito.
	legacyEmpty := &models.ScheduledPost{
		ID: "ok-2", OwnerID: 1, ChannelID: -1, ScheduleType: "",
		NextRunAt: time.Now(), Status: "pending",
	}
	if err := db.Create(legacyEmpty).Error; err != nil {
		t.Fatalf("schedule_type vazio (legado) barrado: %v", err)
	}
}

func TestLoadDialectVariants(t *testing.T) {
	fsys := fstest.MapFS{
		"0002_a.sql":          {Data: []byte("SELECT 1;")},
		"0003_b.sqlite.sql":   {Data: []byte("SELECT 2;")},
		"0003_b.postgres.sql": {Data: []byte("SELECT 3;")},
	}
	got, err := loadFrom(fsys, "postgres")
	if err != nil {
		t.Fatalf("loadFrom postgres: %v", err)
	}
	if len(got) != 2 || got[0].id != "0002_a" || got[1].sql != "SELECT 3;" {
		t.Fatalf("loadFrom postgres = %+v", got)
	}

	bad := []fstest.MapFS{
		{"x.sql": {Data: []byte("SELECT 1;")}},
		{"0001_base.sql": {Data: []byte("SELECT 1;")}},
		{"0002_a.sqlite.sql": {Data: []byte("SELECT 1;")}}, // falta postgres
		{"0002_a.sql": {Data: []byte("SELECT 1;")}, "0002_b.sql": {Data: []byte("SELECT 2;")}},
	}
	for i, fsys := range bad {
		if _, err := loadFrom(fsys, "postgres"); err == nil {
			t.Errorf("caso %d: esperava erro de load", i)
		}
	}
}

func TestSplitStatements(t *testing.T) {
	sql := `
-- comentário com ; dentro
CREATE INDEX idx ON t (a);
INSERT INTO t VALUES ('a;b', 'c''d');
DO $$ BEGIN RAISE NOTICE 'x;y'; END $$;
CREATE TRIGGER trg BEFORE INSERT ON t WHEN NEW.a IS NULL
BEGIN
    SELECT RAISE(ABORT, 'não; pode');
END;
SELECT 1;
`
	stmts := splitStatements(sql)
	if len(stmts) != 5 {
		t.Fatalf("statements = %d, quer 5: %q", len(stmts), stmts)
	}
}
