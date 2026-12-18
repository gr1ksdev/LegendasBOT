package migrations

import (
	"fmt"
	"strings"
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
	want := []string{"0001_baseline", "0002_hot_query_indexes", "0003_status_constraints", "0004_token_version_retention", "0005_drop_users_features", "0006_sanitize_json_columns", "0007_json_columns", "0008_enum_and_foreign_keys", "0009_json_defaults", "0010_user_profile", "0011_reaction_position_strip", "0012_admin_panel", "0013_admin_panel_constraints", "0014_autodelete_retry", "0015_daily_summary_trigram", "0017_alert_lease", "0018_queue_position_unique", "0019_broadcast_batch_enqueued_sentinel", "0020_broadcast_batches_counters", "0021_broadcast_outcomes_idempotent"}
	if fmt.Sprint(applied) != fmt.Sprint(want) {
		t.Fatalf("aplicadas = %v, quer %v", applied, want)
	}

	// Tabelas da baseline e índices da 0002 existem.
	for _, table := range []string{"users", "channels", "scheduled_posts", "auto_delete_posts", "schema_migrations",
		"broadcast_batches", "broadcast_job_outcomes", "admin_alert_configs", "admin_alert_states", "admin_backup_records"} {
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
	if count != 20 {
		t.Fatalf("schema_migrations = %d registros, quer 20", count)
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

	// 0011: canal com posição colidida (default 0, botões na
	// linha 0) tinha vote embaixo de tudo; canal com posição em
	// linha livre (1, botões em 0 e 2) já tinha a tira no meio.
	for _, ch := range []models.Channel{
		{ID: -201, OwnerID: 42, Reactions: "🔥", ReactionPosition: 0},
		{ID: -202, OwnerID: 42, Reactions: "🔥", ReactionPosition: 1},
		{ID: -203, OwnerID: 42, Reactions: "🔥", ReactionPosition: -3},
	} {
		ch := ch
		if err := db.Create(&ch).Error; err != nil {
			t.Fatalf("canal legado %d: %v", ch.ID, err)
		}
	}
	for _, b := range []models.Button{
		{ButtonID: "b1", NameButton: "A", ButtonURL: "https://a", PositionY: 0, OwnerChannelID: -201},
		{ButtonID: "b2", NameButton: "B", ButtonURL: "https://b", PositionY: 1, OwnerChannelID: -201},
		{ButtonID: "b3", NameButton: "C", ButtonURL: "https://c", PositionY: 0, OwnerChannelID: -202},
		{ButtonID: "b4", NameButton: "D", ButtonURL: "https://d", PositionY: 2, OwnerChannelID: -202},
	} {
		b := b
		if err := db.Create(&b).Error; err != nil {
			t.Fatalf("botão legado %s: %v", b.ButtonID, err)
		}
	}

	applied, err := Run(db)
	if err != nil {
		t.Fatalf("Run em banco pré-existente: %v", err)
	}
	if len(applied) != 20 {
		t.Fatalf("aplicadas = %v, quer baseline+0002..0021 (sem 0016)", applied)
	}

	for id, wantPos := range map[int64]int{-201: 2, -202: 1, -203: 0} {
		var ch models.Channel
		if err := db.First(&ch, id).Error; err != nil {
			t.Fatalf("canal %d: %v", id, err)
		}
		if ch.ReactionPosition != wantPos {
			t.Errorf("canal %d reaction_position = %d, quer %d (0011)", id, ch.ReactionPosition, wantPos)
		}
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

// Faxina de schema com dado sujo plantado: features com valor, JSON
// inválido/vazio, enum fora do padrão e órfão. Saneamento não pode
// perder dado válido nem quebrar a subida.
func TestSchemaCleanupDirtyData(t *testing.T) {
	db := openMemory(t)
	if err := db.AutoMigrate(&models.SchemaMigration{}); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(baselineModels()...); err != nil {
		t.Fatal(err)
	}
	// Coluna legada que o model atual não tem mais.
	if err := db.Exec("ALTER TABLE users ADD COLUMN features text DEFAULT '{}'").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO users (user_id, first_name, features) VALUES (1,'Ana','{\"premium\":true}'),(2,'Bob','{}'),(3,'Cid','')").Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	dirty := []string{
		"INSERT INTO scheduled_posts (id, owner_id, channel_id, post_data, schedule_days, schedule_type, next_run_at, status) VALUES ('s1',1,-1,'{quebrado','[1,3]','daily',datetime('now'),'pending')",
		"INSERT INTO scheduled_posts (id, owner_id, channel_id, post_data, schedule_days, schedule_type, next_run_at, status) VALUES ('s2',1,-1,'{\"ok\":1}','','daily',datetime('now'),'pending')",
		"INSERT INTO channel_events (id, channel_id, metadata, status, created_at) VALUES ('e1',-1,'nao-json','success',datetime('now'))",
		"INSERT INTO default_captions (caption_id, caption, entities, owner_channel_id) VALUES ('c1','leg','[invalido',-1)",
		"INSERT INTO separators (id, type, emoji_entities_json, owner_channel_id) VALUES ('sep1','custom_emoji','',-1)",
		"INSERT INTO server_configs (id, fixed_post_builder_payload) VALUES (1,'{payload quebrado')",
		"INSERT INTO custom_emojis (emoji_id, file_data, file_type) VALUES ('em1',x'00','.png')",
		"INSERT INTO auto_delete_posts (channel_id, message_id, delete_at, status) VALUES (-999,1,datetime('now'),'pending')",
	}
	_ = now
	for _, q := range dirty {
		if err := db.Exec(q).Error; err != nil {
			t.Fatalf("plantar dado sujo: %v (%s)", err, q)
		}
	}

	if _, err := Run(db); err != nil {
		t.Fatalf("Run com dado sujo: %v", err)
	}

	// 0005: coluna dropada, valor real arquivado, {} e '' fora do arquivo.
	if db.Migrator().HasColumn("users", "features") {
		t.Fatal("users.features não dropada")
	}
	var archived []struct {
		UserID   int64
		Features string
	}
	if err := db.Raw("SELECT user_id, features FROM legacy_backup_2026_12").Scan(&archived).Error; err != nil {
		t.Fatal(err)
	}
	if len(archived) != 1 || archived[0].UserID != 1 {
		t.Fatalf("arquivo legado = %+v, quer só o usuário 1", archived)
	}
	var users int64
	db.Raw("SELECT count(*) FROM users").Scan(&users)
	if users != 3 {
		t.Fatalf("usuários = %d, quer 3 (sem perda)", users)
	}

	// 0006: inválido/vazio saneado, válido intacto.
	checks := map[string]string{
		"SELECT post_data FROM scheduled_posts WHERE id='s1'":              "{}",
		"SELECT post_data FROM scheduled_posts WHERE id='s2'":              `{"ok":1}`,
		"SELECT schedule_days FROM scheduled_posts WHERE id='s1'":          "[1,3]",
		"SELECT schedule_days FROM scheduled_posts WHERE id='s2'":          "[]",
		"SELECT metadata FROM channel_events WHERE id='e1'":                "{}",
		"SELECT entities FROM default_captions WHERE caption_id='c1'":      "[]",
		"SELECT emoji_entities_json FROM separators WHERE id='sep1'":       "[]",
		"SELECT fixed_post_builder_payload FROM server_configs WHERE id=1": "{}",
	}
	for q, want := range checks {
		var got string
		if err := db.Raw(q).Scan(&got).Error; err != nil || got != want {
			t.Errorf("%s = %q err=%v, quer %q", q, got, err, want)
		}
	}

	// 0007: escrita nova com JSON inválido é barrada.
	if err := db.Exec("INSERT INTO channel_events (id, channel_id, metadata, status, created_at) VALUES ('e2',-1,'{x','success',datetime('now'))").Error; err == nil {
		t.Fatal("metadata inválida passou após 0007")
	}
	// 0008: file_type fora do enum barrado em escrita nova; legado .png fica.
	if err := db.Exec("INSERT INTO custom_emojis (emoji_id, file_data, file_type) VALUES ('em2',x'00','.gif')").Error; err == nil {
		t.Fatal("file_type inválido passou após 0008")
	}
	var legacyEmoji int64
	db.Raw("SELECT count(*) FROM custom_emojis WHERE emoji_id='em1'").Scan(&legacyEmoji)
	if legacyEmoji != 1 {
		t.Fatal("emoji legado sumiu")
	}
	// Órfão de auto_delete continua lá (FK condicional não apaga dado).
	var orphans int64
	db.Raw("SELECT count(*) FROM auto_delete_posts WHERE channel_id=-999").Scan(&orphans)
	if orphans != 1 {
		t.Fatal("órfão foi apagado")
	}
	// Idempotente.
	applied, err := Run(db)
	if err != nil || len(applied) != 0 {
		t.Fatalf("segunda Run = %v, %v", applied, err)
	}
}

// Regressão (produção 2026-12-18): POST /api/admin/notice com
// exclusão automática morria com 23514 porque a 0013 criou
// chk_broadcast_batches_enqueued como enqueued >= 0, mas o lote
// nasce com enqueued = -1 (sentinela "dispatch em andamento").
// A 0019 tem que trocar o piso para -1 no Postgres, e o lote com
// -1 tem que ser aceito.
func TestBroadcastBatchEnqueuedSentinelMigration(t *testing.T) {
	pending, err := load("postgres")
	if err != nil {
		t.Fatalf("load postgres: %v", err)
	}
	var sql0019 string
	for _, m := range pending {
		if m.id == "0019_broadcast_batch_enqueued_sentinel" {
			sql0019 = m.sql
		}
	}
	if sql0019 == "" {
		t.Fatal("migração 0019 não encontrada para postgres")
	}
	if !strings.Contains(sql0019, "DROP CONSTRAINT IF EXISTS chk_broadcast_batches_enqueued") {
		t.Errorf("0019 não remove o CHECK antigo:\n%s", sql0019)
	}
	if !strings.Contains(sql0019, "CHECK (enqueued >= -1)") {
		t.Errorf("0019 não recria o CHECK com piso -1:\n%s", sql0019)
	}

	db := openMemory(t)
	if _, err := Run(db); err != nil {
		t.Fatalf("Run: %v", err)
	}
	batch := &models.BroadcastBatch{
		ID: "lote-dispatch", ActorID: 999, Target: "channels",
		DeleteAfterMinutes: 60, Enqueued: -1,
	}
	if err := db.Create(batch).Error; err != nil {
		t.Fatalf("criar lote com enqueued=-1 (dispatch em andamento): %v", err)
	}
}

// ALTO3: lote legado pré-0020 (só exclusão automática, sem
// contadores) não fica running/dispatching eterno nem finished
// com pending fantasma: 0020+0021 fecham como histórico coerente.
func TestLegacyBroadcastBatchClosedBy0020(t *testing.T) {
	db := openMemory(t)
	// Schema pré-0020 mínimo + migrações até 0019 registradas:
	// Run aplica só 0020 e 0021.
	stmts := []string{
		`CREATE TABLE schema_migrations (id text PRIMARY KEY, applied_at datetime)`,
		`CREATE TABLE broadcast_batches (
			id text PRIMARY KEY, actor_id integer NOT NULL DEFAULT 0,
			target text NOT NULL DEFAULT '', delete_after_minutes integer NOT NULL DEFAULT 0,
			enqueued integer NOT NULL DEFAULT 0, auto_delete_recorded_at datetime,
			created_at datetime, updated_at datetime)`,
		`CREATE TABLE users (user_id integer PRIMARY KEY)`,
		`CREATE TABLE channels (id integer PRIMARY KEY)`,
		`CREATE TABLE admin_alert_configs (id integer PRIMARY KEY)`,
		`CREATE TABLE auto_delete_posts (
			id integer PRIMARY KEY AUTOINCREMENT, channel_id integer, message_id integer,
			broadcast_id text NOT NULL DEFAULT '', actor_id integer NOT NULL DEFAULT 0,
			status text, delete_at datetime, created_at datetime, updated_at datetime)`,
		`INSERT INTO broadcast_batches (id, actor_id, target, delete_after_minutes, enqueued, created_at, updated_at)
		 VALUES ('legado-1', 999, 'channels', 60, 50, '2026-12-01 10:00:00', '2026-12-01 11:00:00')`,
		`INSERT INTO broadcast_batches (id, actor_id, target, delete_after_minutes, enqueued, auto_delete_recorded_at, created_at, updated_at)
		 VALUES ('legado-2', 999, 'users', 30, 10, '2026-12-02 12:00:00', '2026-12-02 10:00:00', '2026-12-02 12:00:00')`,
		`INSERT INTO broadcast_batches (id, actor_id, target, delete_after_minutes, enqueued, created_at, updated_at)
		 VALUES ('legado-3', 999, 'users', 0, -1, '2026-12-03 10:00:00', '2026-12-03 10:00:00')`,
		// Duplicata histórica de auto-delete do mesmo lote/chat/msg.
		`INSERT INTO auto_delete_posts (channel_id, message_id, broadcast_id, status) VALUES (-1001, 7, 'legado-1', 'deleted')`,
		`INSERT INTO auto_delete_posts (channel_id, message_id, broadcast_id, status) VALUES (-1001, 7, 'legado-1', 'deleted')`,
	}
	for _, stmt := range stmts {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("seed legado: %v (%s)", err, stmt)
		}
	}
	all, err := load("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.SchemaMigration{ID: BaselineID, AppliedAt: time.Now().UTC()}).Error; err != nil {
		t.Fatal(err)
	}
	for _, m := range all {
		if m.version >= 20 {
			continue
		}
		if err := db.Create(&models.SchemaMigration{ID: m.id, AppliedAt: time.Now().UTC()}).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Migrações em Go (0016/0018) também já aplicadas no legado.
	for _, m := range goMigrations {
		if err := db.Create(&models.SchemaMigration{ID: m.id, AppliedAt: time.Now().UTC()}).Error; err != nil {
			t.Fatal(err)
		}
	}

	applied, err := Run(db)
	if err != nil {
		t.Fatalf("Run 0020+0021 em legado: %v", err)
	}
	if fmt.Sprint(applied) != fmt.Sprint([]string{"0020_broadcast_batches_counters", "0021_broadcast_outcomes_idempotent"}) {
		t.Fatalf("aplicadas = %v", applied)
	}
	for id, wantEnqueued := range map[string]int{"legado-1": 50, "legado-2": 10, "legado-3": 0} {
		var batch models.BroadcastBatch
		if err := db.Where("id = ?", id).First(&batch).Error; err != nil {
			t.Fatalf("lote %s: %v", id, err)
		}
		if batch.Status != "finished" || batch.FinishedAt == nil ||
			batch.Enqueued != wantEnqueued || batch.Total != wantEnqueued ||
			batch.Pending() != 0 {
			t.Fatalf("lote legado %s não fechou coerente: %+v pending=%d", id, batch, batch.Pending())
		}
	}
	var dupes int64
	db.Model(&models.AutoDeletePost{}).Where("broadcast_id = ?", "legado-1").Count(&dupes)
	if dupes != 1 {
		t.Fatalf("duplicatas de auto-delete = %d, quer 1 (índice único 0021)", dupes)
	}
	if !db.Migrator().HasTable("broadcast_job_outcomes") {
		t.Fatal("broadcast_job_outcomes não criada")
	}
}
