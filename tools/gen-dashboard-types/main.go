// Comando gen-dashboard-types gera dashboard/src/types.generated.ts a
// partir de internal/api/openapi.yaml (Frente C). Uso a partir da raiz do
// repo: go run ./tools/gen-dashboard-types [-check]
// No dashboard: npm run gen:types
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"

	"github.com/leirbagxis/FreddyBot/internal/typesgen"
)

func main() {
	specPath := flag.String("spec", "internal/api/openapi.yaml", "caminho do openapi.yaml")
	outPath := flag.String("out", "dashboard/src/types.generated.ts", "arquivo TypeScript gerado")
	check := flag.Bool("check", false, "só confere se o arquivo gerado está atualizado")
	flag.Parse()

	spec, err := os.ReadFile(*specPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ler spec:", err)
		os.Exit(1)
	}
	generated, err := typesgen.Generate(spec)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gerar tipos:", err)
		os.Exit(1)
	}

	if *check {
		current, err := os.ReadFile(*outPath)
		if err != nil || !bytes.Equal(current, generated) {
			fmt.Fprintf(os.Stderr, "%s desatualizado em relação a %s; regenere com: npm run gen:types (na pasta dashboard)\n", *outPath, *specPath)
			os.Exit(1)
		}
		fmt.Println(*outPath, "atualizado")
		return
	}

	if err := os.WriteFile(*outPath, generated, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "escrever tipos:", err)
		os.Exit(1)
	}
	fmt.Println("gerado", *outPath)
}
