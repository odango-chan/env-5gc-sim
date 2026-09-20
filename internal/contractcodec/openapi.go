package contractcodec

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func ValidateOpenAPI(path string, schemas *SchemaSet) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	v, err := ParseYAML(raw)
	if err != nil {
		return err
	}
	root, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("OpenAPI root must be object")
	}
	if root["openapi"] != "3.1.0" {
		return fmt.Errorf("openapi must equal 3.1.0")
	}
	paths, ok := root["paths"].(map[string]any)
	if !ok {
		return fmt.Errorf("OpenAPI paths missing")
	}
	expected := []string{"/identity", "/healthz", "/v1/world", "/v1/facts/read", "/v1/operations", "/internal/v1/world/reset"}
	for _, route := range expected {
		if _, exists := paths[route]; !exists {
			return fmt.Errorf("missing canonical route %s", route)
		}
	}
	seenOps := map[string]string{}
	for route, rawItem := range paths {
		item, ok := rawItem.(map[string]any)
		if !ok {
			return fmt.Errorf("route %s must be object", route)
		}
		for method, rawOp := range item {
			switch strings.ToLower(method) {
			case "get", "post", "put", "delete", "patch", "options", "head", "trace":
			default:
				continue
			}
			op, ok := rawOp.(map[string]any)
			if !ok {
				return fmt.Errorf("%s %s operation must be object", method, route)
			}
			id, ok := op["operationId"].(string)
			if !ok || id == "" {
				return fmt.Errorf("%s %s missing operationId", method, route)
			}
			if prev, exists := seenOps[id]; exists {
				return fmt.Errorf("duplicate operationId %q on %s and %s", id, prev, route)
			}
			seenOps[id] = route
		}
	}
	if err := validateOpenAPIRefs(root, root, filepath.Dir(path), schemas); err != nil {
		return err
	}
	bindings := map[string]string{
		"/v1/facts/read": "fivegc-sim-fact-read-request.schema.yaml",
		"/v1/operations": "fivegc-sim-operation-request.schema.yaml",
	}
	for route, want := range bindings {
		item := paths[route].(map[string]any)
		post := item["post"].(map[string]any)
		request := post["requestBody"].(map[string]any)
		content := request["content"].(map[string]any)
		appJSON := content["application/json"].(map[string]any)
		schema := appJSON["schema"].(map[string]any)
		ref, _ := schema["$ref"].(string)
		if filepath.Base(strings.SplitN(ref, "#", 2)[0]) != want {
			return fmt.Errorf("%s request body must reference %s", route, want)
		}
		if len(schema) != 1 {
			return fmt.Errorf("%s request payload must be referenced, not redefined inline", route)
		}
	}
	return nil
}

func validateOpenAPIRefs(root, v any, dir string, schemas *SchemaSet) error {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if k == "$ref" {
				ref, ok := child.(string)
				if !ok {
					return fmt.Errorf("OpenAPI $ref must be string")
				}
				if strings.HasPrefix(ref, "#") {
					if err := resolveJSONPointer(root, strings.TrimPrefix(ref, "#")); err != nil {
						return fmt.Errorf("OpenAPI internal $ref %q: %w", ref, err)
					}
				} else {
					file := strings.SplitN(ref, "#", 2)[0]
					if filepath.IsAbs(file) || strings.Contains(filepath.Clean(file), ".."+string(filepath.Separator)) {
						return fmt.Errorf("OpenAPI non-local $ref %q", ref)
					}
					base := filepath.Base(filepath.Join(dir, file))
					if schemas.Docs[base] == nil {
						return fmt.Errorf("OpenAPI unresolved schema $ref %q", ref)
					}
				}
			}
			if err := validateOpenAPIRefs(root, child, dir, schemas); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range x {
			if err := validateOpenAPIRefs(root, child, dir, schemas); err != nil {
				return err
			}
		}
	}
	return nil
}
