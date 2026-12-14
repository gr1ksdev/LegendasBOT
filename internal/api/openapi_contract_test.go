package api

import (
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/routes"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"gopkg.in/yaml.v3"
)

// TestOpenAPIContract garante que o spec (openapi.yaml) e as rotas
// registradas contam a mesma história: toda rota do Gin está
// documentada e todo path/método do spec existe de verdade.
// Escopo: RegisterRoutes + /openapi.yaml + /metrics. Dashboard
// estático e POST /webhook (Telegram) ficam fora do contrato.
func TestOpenAPIContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	app := &container.AppContainer{}
	routes.RegisterRoutes(engine, app)
	registerObservabilityRoutes(engine, app)

	registered := make(map[string]bool)
	for _, route := range engine.Routes() {
		registered[route.Method+" "+ginPathToOpenAPI(route.Path)] = true
	}

	var spec struct {
		OpenAPI string                    `yaml:"openapi"`
		Paths   map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(openAPISpec, &spec); err != nil {
		t.Fatalf("openapi.yaml inválido: %v", err)
	}
	if !strings.HasPrefix(spec.OpenAPI, "3.1") {
		t.Errorf("esperava OpenAPI 3.1, veio %q", spec.OpenAPI)
	}

	documented := make(map[string]bool)
	for path, ops := range spec.Paths {
		for method := range ops {
			documented[strings.ToUpper(method)+" "+path] = true
		}
	}

	var missing, extra []string
	for route := range registered {
		if !documented[route] {
			missing = append(missing, route)
		}
	}
	for route := range documented {
		if !registered[route] {
			extra = append(extra, route)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 {
		t.Errorf("rotas registradas sem documentação no openapi.yaml:\n%s", strings.Join(missing, "\n"))
	}
	if len(extra) > 0 {
		t.Errorf("operações documentadas sem rota registrada:\n%s", strings.Join(extra, "\n"))
	}
}

var ginParam = regexp.MustCompile(`[:*]([A-Za-z0-9_]+)`)

func ginPathToOpenAPI(path string) string {
	return ginParam.ReplaceAllString(path, "{$1}")
}
