// Package typesgen gera os tipos TypeScript do dashboard a partir dos
// schemas do OpenAPI (internal/api/openapi.yaml), sem dependência nova:
// usa o yaml.v3 que o projeto já tem. O arquivo gerado é commitado
// (dashboard/src/types.generated.ts) e o teste deste pacote falha se ele
// estiver desatualizado em relação ao spec — drift vira erro de build/teste,
// não surpresa em runtime. Regenerar: `npm run gen:types` no dashboard.
package typesgen

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const header = `// GERADO AUTOMATICAMENTE de internal/api/openapi.yaml — NÃO EDITE À MÃO.
// Regenerar: npm run gen:types (na pasta dashboard).
// O teste internal/typesgen falha se este arquivo sair de sincronia com o spec.

`

// Generate lê o spec OpenAPI e devolve o conteúdo de types.generated.ts:
// uma interface por schema de components.schemas, na ordem do spec.
func Generate(spec []byte) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(spec, &doc); err != nil {
		return nil, fmt.Errorf("openapi.yaml inválido: %w", err)
	}
	root := mappingValue(doc.Content[0], "components")
	if root == nil {
		return nil, fmt.Errorf("openapi.yaml sem components")
	}
	schemas := mappingValue(root, "schemas")
	if schemas == nil || schemas.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("openapi.yaml sem components.schemas")
	}

	var out bytes.Buffer
	out.WriteString(header)
	for i := 0; i+1 < len(schemas.Content); i += 2 {
		name := schemas.Content[i].Value
		schema := schemas.Content[i+1]
		if err := writeSchema(&out, name, schema); err != nil {
			return nil, fmt.Errorf("schema %s: %w", name, err)
		}
	}
	return out.Bytes(), nil
}

func writeSchema(out *bytes.Buffer, name string, schema *yaml.Node) error {
	if desc := scalarValue(schema, "description"); desc != "" {
		fmt.Fprintf(out, "/** %s */\n", oneLine(desc))
	}
	props := mappingValue(schema, "properties")
	if scalarValue(schema, "type") != "object" || props == nil {
		tsType, err := tsType(schema)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "export type %s = %s;\n\n", name, tsType)
		return nil
	}

	required := make(map[string]bool)
	if req := mappingValue(schema, "required"); req != nil {
		for _, item := range req.Content {
			required[item.Value] = true
		}
	}

	fmt.Fprintf(out, "export interface %s {\n", name)
	for i := 0; i+1 < len(props.Content); i += 2 {
		propName := props.Content[i].Value
		propSchema := props.Content[i+1]
		if desc := scalarValue(propSchema, "description"); desc != "" {
			fmt.Fprintf(out, "  /** %s */\n", oneLine(desc))
		}
		tsType, err := tsType(propSchema)
		if err != nil {
			return fmt.Errorf("propriedade %s: %w", propName, err)
		}
		optional := ""
		if !required[propName] {
			optional = "?"
		}
		fmt.Fprintf(out, "  %s%s: %s;\n", tsPropertyName(propName), optional, tsType)
	}
	out.WriteString("}\n\n")
	return nil
}

// tsType traduz o subconjunto de JSON Schema usado no spec: $ref, oneOf,
// enum, type (string/integer/number/boolean/array/object/null) e items.
func tsType(schema *yaml.Node) (string, error) {
	schema = deref(schema)
	if ref := scalarValue(schema, "$ref"); ref != "" {
		const prefix = "#/components/schemas/"
		if !strings.HasPrefix(ref, prefix) {
			return "", fmt.Errorf("$ref não suportado: %s", ref)
		}
		return strings.TrimPrefix(ref, prefix), nil
	}
	if oneOf := mappingValue(schema, "oneOf"); oneOf != nil {
		parts := make([]string, 0, len(oneOf.Content))
		for _, sub := range oneOf.Content {
			part, err := tsType(sub)
			if err != nil {
				return "", err
			}
			parts = append(parts, part)
		}
		return strings.Join(parts, " | "), nil
	}
	if enum := mappingValue(schema, "enum"); enum != nil {
		parts := make([]string, 0, len(enum.Content))
		for _, item := range enum.Content {
			parts = append(parts, tsStringLiteral(item.Value))
		}
		return strings.Join(parts, " | "), nil
	}

	typeNode := mappingValue(schema, "type")
	if typeNode == nil {
		return "unknown", nil
	}
	if typeNode.Kind == yaml.SequenceNode { // OpenAPI 3.1: type: [string, 'null']
		parts := make([]string, 0, len(typeNode.Content))
		for _, item := range typeNode.Content {
			part, err := tsTypeForName(schema, item.Value)
			if err != nil {
				return "", err
			}
			parts = append(parts, part)
		}
		return strings.Join(parts, " | "), nil
	}
	return tsTypeForName(schema, typeNode.Value)
}

func tsTypeForName(schema *yaml.Node, typeName string) (string, error) {
	switch typeName {
	case "string":
		return "string", nil
	case "integer", "number":
		return "number", nil
	case "boolean":
		return "boolean", nil
	case "null":
		return "null", nil
	case "array":
		items := mappingValue(schema, "items")
		if items == nil {
			return "unknown[]", nil
		}
		itemType, err := tsType(items)
		if err != nil {
			return "", err
		}
		if strings.Contains(itemType, " | ") {
			itemType = "(" + itemType + ")"
		}
		return itemType + "[]", nil
	case "object":
		if props := mappingValue(schema, "properties"); props != nil {
			var fields []string
			for i := 0; i+1 < len(props.Content); i += 2 {
				fieldType, err := tsType(props.Content[i+1])
				if err != nil {
					return "", err
				}
				fields = append(fields, fmt.Sprintf("%s: %s", tsPropertyName(props.Content[i].Value), fieldType))
			}
			return "{ " + strings.Join(fields, "; ") + " }", nil
		}
		return "Record<string, unknown>", nil
	default:
		return "", fmt.Errorf("type não suportado: %s", typeName)
	}
}

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	node = deref(node)
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return deref(node.Content[i+1])
		}
	}
	return nil
}

// deref resolve anchors/aliases do YAML (*id012 etc. do spec): o nó alias
// aponta para o nó ancorado original.
func deref(node *yaml.Node) *yaml.Node {
	for node != nil && node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	return node
}

func scalarValue(node *yaml.Node, key string) string {
	value := mappingValue(node, key)
	if value == nil || value.Kind != yaml.ScalarNode {
		return ""
	}
	return value.Value
}

var tsIdentifier = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

func tsPropertyName(name string) string {
	if tsIdentifier.MatchString(name) {
		return name
	}
	return tsStringLiteral(name)
}

func tsStringLiteral(value string) string {
	return "'" + strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `'`, `\'`) + "'"
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
