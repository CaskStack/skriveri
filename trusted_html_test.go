package skriveri_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// reviewedTrustedHTML lists the places that hand a value to a page without
// escaping: a conversion to one of html/template's trusted types, or
// goldmark's WithUnsafe. Each says why its value is safe. The key is the
// file, the function, and what it uses, and the count how often.
var reviewedTrustedHTML = map[string]struct {
	count int
	why   string
}{
	"forms_site.go attrBuilder.build template.HTMLAttr":           {1, "str escapes every value; the names are constants in the code"},
	"forms_site.go SiteFormField.HTML template.HTML":              {1, "the output of a view, which escapes its values"},
	"internal/markdown/markdown.go New html.WithUnsafe":           {1, "only when the site turns raw HTML in Markdown on"},
	"internal/markdown/markdown.go Renderer.Render template.HTML": {1, "goldmark's output, without raw HTML or dangerous links by default"},
	"starter/site/site.go ViewFuncs template.HTML":                {1, "the output of a fixed view, which escapes its values"},
	"structured_blocks_site.go CMS.blockViewFuncs template.HTML":  {1, "the output of views, which escape their values"},
	"structured_site.go siteOwner.html template.HTML":             {1, "the value is escaped in the same expression"},
}

// TestTrustedHTMLIsReviewed fails when code outside the tests starts to turn
// escaping off somewhere new. See "Untrusted content" in AGENTS.md.
func TestTrustedHTMLIsReviewed(t *testing.T) {
	t.Parallel()
	found := map[string]int{}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != "." && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "testdata") {
				return filepath.SkipDir
			}

			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		uses, err := trustedHTMLUses(path, nil)
		for _, use := range uses {
			found[filepath.ToSlash(path)+" "+use]++
		}

		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range slices.Sorted(maps.Keys(found)) {
		if got, want := found[key], reviewedTrustedHTML[key].count; got > want {
			t.Errorf("%s: used %d times, %d reviewed: this turns escaping off. Let the view escape the value, or, if it is safe, add it to reviewedTrustedHTML with the reason", key, got, want)
		}
	}
	for key, reviewed := range reviewedTrustedHTML {
		if found[key] < reviewed.count {
			t.Errorf("%s: used %d times, %d reviewed: update reviewedTrustedHTML", key, found[key], reviewed.count)
		}
	}
}

func TestTrustedHTMLUses(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		src  string
		want []string
	}{
		"conversion":      {`import "html/template"; func f(s string) any { return template.HTML(s) }`, []string{"f template.HTML"}},
		"method":          {`import "html/template"; func (x *T[K]) m(s string) any { return template.URL(s) }`, []string{"T.m template.URL"}},
		"renamed import":  {`import h "html/template"; func f(s string) any { return (h.JS)(s) }`, []string{"f template.JS"}},
		"dot import":      {`import . "html/template"; var _ = 1`, []string{"the file import of html/template with a dot"}},
		"outside a func":  {`import "html/template"; var v = template.CSS(s)`, []string{"the file template.CSS"}},
		"new type":        {`import "html/template"; type H = template.HTML`, []string{"the file type H of template.HTML"}},
		"unsafe":          {`import "github.com/yuin/goldmark/renderer/html"; func f() any { return html.WithUnsafe() }`, []string{"f html.WithUnsafe"}},
		"a type only":     {`import "html/template"; func f(h template.HTML) template.HTML { return h }`, nil},
		"another package": {`import "example.org/template"; func f(s string) any { return template.HTML(s) }`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := trustedHTMLUses("x.go", "package x; "+tc.src)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// trustedHTMLUses returns each place in a Go file that turns escaping off,
// as the function it is in and what it uses. A type declared from a trusted
// type, and a dot import of html/template, count too, since either would
// hide a conversion. src is the source, or nil to read the file.
func trustedHTMLUses(path string, src any) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var uses []string
	names := map[string]string{} // an import's name in this file: "template" or "html"
	for _, spec := range file.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, err
		}
		pkg := map[string]string{"html/template": "template", "github.com/yuin/goldmark/renderer/html": "html"}[imported]
		switch {
		case pkg == "":
		case spec.Name == nil:
			names[pkg] = pkg
		case spec.Name.Name == ".":
			uses = append(uses, fmt.Sprintf("the file import of %s with a dot", imported))
		default:
			names[spec.Name.Name] = pkg
		}
	}
	// trusted names what e refers to, or "" for anything else.
	trusted := func(e ast.Expr) string {
		sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
		if !ok {
			return ""
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok {
			return ""
		}
		switch use := names[x.Name] + "." + sel.Sel.Name; use {
		case "template.CSS", "template.HTML", "template.HTMLAttr", "template.JS", "template.JSStr", "template.Srcset", "template.URL", "html.WithUnsafe":
			return use
		}

		return ""
	}
	for _, decl := range file.Decls {
		where := "the file"
		if fn, ok := decl.(*ast.FuncDecl); ok {
			where = funcName(fn)
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if use := trusted(n.Fun); use != "" {
					uses = append(uses, where+" "+use)
				}
			case *ast.TypeSpec:
				if use := trusted(n.Type); use != "" {
					uses = append(uses, where+" type "+n.Name.Name+" of "+use)
				}
			}

			return true
		})
	}

	return uses, nil
}

// funcName returns a function's name, after its receiver's type for a
// method.
func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	recv := fn.Recv.List[0].Type
	for {
		switch e := recv.(type) {
		case *ast.StarExpr:
			recv = e.X
		case *ast.IndexExpr:
			recv = e.X
		case *ast.IndexListExpr:
			recv = e.X
		case *ast.Ident:
			return e.Name + "." + fn.Name.Name
		default:
			return fn.Name.Name
		}
	}
}
