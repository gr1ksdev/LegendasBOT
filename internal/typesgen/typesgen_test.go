package typesgen

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// TestGeneratedTypesInSync é a trava de drift da Frente C: se o
// openapi.yaml mudar sem regenerar os tipos do dashboard, este teste
// falha (o build do dashboard em si roda só com Node, sem Go — ver
// Dockerfile — então a conferência mora no go test).
func TestGeneratedTypesInSync(t *testing.T) {
	spec, err := os.ReadFile("../../internal/api/openapi.yaml")
	if err != nil {
		t.Fatalf("ler spec: %v", err)
	}
	generated, err := Generate(spec)
	if err != nil {
		t.Fatalf("gerar tipos: %v", err)
	}
	current, err := os.ReadFile("../../dashboard/src/types.generated.ts")
	if err != nil {
		t.Fatalf("ler types.generated.ts (regenere com npm run gen:types no dashboard): %v", err)
	}
	if !bytes.Equal(current, generated) {
		t.Fatalf("dashboard/src/types.generated.ts desatualizado em relação ao openapi.yaml; regenere com: npm run gen:types (na pasta dashboard)")
	}
}

func TestGenerateMapping(t *testing.T) {
	spec := []byte(`
openapi: 3.1.0
components:
  schemas:
    Exemplo:
      description: Schema de exemplo
      type: object
      required:
      - id
      - status
      properties:
        id:
          type: integer
          format: int64
        status:
          type: string
          enum:
          - pending
          - sent
        apelido:
          oneOf:
          - type: string
          - type: 'null'
        itens:
          oneOf:
          - type: array
            items:
              $ref: '#/components/schemas/Exemplo'
          - type: 'null'
        criadoEm:
          type: string
          format: date-time
`)
	generated, err := Generate(spec)
	if err != nil {
		t.Fatalf("gerar: %v", err)
	}
	out := string(generated)
	for _, want := range []string{
		"/** Schema de exemplo */",
		"export interface Exemplo {",
		"  id: number;",
		"  status: 'pending' | 'sent';",
		"  apelido?: string | null;",
		"  itens?: Exemplo[] | null;",
		"  criadoEm?: string;",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("saída sem %q:\n%s", want, out)
		}
	}
}
