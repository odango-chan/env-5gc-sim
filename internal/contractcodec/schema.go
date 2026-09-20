package contractcodec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v5"
)

type SchemaDocument struct {
	Path string
	ID   string
	Data any
}

type SchemaSet struct {
	Dir      string
	Docs     map[string]*SchemaDocument
	ByID     map[string]*SchemaDocument
	compiled map[string]*jsonschema.Schema
}

type SchemaLock struct {
	Algorithm string           `json:"algorithm"`
	Profile   string           `json:"profile"`
	Roots     []SchemaLockRoot `json:"roots"`
}

type SchemaLockRoot struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Digest string `json:"digest"`
}

func LoadSchemaSet(dir string) (*SchemaSet, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.schema.yaml"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no schema files in %s", dir)
	}
	set := &SchemaSet{Dir: dir, Docs: map[string]*SchemaDocument{}, ByID: map[string]*SchemaDocument{}, compiled: map[string]*jsonschema.Schema{}}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		data, err := ParseYAML(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		m, ok := data.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: schema root must be object", path)
		}
		id, ok := m["$id"].(string)
		if !ok || id == "" {
			return nil, fmt.Errorf("%s: missing $id", path)
		}
		if _, exists := set.ByID[id]; exists {
			return nil, fmt.Errorf("duplicate schema $id %q", id)
		}
		doc := &SchemaDocument{Path: path, ID: id, Data: data}
		set.Docs[filepath.Base(path)] = doc
		set.ByID[id] = doc
		b, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		if err := compiler.AddResource(id, bytes.NewReader(b)); err != nil {
			return nil, fmt.Errorf("add schema resource %s: %w", id, err)
		}
	}
	for _, doc := range set.Docs {
		if err := set.checkRefs(doc, doc.Data); err != nil {
			return nil, err
		}
	}
	for _, doc := range set.Docs {
		sch, err := compiler.Compile(doc.ID)
		if err != nil {
			return nil, fmt.Errorf("compile %s: %w", filepath.Base(doc.Path), err)
		}
		set.compiled[filepath.Base(doc.Path)] = sch
	}
	return set, nil
}

func (s *SchemaSet) Validate(schemaBase string, value any) error {
	sch := s.compiled[filepath.Base(schemaBase)]
	if sch == nil {
		return fmt.Errorf("unknown schema %q", schemaBase)
	}
	if err := sch.Validate(value); err != nil {
		return err
	}
	return nil
}

func (s *SchemaSet) checkRefs(origin *SchemaDocument, v any) error {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if k == "$ref" {
				ref, ok := child.(string)
				if !ok {
					return fmt.Errorf("%s: $ref must be string", origin.Path)
				}
				if err := s.resolveRef(origin, ref); err != nil {
					return err
				}
			}
			if err := s.checkRefs(origin, child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range x {
			if err := s.checkRefs(origin, child); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *SchemaSet) resolveRef(origin *SchemaDocument, ref string) error {
	if strings.HasPrefix(ref, "#") {
		return resolveJSONPointer(origin.Data, strings.TrimPrefix(ref, "#"))
	}
	u, err := url.Parse(ref)
	if err != nil {
		return fmt.Errorf("%s: invalid $ref %q: %w", origin.Path, ref, err)
	}
	var target *SchemaDocument
	if u.IsAbs() {
		id := *u
		id.Fragment = ""
		target = s.ByID[id.String()]
		if target == nil {
			return fmt.Errorf("%s: network/non-local $ref not allowed: %q", origin.Path, ref)
		}
	} else {
		clean := filepath.Clean(filepath.Join(filepath.Dir(origin.Path), u.Path))
		rel, err := filepath.Rel(s.Dir, clean)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("%s: $ref escapes schema directory: %q", origin.Path, ref)
		}
		target = s.Docs[filepath.Base(clean)]
		if target == nil || filepath.Clean(target.Path) != clean {
			return fmt.Errorf("%s: unresolved local $ref %q", origin.Path, ref)
		}
	}
	if u.Fragment != "" {
		if err := resolveJSONPointer(target.Data, "/"+strings.TrimPrefix(u.Fragment, "/")); err != nil {
			return fmt.Errorf("%s: unresolved $ref fragment %q: %w", origin.Path, ref, err)
		}
	}
	return nil
}

func resolveJSONPointer(doc any, pointer string) error {
	if pointer == "" {
		return nil
	}
	if !strings.HasPrefix(pointer, "/") {
		return fmt.Errorf("unsupported fragment %q", pointer)
	}
	cur := doc
	for _, raw := range strings.Split(strings.TrimPrefix(pointer, "/"), "/") {
		part := strings.ReplaceAll(strings.ReplaceAll(raw, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return fmt.Errorf("fragment segment %q is not an object", part)
		}
		next, exists := m[part]
		if !exists {
			return fmt.Errorf("fragment segment %q missing", part)
		}
		cur = next
	}
	return nil
}

func (s *SchemaSet) GenerateLock(profile string) (*SchemaLock, error) {
	bases := make([]string, 0, len(s.Docs))
	for base := range s.Docs {
		bases = append(bases, base)
	}
	sort.Strings(bases)
	lock := &SchemaLock{Algorithm: SchemaDigestAlgorithm, Profile: profile}
	for _, base := range bases {
		doc := s.Docs[base]
		closure := map[string]*SchemaDocument{}
		if err := s.collectClosure(doc, closure); err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(closure))
		for id := range closure {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		var manifest strings.Builder
		for _, id := range ids {
			b, err := CanonicalJSON(closure[id].Data)
			if err != nil {
				return nil, err
			}
			manifest.WriteString(id)
			manifest.WriteByte('\n')
			manifest.WriteString(SHA256(b))
			manifest.WriteByte('\n')
		}
		lock.Roots = append(lock.Roots, SchemaLockRoot{ID: doc.ID, Path: base, Digest: SHA256([]byte(manifest.String()))})
	}
	sort.Slice(lock.Roots, func(i, j int) bool { return lock.Roots[i].ID < lock.Roots[j].ID })
	return lock, nil
}

func (s *SchemaSet) collectClosure(doc *SchemaDocument, out map[string]*SchemaDocument) error {
	if _, exists := out[doc.ID]; exists {
		return nil
	}
	out[doc.ID] = doc
	var walk func(any) error
	walk = func(v any) error {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				if k == "$ref" {
					ref, ok := child.(string)
					if !ok {
						return fmt.Errorf("$ref must be string")
					}
					target := s.refTarget(doc, ref)
					if target != nil {
						if err := s.collectClosure(target, out); err != nil {
							return err
						}
					}
				}
				if err := walk(child); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range x {
				if err := walk(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(doc.Data)
}

func (s *SchemaSet) refTarget(origin *SchemaDocument, ref string) *SchemaDocument {
	if strings.HasPrefix(ref, "#") {
		return origin
	}
	u, err := url.Parse(ref)
	if err != nil {
		return nil
	}
	if u.IsAbs() {
		id := *u
		id.Fragment = ""
		return s.ByID[id.String()]
	}
	return s.Docs[filepath.Base(u.Path)]
}

func (l *SchemaLock) DigestForPath(path string) (string, bool) {
	base := filepath.Base(path)
	for _, root := range l.Roots {
		if filepath.Base(root.Path) == base {
			return root.Digest, true
		}
	}
	return "", false
}
