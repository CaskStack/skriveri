//go:build ignore

// Compile the checked-out module and describe its externally importable API.
package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
)

const module = "github.com/caskstack/skriveri"

func main() {
	listing := exec.Command("go", "list", "-deps", "-export", "-f", "{{if .Export}}{{.ImportPath}} {{.Export}}{{end}}", "./...")
	listing.Stderr = os.Stderr
	out, err := listing.Output()
	if err != nil {
		panic(err)
	}
	files := map[string]string{}
	var names []string
	for line := range strings.Lines(string(out)) {
		path, file, ok := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		if !ok {
			continue
		}
		files[path] = file
		if (path == module || strings.HasPrefix(path, module+"/")) && !strings.Contains(path+"/", "/internal/") {
			names = append(names, path)
		}
	}
	if files[module] == "" {
		panic("missing Skriveri root package")
	}
	slices.Sort(names)
	digest, err := os.Create(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer digest.Close()
	imp := importer.ForCompiler(token.NewFileSet(), "gc", func(path string) (io.ReadCloser, error) { return os.Open(files[path]) })
	for _, name := range names {
		pkg, err := imp.Import(name)
		if err != nil {
			panic(err)
		}
		var b bytes.Buffer
		for _, id := range pkg.Scope().Names() {
			if token.IsExported(id) {
				describe(&b, pkg.Scope().Lookup(id))
			}
		}
		fmt.Fprintf(digest, "%x  %s\n", sha256.Sum256(b.Bytes()), name)
		fmt.Print(b.String())
	}
}

func describe(w io.Writer, obj types.Object) {
	qual := func(p *types.Package) string { return strings.Replace(p.Path(), module, "skriveri", 1) }
	prefix := qual(obj.Pkg()) + "." + obj.Name()
	line := func(s string) { fmt.Fprintln(w, prefix, s) }
	switch o := obj.(type) {
	case *types.TypeName:
		if o.IsAlias() {
			line("alias " + types.TypeString(o.Type().(*types.Alias).Rhs(), qual))
			return
		}
		t := o.Type().(*types.Named)
		for a := range t.TypeParams().TypeParams() {
			line("parameter " + a.Obj().Name() + " " + types.TypeString(a.Constraint(), qual))
		}
		switch u := t.Underlying().(type) {
		case *types.Struct:
			line(fmt.Sprintf("struct comparable=%t", types.Comparable(t)))
			for i := 0; i < u.NumFields(); i++ {
				f := u.Field(i)
				if f.Exported() {
					line(fmt.Sprintf("field %s %s embedded=%t %q", f.Name(), types.TypeString(f.Type(), qual), f.Embedded(), u.Tag(i)))
				}
			}
		case *types.Interface:
			line("interface")
			for i := 0; i < u.NumMethods(); i++ {
				m := u.Method(i)
				line(m.Name() + " " + types.TypeString(m.Type(), qual))
			}
			return
		default:
			line("type " + types.TypeString(u, qual))
		}
		methods := types.NewMethodSet(types.NewPointer(t))
		for i := 0; i < methods.Len(); i++ {
			m := methods.At(i).Obj()
			if m.Exported() {
				line(types.ObjectString(m, qual))
			}
		}
	case *types.Const:
		value := o.Val().ExactString()
		if obj.Name() == "Version" && obj.Pkg().Path() == module {
			value = "<release>"
		}
		line("const " + types.TypeString(o.Type(), qual) + " = " + value)
	default:
		line(types.ObjectString(o, qual))
	}
}
