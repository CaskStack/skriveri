package skriveri_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// Terms go to the database with skriveri:import and come back with
// skriveri:export; the taxonomy definitions, which are configuration,
// stay as they are written.
func TestTermsRoundTripThroughImportAndExport(t *testing.T) {
	t.Parallel()
	files := taxonomySite(t)
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	first := files.tagged(t, "blog", "first", "", day, "go", "cms")
	if _, err := files.cms.SaveTerm(files.ctx(), &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go", Data: map[string]any{"summary": "Small.", "content": "# Go\n\nA language."}}); err != nil {
		t.Fatal(err)
	}
	tagsYAML := filepath.Join(files.dir, "taxonomies", "tags.yaml")
	raw, err := os.ReadFile(tagsYAML)
	if err != nil {
		t.Fatal(err)
	}
	handWritten := "# Written by hand.\n" + string(raw)
	writeFile(t, files.dir, "taxonomies/tags.yaml", handWritten)

	client, cms := newCMS(t, files.dir, nil, onDatabase()...)
	db := &site{Client: client, cms: cms, dir: files.dir}
	if _, err := cms.Term(db.ctx(), "tags", "go"); err == nil {
		t.Fatal("the database starts with the term go")
	}

	var plan map[string]any
	if err := json.Unmarshal([]byte(db.Command("skriveri:import "+files.dir+" --json").AssertSuccessful().Stdout), &plan); err != nil {
		t.Fatal(err)
	}
	if plan["terms"] != float64(1) || plan["taxonomies"] != float64(0) {
		t.Errorf("import = %v, want one term and the taxonomy kept", plan)
	}
	if got, _ := os.ReadFile(tagsYAML); string(got) != handWritten {
		t.Errorf("the import rewrote taxonomies/tags.yaml:\n%s", got)
	}
	term, err := cms.Term(db.ctx(), "tags", "go")
	if err != nil || term.Title != "Go" || term.Data["summary"] != "Small." {
		t.Fatalf("imported term = %+v, %v", term, err)
	}
	if n, _ := cms.TermUsage(db.ctx(), "tags", "cms"); n != 1 {
		t.Errorf("cms is used by %d entries in the database, want 1", n)
	}

	out := filepath.Join(t.TempDir(), "export")
	var exported map[string]any
	if err := json.Unmarshal([]byte(db.Command("skriveri:export "+out+" --json").AssertSuccessful().Stdout), &exported); err != nil {
		t.Fatal(err)
	}
	if exported["taxonomies"] != float64(1) || exported["terms"] != float64(1) || exported["entries"] != float64(1) {
		t.Errorf("export = %v", exported)
	}
	back, err := flatfile.Open(out, flatfile.WithoutWatching(), flatfile.WithFieldTypes(cms.FieldTypes()))
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	if p := back.Problems(); len(p) != 0 {
		t.Fatalf("the export has problems: %v", p)
	}
	tax, err := back.Taxonomies().Find(db.ctx(), "tags")
	if err != nil || tax.Route != "/tags/{slug}" || tax.Blueprint != "tag" {
		t.Errorf("exported taxonomy = %+v, %v", tax, err)
	}
	got, err := back.Terms().Find(db.ctx(), "tags", "go")
	if err != nil || got.Title != "Go" || !reflect.DeepEqual(got.Data, term.Data) || !got.CreatedAt.Equal(term.CreatedAt) {
		t.Errorf("exported term = %+v, %v; want %+v", got, err, term)
	}
	e, err := back.Entries().Find(db.ctx(), first.ID)
	if err != nil || !reflect.DeepEqual(e.Data["topics"], first.Data["topics"]) {
		t.Errorf("exported entry topics = %v, %v", e, err)
	}
	if _, err := os.Stat(filepath.Join(out, "taxonomies", "tags", "go.md")); err != nil {
		t.Errorf("the export lacks the term file: %v", err)
	}
}
