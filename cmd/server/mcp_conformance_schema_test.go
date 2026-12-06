package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

type mcpToolSchemas struct {
	input, output *jsonschema.Schema
}

func mcpCompileSchemas(definitions []protocol.Tool) (map[string]mcpToolSchemas, error) {
	schemas := make(map[string]mcpToolSchemas, len(definitions))
	for _, definition := range definitions {
		input, err := mcptest.CompileToolSchema(definition.InputSchema, true)
		if err != nil {
			return nil, fmt.Errorf("%s/inputSchema: %w", definition.Name, err)
		}
		output, err := mcptest.CompileToolSchema(definition.OutputSchema, false)
		if err != nil {
			return nil, fmt.Errorf("%s/outputSchema: %w", definition.Name, err)
		}
		schemas[definition.Name] = mcpToolSchemas{input, output}
	}
	return schemas, nil
}

func mcpRequireSchemaInstance(t *testing.T, label string, schema *jsonschema.Schema, raw []byte) {
	t.Helper()
	value, err := mcptest.SchemaInstance(raw)
	if err == nil {
		err = schema.Validate(value)
	}
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
}

var publicSnakeCase = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

func mcpCheckPublicNames(name string, schemas mcpToolSchemas) error {
	if !publicSnakeCase.MatchString(name) || !strings.Contains(name, "_") {
		return fmt.Errorf("tool %q must use verb_object[_qualifier] spelling", name)
	}
	seen := make(map[*jsonschema.Schema]bool)
	var check func(*jsonschema.Schema) error
	check = func(schema *jsonschema.Schema) error {
		if schema == nil || seen[schema] {
			return nil
		}
		seen[schema] = true
		property := func(field string) error {
			if !publicSnakeCase.MatchString(field) {
				return fmt.Errorf("%s: property %q must use lowercase snake_case", schema.Location, field)
			}
			return nil
		}
		children := []*jsonschema.Schema{
			schema.Ref, schema.Not, schema.If, schema.Then, schema.Else, schema.Contains,
			schema.Items2020, schema.UnevaluatedItems, schema.UnevaluatedProperties, schema.ContentSchema,
		}
		if schema.DynamicRef != nil {
			children = append(children, schema.DynamicRef.Ref)
		}
		if additional, ok := schema.AdditionalProperties.(*jsonschema.Schema); ok {
			children = append(children, additional)
		}
		for _, branch := range [][]*jsonschema.Schema{schema.AllOf, schema.AnyOf, schema.OneOf, schema.PrefixItems} {
			children = append(children, branch...)
		}
		for field, child := range schema.Properties {
			if err := property(field); err != nil {
				return err
			}
			children = append(children, child)
		}
		for _, field := range schema.Required {
			if err := property(field); err != nil {
				return err
			}
		}
		for field, child := range schema.DependentSchemas {
			if err := property(field); err != nil {
				return err
			}
			children = append(children, child)
		}
		for field, required := range schema.DependentRequired {
			for _, dependent := range append([]string{field}, required...) {
				if err := property(dependent); err != nil {
					return err
				}
			}
		}
		for _, child := range schema.PatternProperties {
			children = append(children, child)
		}
		for _, child := range children {
			if err := check(child); err != nil {
				return err
			}
		}
		return nil
	}
	for _, schema := range []*jsonschema.Schema{schemas.input, schemas.output} {
		if err := check(schema); err != nil {
			return err
		}
	}
	return nil
}

