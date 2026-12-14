package core_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Teste de fronteira da Camada 3: o core nao conhece HTTP nem Telegram,
// e os handlers do Telegram nao importam a camada da API. Substitui a
// trava de CI (o app nao tem permissao de workflows).
func TestBoundaries(t *testing.T) {
	rules := []struct {
		root      string
		forbidden []string
	}{
		{".", []string{
			"github.com/leirbagxis/FreddyBot/internal/api",
			"github.com/leirbagxis/FreddyBot/internal/telegram",
		}},
		{"../telegram", []string{
			"github.com/leirbagxis/FreddyBot/internal/api",
		}},
	}

	for _, rule := range rules {
		err := filepath.WalkDir(rule.root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range file.Imports {
				importPath, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					return err
				}
				for _, forbidden := range rule.forbidden {
					if importPath == forbidden || strings.HasPrefix(importPath, forbidden+"/") {
						t.Errorf("%s importa %s (fronteira violada)", path, importPath)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("varrendo %s: %v", rule.root, err)
		}
	}
}
