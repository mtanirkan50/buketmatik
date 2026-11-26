package i18n

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// usedKey is a catalog key found in the Go sources.
type usedKey struct {
	key string
	pos string
}

// sourceKeys collects the English texts passed to i18n.T, i18n.N (the
// "other" form is the key), i18n.Error and i18n.Variants in the service's
// Go code. A text that is not a string literal cannot be checked and is
// reported in bad.
func sourceKeys(t *testing.T) (keys []usedKey, bad []string) {
	t.Helper()
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "i18n" {
					return true
				}
				var args []int // the arguments that are English texts, the key last
				switch sel.Sel.Name {
				case "T", "Error", "Variants":
					args = []int{0}
				case "N":
					args = []int{1, 2}
				default:
					return true
				}
				key := args[len(args)-1]
				pos := fset.Position(call.Pos()).String()
				for _, i := range args {
					if i >= len(call.Args) {
						bad = append(bad, pos+": missing text")
						continue
					}
					lit, ok := call.Args[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						bad = append(bad, pos+": the text is not a string literal")
						continue
					}
					s, err := strconv.Unquote(lit.Value)
					if err != nil {
						bad = append(bad, pos+": "+err.Error())
						continue
					}
					if i == key {
						keys = append(keys, usedKey{s, pos})
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return keys, bad
}

func catalogKeys(t *testing.T, lang string) map[string]json.RawMessage {
	t.Helper()
	b, err := locales.ReadFile("locales/" + lang + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatalf("%s.json: %v", lang, err)
	}
	return raw
}

// Every English text the Go code translates has a Turkish and a German
// entry, and the catalogs hold nothing the code no longer asks for.
func TestCatalogsCoverTheSources(t *testing.T) {
	keys, bad := sourceKeys(t)
	for _, b := range bad {
		t.Error(b)
	}
	if len(keys) == 0 {
		t.Fatal("no i18n calls found: is the source tree where the test expects it?")
	}
	used := map[string]bool{}
	for m := time.January; m <= time.December; m++ {
		used[m.String()] = true // MonthName
	}
	for _, k := range keys {
		used[k.key] = true
	}
	for _, lang := range Languages {
		if lang == "en" {
			continue
		}
		cat := catalogKeys(t, lang)
		missing := map[string]string{}
		for _, k := range keys {
			if _, ok := cat[k.key]; !ok {
				missing[k.key] = k.pos
			}
		}
		for _, k := range sortedKeys(missing) {
			t.Errorf("%s.json lacks %q (%s)", lang, k, missing[k])
		}
		for _, k := range sortedKeys(cat) {
			if !used[k] {
				t.Errorf("%s.json: %q is not used by the Go code", lang, k)
			}
		}
	}
	// English is the source language: its catalog stays empty.
	if en := catalogKeys(t, "en"); len(en) != 0 {
		t.Errorf("en.json should be empty, has %d entries", len(en))
	}
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
