// Package migrations aplica as migrações versionadas do banco.
//
// Como funciona:
//
//   - 0001_baseline é a ÚNICA migração em Go: ela roda o AutoMigrate do
//     GORM sobre a lista congelada de models (baselineModels), que define
//     o schema atual. Banco existente (produção/dev) só registra a
//     baseline na primeira subida com este código — o AutoMigrate é
//     idempotente e já rodava a cada boot antes desta mudança. Nas
//     subidas seguintes a baseline NÃO roda de novo: mudança de schema
//     daqui pra frente é só por migração SQL revisada, nunca editando
//     model e esperando o AutoMigrate criar coluna em produção.
//   - 0002 em diante são arquivos SQL numerados embutidos (go:embed),
//     aplicados em ordem crescente, cada um numa transação junto com o
//     registro em schema_migrations. Arquivo genérico
//     (NNNN_nome.sql) vale para os dois dialetos; quando o SQL diverge,
//     usa-se o par NNNN_nome.sqlite.sql / NNNN_nome.postgres.sql.
//   - Migração já registrada nunca reaplica. Não edite migração já
//     aplicada em algum banco: crie a próxima numerada.
//   - Passos que precisam de lógica (condicional por schema existente,
//     saneamento com contagem em log) são migrações em Go registradas
//     em goMigrations (schema_cleanup.go), numeradas na mesma sequência
//     e aplicadas na mesma transação+registro das SQL.
//
// Sem dependência nova: só embed + GORM, que já estavam no projeto.
package migrations

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
)

//go:embed *.sql
var sqlFiles embed.FS

// BaselineID é o registro da migração 0001 (schema atual via AutoMigrate).
const BaselineID = "0001_baseline"

// baselineModels é a lista CONGELADA de models do schema atual.
// Não adicione model novo aqui esperando criação automática em banco
// que já registrou a baseline: tabela/coluna nova entra por migração
// SQL numerada (e o model correspondente no código).
func baselineModels() []any {
	return []any{
		&models.User{},
		&models.ServerConfig{},
		&models.Channel{},
		&models.ChannelEvent{},
		&models.DefaultCaption{},
		&models.MessagePermission{},
		&models.ButtonsPermission{},
		&models.Button{},
		&models.Separator{},
		&models.CustomCaption{},
		&models.CustomCaptionButton{},
		&models.Vote{},
		&models.CustomEmoji{},
		&models.UserEmojiAccess{},
		&models.ScheduledPost{},
		&models.AutoDeletePost{},
		&models.UserPostTemplate{},
		&models.UserCaptionTemplate{},
		&models.UserCaptionTemplateButton{},
	}
}

// migration é uma migração SQL numerada já resolvida para um dialeto.
type migration struct {
	version int
	id      string // ex.: "0002_hot_query_indexes"
	sql     string
	run     func(tx *gorm.DB) error // migração em Go (sql vazio)
}

// goMigrations são os passos numerados implementados em Go.
var goMigrations []migration