func TestMCPConformancePublicNameMutations(t *testing.T) {
	input := json.RawMessage(`{"type":"object","additionalProperties":false}`)
	for _, test := range []struct {
		name, field string
		valid       bool
	}{
		{"inspect_example", "entry_id", true},
		{"inspectExample", "entry_id", false},
		{"inspect", "entry_id", false},
		{"inspect_example", "entryId", false},
		{"inspect_example", "entry__id", false},
	} {
		t.Run(test.name+"/"+test.field, func(t *testing.T) {
			output := map[string]any{
				"type": "object",
				"properties": map[string]any{
					"entries": map[string]any{
						"type": "array", "items": map[string]any{
							"type": "object", "properties": map[string]any{test.field: true},
						},
					},
				},
			}
			schemas, err := mcpCompileSchemas([]protocol.Tool{{Name: test.name, InputSchema: input, OutputSchema: output}})
			if err != nil {
				t.Fatal(err)
			}
			if err := mcpCheckPublicNames(test.name, schemas[test.name]); (err == nil) != test.valid {
				t.Fatalf("public name validation: %v", err)
			}
		})
	}
}

func mcpCheckCatalog(t *testing.T, definitions []protocol.Tool) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "mcp-tool-catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := mcpCatalogParity(t, raw, definitions); err != nil {
		t.Fatal(err)
	}
}

func mcpCatalogParity(t *testing.T, raw []byte, definitions []protocol.Tool) error {
	t.Helper()
	var catalog struct {
		Tools []map[string]json.RawMessage `json:"tools"`
	}
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}), &catalog); err != nil {
		return err
	}
	if len(catalog.Tools) != len(definitions) {
		return fmt.Errorf("catalog has %d tools, registry has %d", len(catalog.Tools), len(definitions))
	}
	for i, definition := range definitions {
		entry := catalog.Tools[i]
		// Compare the full public tool contract after adapting the catalog's
		// resultSchema field to the wire name. Other catalog fields are prose.
		contract := map[string]json.RawMessage{
			"name": entry["name"], "title": entry["title"], "description": entry["description"],
			"inputSchema": entry["inputSchema"], "outputSchema": entry["resultSchema"], "annotations": entry["annotations"],
		}
		if len(entry["title"]) == 0 {
			delete(contract, "title")
		}
		if err := mcpAnnotations(canonicalMCP(t, contract)); err != nil {
			return fmt.Errorf("%s catalog annotations: %w", definition.Name, err)
		}
		if !bytes.Equal(canonicalMCP(t, definition), canonicalMCP(t, contract)) {
			return fmt.Errorf("%s runtime definition differs from catalog entry %d", definition.Name, i)
		}
	}
	return nil
}

