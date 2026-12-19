package actorcred_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/internal/actorcred"
)

const canary = "canary-token-0123456789"

// hidden holds the credential in an unexported field, where fmt cannot call a method on it.
type hidden struct{ c actorcred.Credential }

type nested struct {
	Name string
	h    hidden
	P    *hidden
}

func TestACredentialInAnUnexportedFieldNeverPrintsItsToken(t *testing.T) {
	c := actorcred.New(canary)
	h := hidden{c}
	n := nested{Name: "x", h: h, P: &h}
	var logs bytes.Buffer
	slog.New(slog.NewTextHandler(&logs, nil)).Info("x", "h", h, "n", n, "p", &h)
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("x", "h", h, "n", n)
	js, _ := json.Marshal(n)
	out := []string{
		fmt.Sprintf("%v %+v %#v", h, h, h), fmt.Sprint(h),
		fmt.Sprintf("%v %+v %#v", n, n, n), fmt.Sprint(n),
		fmt.Sprintf("%v %+v %#v", &h, []hidden{h}, map[string]hidden{"a": h}),
		fmt.Sprintf("%v %+v %#v", []any{h, n}, struct{ A any }{h}, [1]hidden{h}),
		logs.String(), string(js),
	}
	for _, s := range out {
		if strings.Contains(s, canary) || strings.Contains(s, fmt.Sprintf("%x", canary)) {
			t.Fatalf("token leaked in %q", s)
		}
	}
	if c.Reveal() != canary {
		t.Fatal("Reveal is wrong")
	}
	if !reflect.DeepEqual(actorcred.Credential{}, actorcred.New("")) {
		t.Fatal("the zero Credential and New(empty) must be equal")
	}
}

func TestACredentialNeverPrintsItsToken(t *testing.T) {
	c := actorcred.New(canary)
	type holder struct{ C actorcred.Credential }
	var logs bytes.Buffer
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("x", "c", c, "h", holder{c})
	js, _ := json.Marshal(holder{c})
	out := []string{
		fmt.Sprint(c), fmt.Sprintf("%v %+v %#v %s %q %x %d", c, c, c, c, c, c, c),
		fmt.Sprintf("%+v %#v", holder{c}, holder{c}), logs.String(), string(js),
	}
	for _, s := range out {
		if strings.Contains(s, canary) {
			t.Fatalf("token leaked in %q", s)
		}
	}
	if c.Reveal() != canary || c.IsZero() || !actorcred.New("").IsZero() {
		t.Fatal("Reveal or IsZero is wrong")
	}
}

// Only the Matrix client and the upstream proxy may read a token back: nothing else calls Reveal.
func TestOnlyTheMatrixClientAndTheUpstreamProxyRevealACredential(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(filepath.Join(root, "internal"), path)
		for _, ok := range []string{"matrix", "upstream", "actorcred"} {
			if strings.HasPrefix(rel, ok+string(filepath.Separator)) {
				return nil
			}
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Reveal" {
				t.Errorf("%s calls Reveal: only internal/matrix and internal/upstream may", rel)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