var filePattern = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)(?:\.(sqlite|postgres))?\.sql$`)

// load lê os arquivos embutidos e resolve a variante do dialeto
// ("sqlite" ou "postgres", nomes do GORM). Erros de nomenclatura,
// duplicidade ou variante faltando são fatais na subida: melhor não
// subir do que aplicar schema pela metade.
func load(dialect string) ([]migration, error) {
	return loadFrom(sqlFiles, dialect)
}

func loadFrom(fsys fs.FS, dialect string) ([]migration, error) {
	if dialect != "sqlite" && dialect != "postgres" {
		return nil, fmt.Errorf("dialeto não suportado: %q", dialect)
	}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("ler migrações embutidas: %w", err)
	}

	type variants struct {
		name     string
		generic  string
		byDialet map[string]string
	}
	byVersion := map[int]*variants{}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		m := filePattern.FindStringSubmatch(entry.Name())
		if m == nil {
			return nil, fmt.Errorf("arquivo de migração fora do padrão NNNN_nome[.dialeto].sql: %s", entry.Name())
		}
		version, _ := strconv.Atoi(m[1])
		if version <= 1 {
			return nil, fmt.Errorf("versão %04d reservada para a baseline em Go: %s", version, entry.Name())
		}
		content, err := fs.ReadFile(fsys, entry.Name())
		if err != nil {
			return nil, fmt.Errorf("ler migração %s: %w", entry.Name(), err)
		}
		v := byVersion[version]
		if v == nil {
			v = &variants{name: m[2], byDialet: map[string]string{}}
			byVersion[version] = v
		}
		if v.name != m[2] {
			return nil, fmt.Errorf("migração %04d com nomes divergentes: %q e %q", version, v.name, m[2])
		}
		if m[3] == "" {
			if v.generic != "" {
				return nil, fmt.Errorf("migração %04d genérica duplicada", version)
			}
			v.generic = string(content)
		} else {
			if _, dup := v.byDialet[m[3]]; dup {
				return nil, fmt.Errorf("migração %04d duplicada para %s", version, m[3])
			}
			v.byDialet[m[3]] = string(content)
		}
	}

	versions := make([]int, 0, len(byVersion))
	for version := range byVersion {
		versions = append(versions, version)
	}
	sort.Ints(versions)

	migrations := make([]migration, 0, len(versions))
	for _, version := range versions {
		v := byVersion[version]
		sql := v.generic
		if sql == "" {
			sql = v.byDialet[dialect]
		}
		if sql == "" {
			return nil, fmt.Errorf("migração %04d_%s sem variante para %s", version, v.name, dialect)
		}
		if len(v.byDialet) > 0 && v.generic != "" {
			return nil, fmt.Errorf("migração %04d_%s mistura arquivo genérico e por dialeto", version, v.name)
		}
		migrations = append(migrations, migration{
			version: version,
			id:      fmt.Sprintf("%04d_%s", version, v.name),
			sql:     sql,
		})
	}
	return migrations, nil
}

// runMu serializa Run dentro do processo; entre instâncias, o
// Postgres usa advisory lock de sessão (abaixo). SQLite é
// single-instance por desenho (arquivo local).
var runMu sync.Mutex

// migrationLockKey é a chave do pg_advisory_lock das migrações.
const migrationLockKey = 727272

// acquireMigrationLock trava a aplicação de migrações entre
// instâncias subindo juntas (antes as duas liam "não aplicada" e
// aplicavam a mesma migração, uma morrendo no meio do boot).
// Postgres: advisory lock numa conexão dedicada, com espera de até
// 2min. Outros dialetos: só o mutex do processo.
func acquireMigrationLock(db *gorm.DB) (release func(), err error) {
	runMu.Lock()
	if db.Dialector.Name() != "postgres" {
		return runMu.Unlock, nil
	}
	sqlDB, err := db.DB()
	if err != nil {
		runMu.Unlock()
		return nil, fmt.Errorf("lock de migração: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		runMu.Unlock()
		return nil, fmt.Errorf("lock de migração (conexão): %w", err)
	}
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		_ = conn.Close()
		runMu.Unlock()
		return nil, fmt.Errorf("lock de migração (advisory): %w", err)
	}
	return func() {
		unlockCtx, cancelUnlock := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelUnlock()
		_, _ = conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock($1)", migrationLockKey)
		_ = conn.Close()
		runMu.Unlock()
	}, nil
}

// Run garante schema_migrations, aplica a baseline se ainda não
// registrada e depois as migrações SQL pendentes, em ordem.
// Retorna os IDs aplicados nesta chamada (vazio = banco já atualizado).
func Run(db *gorm.DB) ([]string, error) {
	release, err := acquireMigrationLock(db)
	if err != nil {
		return nil, err
	}
	defer release()
	return runLocked(db)
}

func runLocked(db *gorm.DB) ([]string, error) {
	if err := db.AutoMigrate(&models.SchemaMigration{}); err != nil {
		return nil, fmt.Errorf("auto-migrate schema_migrations: %w", err)
	}

	applied, err := appliedIDs(db)
	if err != nil {
		return nil, err
	}

	var done []string
	if !applied[BaselineID] {
		// Baseline: AutoMigrate congelado. Em banco existente ele é
		// no-op (schema já é esse); em banco novo cria tudo.
		if err := db.AutoMigrate(baselineModels()...); err != nil {
			return done, fmt.Errorf("aplicar baseline: %w", err)
		}
		if err := record(db, BaselineID); err != nil {
			return done, err
		}
		done = append(done, BaselineID)
	}

	pending, err := load(db.Dialector.Name())
	if err != nil {
		return done, err
	}
	pending = append(pending, goMigrations...)
	sort.Slice(pending, func(i, j int) bool { return pending[i].version < pending[j].version })
	for i := 1; i < len(pending); i++ {
		if pending[i].version == pending[i-1].version {
			return done, fmt.Errorf("versão de migração duplicada: %04d", pending[i].version)
		}
	}
	for _, m := range pending {
		if applied[m.id] {
			continue
		}
		if err := apply(db, m); err != nil {
			return done, err
		}
		done = append(done, m.id)
	}
	return done, nil
}

func appliedIDs(db *gorm.DB) (map[string]bool, error) {
	var ids []string
	if err := db.Model(&models.SchemaMigration{}).Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("listar migrações aplicadas: %w", err)
	}
	applied := make(map[string]bool, len(ids))
	for _, id := range ids {
		applied[id] = true
	}
	return applied, nil
}

func record(db *gorm.DB, id string) error {
	rec := models.SchemaMigration{ID: id, AppliedAt: time.Now().UTC()}
	if err := db.Create(&rec).Error; err != nil {
		return fmt.Errorf("registrar migração %s: %w", id, err)
	}
	return nil
}

// apply executa os statements da migração e o registro na mesma
// transação: ou a migração entra inteira e registrada, ou não entra.
func apply(db *gorm.DB, m migration) error {
	if m.run != nil {
		return db.Transaction(func(tx *gorm.DB) error {
			if err := m.run(tx); err != nil {
				return fmt.Errorf("migração %s: %w", m.id, err)
			}
			return record(tx, m.id)
		})
	}
	statements := splitStatements(m.sql)
	if len(statements) == 0 {
		return fmt.Errorf("migração %s vazia", m.id)
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		for _, stmt := range statements {
			if err := tx.Exec(stmt).Error; err != nil {
				// SQLite não tem ADD COLUMN IF NOT EXISTS: em banco
				// novo a baseline (AutoMigrate dos models atuais) já
				// criou a coluna que a migração adiciona para bancos
				// existentes. Só esse erro exato é tolerado; qualquer
				// outro continua fatal. (No Postgres as migrações usam
				// IF NOT EXISTS e nunca caem aqui.)
				if strings.Contains(err.Error(), "duplicate column name") {
					continue
				}
				return fmt.Errorf("migração %s: %w (statement: %.120s)", m.id, err, stmt)
			}
		}
		return record(tx, m.id)
	})
	if err != nil {
		return err
	}
	return nil
}

// splitStatements quebra o SQL em statements por ';' respeitando:
// strings '...' (com ” escapado), comentários de linha --,
// dollar-quoting do Postgres ($$...$$, $tag$...$tag$) e corpo de
// CREATE TRIGGER ... BEGIN ...; END; do SQLite.
func splitStatements(sql string) []string {
	var statements []string
	var cur strings.Builder
	runes := []rune(sql)

	flush := func() {
		stmt := strings.TrimSpace(cur.String())
		cur.Reset()
		if stmt != "" {
			statements = append(statements, stmt)
		}
	}

	for i := 0; i < len(runes); i++ {
		c := runes[i]

		// Comentário de linha: descarta até o fim da linha.
		if c == '-' && i+1 < len(runes) && runes[i+1] == '-' {
			for i < len(runes) && runes[i] != '\n' {
				i++
			}
			cur.WriteRune('\n')
			continue
		}

		// String literal.
		if c == '\'' {
			cur.WriteRune(c)
			for i++; i < len(runes); i++ {
				cur.WriteRune(runes[i])
				if runes[i] == '\'' {
					if i+1 < len(runes) && runes[i+1] == '\'' {
						cur.WriteRune(runes[i+1])
						i++
						continue
					}
					break
				}
			}
			continue
		}

		// Dollar-quoting do Postgres: $$...$$ ou $tag$...$tag$.
		if c == '$' {
			if tag, ok := dollarTag(runes, i); ok {
				end := strings.Index(string(runes[i+len(tag):]), tag)
				if end >= 0 {
					closing := i + len(tag) + len([]rune(string(runes[i+len(tag):])[:end])) + len(tag)
					cur.WriteString(string(runes[i:closing]))
					i = closing - 1
					continue
				}
			}
		}

		if c == ';' {
			cur.WriteRune(c)
			if inTriggerBody(cur.String()) {
				continue
			}
			flush()
			continue
		}

		cur.WriteRune(c)
	}
	flush()
	return statements
}

// dollarTag devolve a tag de abertura ($$ ou $nome$) na posição i.
func dollarTag(runes []rune, i int) (string, bool) {
	j := i + 1
	for j < len(runes) && (runes[j] == '_' ||
		(runes[j] >= 'a' && runes[j] <= 'z') ||
		(runes[j] >= 'A' && runes[j] <= 'Z') ||
		(runes[j] >= '0' && runes[j] <= '9')) {
		j++
	}
	if j < len(runes) && runes[j] == '$' {
		return string(runes[i : j+1]), true
	}
	return "", false
}

// inTriggerBody diz se o statement parcial é um CREATE TRIGGER do
// SQLite ainda sem o END final (o corpo tem ';' internos).
func inTriggerBody(partial string) bool {
	upper := strings.ToUpper(partial)
	if !strings.Contains(upper, "CREATE TRIGGER") {
		return false
	}
	trimmed := strings.TrimSpace(upper)
	return !strings.HasSuffix(trimmed, "END;")
}
