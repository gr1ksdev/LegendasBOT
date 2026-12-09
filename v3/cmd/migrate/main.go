// Command migrate copia os dados da v2 para o schema v2 da v3.
//
// Uso:
//
//	go run ./cmd/migrate -source /caminho/database.db -target 'postgres://...' -dry-run
//
// A origem pode ser SQLite (dev) ou Postgres (prod) e o destino é sempre o
// Postgres da v3. Toda a migração roda em uma única transação: em -dry-run ela
// é desfeita no final; sem -dry-run ela é confirmada só se não houver erros.
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"os"
	"time"

	_ "github.com/glebarez/sqlite"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run() error {
	sourceDriver := flag.String("source-driver", "sqlite", "driver da origem: sqlite|postgres")
	sourceDSN := flag.String("source", "", "arquivo SQLite ou DSN do Postgres da v2")
	targetDSN := flag.String("target", "", "DSN do Postgres da v3")
	dryRun := flag.Bool("dry-run", false, "executa tudo em transação e desfaz no final")
	verbose := flag.Bool("v", false, "log por linha")
	flag.Parse()

	if *sourceDSN == "" || *targetDSN == "" {
		return fmt.Errorf("use -source e -target")
	}

	driver := "sqlite"
	if *sourceDriver == "postgres" {
		driver = "pgx"
	}

	src, err := sql.Open(driver, *sourceDSN)
	if err != nil {
		return fmt.Errorf("abrir origem: %w", err)
	}
	defer src.Close()

	dst, err := sql.Open("pgx", *targetDSN)
	if err != nil {
		return fmt.Errorf("abrir destino: %w", err)
	}
	defer dst.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	if err := src.PingContext(ctx); err != nil {
		return fmt.Errorf("origem indisponível: %w", err)
	}
	if err := dst.PingContext(ctx); err != nil {
		return fmt.Errorf("destino indisponível: %w", err)
	}

	rep, err := execute(ctx, src, dst, *dryRun, *verbose)
	if rep != nil {
		summary := rep.print(os.Stdout)
		if err == nil && summary.errors > 0 {
			return fmt.Errorf("%d erro(s) na migração", summary.errors)
		}
	}
	if *dryRun && err == nil {
		fmt.Println("\n(dry-run: alterações desfeitas)")
	}
	return err
}

// execute roda todas as etapas numa transação e decide entre commit e rollback.
func execute(ctx context.Context, src, dst *sql.DB, dryRun, verbose bool) (*report, error) {
	rep := newReport()
	m, err := newMigrator(ctx, src, dst, rep, verbose)
	if err != nil {
		return nil, err
	}

	for _, s := range allSteps() {
		if err := s.fn(m); err != nil {
			if missingTable(err) {
				rep.note(fmt.Sprintf("%s: tabela ausente na origem, pulando", s.name))
				continue
			}
			rep.addStepError(s.name, err)
		}
	}

	if dryRun {
		return rep, m.rollback()
	}
	return rep, m.commit()
}