func TestMCPConformanceSchema202012(t *testing.T) {
	const object = `{"type":"object","additionalProperties":false}`
	for _, test := range []struct {
		name, input, output, want string
	}{
		{"missing-input", "null", object, "/inputSchema"},
		{"missing-output", object, "null", "/outputSchema"},
		{"open-input", `{"type":"object"}`, object, "/additionalProperties"},
		{"nonobject-output", object, `{"type":"string"}`, "/outputSchema"},
		{"bad-input-metaschema", `{"type":"object","additionalProperties":false,"required":["x","x"]}`, object, "/required"},
		{"bad-output-metaschema", object, `{"type":"object","properties":{"x":{"type":"number","minimum":"1"}}}`, "/properties/x/minimum"},
		{"legacy-dialect", object, `{"type":"object","$schema":"http://json-schema.org/draft-07/schema#"}`, "/$schema"},
		{"unknown-dialect", object, `{"type":"object","$schema":"https://unregistered.invalid/schema"}`, "/$schema"},
		{"nested-dialect", object, `{"type":"object","$defs":{"x":{"$id":"x","$schema":"https://json-schema.org/draft/2019-09/schema"}}}`, "/$defs/x/$schema"},
		{"remote-reference", object, `{"type":"object","$ref":"https://unregistered.invalid/schema"}`, "not registered"},
		{"file-reference", object, `{"type":"object","$ref":"file:///unregistered.json"}`, "not registered"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output map[string]any
			if err := json.Unmarshal([]byte(test.output), &output); err != nil {
				t.Fatal(err)
			}
			_, err := mcpCompileSchemas([]protocol.Tool{{Name: "synthetic", InputSchema: json.RawMessage(test.input), OutputSchema: output}})
			if err == nil || !strings.Contains(err.Error(), "synthetic/") || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected synthetic schema error containing %q, got %v", test.want, err)
			}
		})
	}
	t.Run("draft-keywords-and-format-annotation", func(t *testing.T) {
		raw := json.RawMessage(`{
			"$schema":"https://json-schema.org/draft/2020-12/schema",
			"type":"object","additionalProperties":false,"required":["values","label"],
			"$defs":{"positive":{"type":"integer","minimum":1}},
			"properties":{
				"values":{"type":"array","prefixItems":[{"$ref":"#/$defs/positive"}],"items":false},
				"label":{"type":"string","format":"email"}
			}
		}`)
		schema, err := mcptest.CompileToolSchema(raw, true)
		if err != nil {
			t.Fatal(err)
		}
		mcpRequireSchemaInstance(t, "2020-12 instance", schema, []byte(`{"values":[9007199254740993],"label":"annotation"}`))
		for _, raw := range []string{`{"values":[0],"label":"ok"}`, `{"values":[1,2],"label":"ok"}`} {
			value, err := mcptest.SchemaInstance([]byte(raw))
			if err != nil || schema.Validate(value) == nil {
				t.Fatalf("expected Draft 2020-12 keyword to reject %s (decode: %v)", raw, err)
			}
		}
	})
	t.Run("instance-and-strict-decoder-negatives", func(t *testing.T) {
		registry, _ := mcpRegistry(t, false)
		tool, ok := registry.Get("read_file")
		if !ok {
			t.Fatal("read_file fixture missing")
		}
		schemas, err := mcpCompileSchemas([]protocol.Tool{tool.Definition()})
		if err != nil {
			t.Fatal(err)
		}
		schema := schemas[tool.Name()]
		for _, raw := range []string{
			`{"root_id":"work","path":42}`, `{}`, `{"root_id":"work","path":"seed.txt","extra":true}`,
			`{"root_id":"work","path":"seed.txt","max_bytes":0}`, `{"root_id":"work","path":null}`,
			`null`, `{"root_id":"work","path":"seed.txt"} {}`,
			`{"root_id":"work","path":"seed.txt","maxBytes":4}`,
			`{"root_id":"work","path":"seed.txt","max_bytes":4,"maxBytes":4}`,
			`{"root_id":"work","path":"seed.txt","Max_Bytes":4}`,
		} {
			value, err := mcptest.SchemaInstance([]byte(raw))
			if err == nil && schema.input.Validate(value) == nil {
				t.Errorf("input schema accepted %s", raw)
			}
			if _, err := tool.Execute(context.Background(), json.RawMessage(raw)); err == nil {
				t.Errorf("strict decoder accepted %s", raw)
			}
		}
		for _, raw := range []string{`{"content":"seed","size":4}`, `{"size":"4"}`, `{"size":-1}`, `{}`, `null`} {
			value, err := mcptest.SchemaInstance([]byte(raw))
			if err != nil || schema.output.Validate(value) == nil {
				t.Errorf("expected output schema to reject %s (decode: %v)", raw, err)
			}
		}
	})
	t.Run("catalog-drift", func(t *testing.T) {
		registry, _ := mcpRegistry(t, false)
		definitions := mcpDefinitions(registry)
		raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "mcp-tool-catalog.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := mcpCatalogParity(t, raw, definitions); err != nil {
			t.Fatal(err)
		}
		for _, mutation := range []struct{ before, after string }{
			{`"minLength": 1`, `"minLength": 2`},
			{`"openWorldHint": false`, `"unknownHint": false`},
		} {
			mutated := bytes.Replace(raw, []byte(mutation.before), []byte(mutation.after), 1)
			if bytes.Equal(raw, mutated) || mcpCatalogParity(t, mutated, definitions) == nil {
				t.Fatalf("catalog mutation escaped: %s", mutation.before)
			}
		}
	})
}
