package skriveri_test

import (
	"errors"
	"io"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

const uploadYAML = `title: Apply
sections:
  - fields:
      - {handle: name, type: name, display: Name, required: true}
      - handle: cv
        type: upload
        display: CV
        config: {max_files: 2, extensions: [pdf, txt]}
      - {handle: wants_photo, type: toggle, display: "Photo?"}
      - handle: photo
        type: upload
        display: Photo
        config: {max_files: 1}
        if: {match: all, rules: [{field: wants_photo, is: equals, value: true}]}
`

func formFile(name, body string) skriveri.FormFile {
	return skriveri.FormFile{Name: name, Size: int64(len(body)), Open: func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(body)), nil
	}}
}

// uploadList reads an upload field's stored value.
func uploadList(t testing.TB, v any) []map[string]any {
	t.Helper()
	switch list := v.(type) {
	case []map[string]any:
		return list
	case []any:
		out := make([]map[string]any, len(list))
		for i, it := range list {
			out[i], _ = it.(map[string]any)
		}
		return out
	}
	t.Fatalf("an upload field holds %#v", v)

	return nil
}

func newUploadSite(t *testing.T, driver []laraveltest.Option) (*formSite, *skriveri.FakeUploads) {
	t.Helper()
	s := newFormSite(t, driver, formOptions{noContact: true})
	s.saveForm(t, "apply", uploadYAML)
	u := &skriveri.FakeUploads{}
	skriveri.SetUploads(s.cms, u)

	return s, u
}

func apply(s *formSite, in skriveri.FormInput) (*content.Submission, error) {
	return s.cms.SubmitForm(s.ctx(), "apply", in)
}

func TestUploadsAreCheckedThenKeptThenFinalizedInOrder(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s, u := newUploadSite(t, driver)
		sub, err := apply(s, skriveri.FormInput{
			Data:  map[string]any{"name": "Ada"},
			Files: map[string][]skriveri.FormFile{"cv": {formFile("../../etc/cv.txt", "hello")}},
		})
		if err != nil {
			t.Fatal(err)
		}
		calls := u.Recorded()
		if len(calls) != 2 || calls[0] != "keep apply/"+sub.ID+" cv cv.txt" || calls[1] != "finalize apply/"+sub.ID {
			t.Fatalf("calls = %v", calls)
		}
		list := uploadList(t, s.listed(t, "apply", skriveri.SubmissionFilter{})[0].Data["cv"])
		if len(list) != 1 {
			t.Fatalf("stored cv = %#v", list)
		}
		f := list[0]
		if f["name"] != "cv.txt" || f["type"] == "" {
			t.Errorf("stored file = %v", f)
		}
	})
}

func TestUploadRulesAreCheckedBeforeAnythingIsKept(t *testing.T) {
	s, u := newUploadSite(t, nil)
	s.cms.Config() // the config is read-only; limits come from the field and the settings
	cases := map[string]struct {
		files []skriveri.FormFile
		want  string
	}{
		"too many":         {[]skriveri.FormFile{formFile("a.txt", "a"), formFile("b.txt", "b"), formFile("c.txt", "c")}, "cv:max_files"},
		"wrong type":       {[]skriveri.FormFile{formFile("a.png", "x")}, "cv:file_type"},
		"not what it says": {[]skriveri.FormFile{formFile("a.pdf", "this is not a pdf")}, "cv:file_type"},
		"too big":          {[]skriveri.FormFile{{Name: "a.txt", Size: 1 << 40, Open: formFile("a.txt", "x").Open}}, "cv:file_size"},
	}
	for name, tc := range cases {
		_, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: map[string][]skriveri.FormFile{"cv": tc.files}})
		found := false
		for _, r := range fieldRules(err) {
			found = found || r == tc.want
		}
		if !found {
			t.Errorf("%s: %v (%v), want %s", name, err, fieldRules(err), tc.want)
		}
	}
	if calls := u.Recorded(); len(calls) != 0 {
		t.Errorf("files were kept for invalid submissions: %v", calls)
	}
	if n := len(s.listed(t, "apply", skriveri.SubmissionFilter{})); n != 0 {
		t.Errorf("%d invalid submissions kept", n)
	}
}

func TestAVisitorCannotPostAnUploadValue(t *testing.T) {
	s, u := newUploadSite(t, nil)
	_, err := apply(s, skriveri.FormInput{Data: map[string]any{
		"name": "Ada",
		"cv":   []any{map[string]any{"name": "x.txt", "size": 1, "type": "text/plain", "path": "/etc/passwd"}},
	}})
	if got := fieldRules(err); len(got) != 1 || got[0] != "cv:type" {
		t.Fatalf("err = %v (%v)", err, got)
	}
	// An empty value is nothing, and the form is accepted without files.
	if _, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada", "cv": []any{}}}); err != nil {
		t.Fatal(err)
	}
	if len(u.Recorded()) != 0 && strings.Contains(strings.Join(u.Recorded(), ","), "keep") {
		t.Errorf("calls = %v", u.Recorded())
	}
	for _, sub := range s.listed(t, "apply", skriveri.SubmissionFilter{}) {
		if _, ok := sub.Data["cv"]; ok {
			t.Errorf("a posted value was stored: %v", sub.Data["cv"])
		}
	}
}

func TestOnlyTheSeamSetsAPathAndOnlyForFilesItKept(t *testing.T) {
	s, u := newUploadSite(t, nil)
	u.Path = "form-uploads/apply"
	if _, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: map[string][]skriveri.FormFile{"cv": {formFile("cv.txt", "hi")}}}); err != nil {
		t.Fatal(err)
	}
	f := uploadList(t, s.listed(t, "apply", skriveri.SubmissionFilter{})[0].Data["cv"])[0]
	if f["path"] != "form-uploads/apply/cv.txt" {
		t.Errorf("file = %v", f)
	}
}

func TestFilesForAHiddenOrUnknownFieldAreIgnoredOrRefused(t *testing.T) {
	s, u := newUploadSite(t, nil)
	// The photo field is hidden unless wants_photo: its files are ignored.
	if _, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: map[string][]skriveri.FormFile{"photo": {formFile("p.png", "x")}}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(u.Recorded(), ","), "keep") {
		t.Errorf("a hidden field's file was kept: %v", u.Recorded())
	}
	// A key that is no upload field is refused.
	_, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: map[string][]skriveri.FormFile{"name": {formFile("p.txt", "x")}}})
	if got := fieldRules(err); len(got) != 1 || got[0] != "name:unknown" {
		t.Errorf("err = %v (%v)", err, got)
	}
}

func TestAnUploadThatCannotBeKeptFailsTheSubmissionAndKeepsNothing(t *testing.T) {
	s, u := newUploadSite(t, nil)
	u.KeepErr = errors.New("disk full")
	_, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: map[string][]skriveri.FormFile{"cv": {formFile("cv.txt", "hi")}}})
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("err = %v", err)
	}
	if n := len(s.listed(t, "apply", skriveri.SubmissionFilter{})); n != 0 {
		t.Errorf("%d submissions kept", n)
	}
}

func TestWithoutAnUploadsDiskFilesAreRefusedSayingSo(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true, env: map[string]string{"SKRIVERI_FORMS_UPLOADS_DISK": "nowhere"}})
	s.saveForm(t, "apply", uploadYAML)
	_, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: map[string][]skriveri.FormFile{"cv": {formFile("cv.txt", "hi")}}})
	if !errors.Is(err, skriveri.ErrUploadsUnavailable) || !strings.Contains(err.Error(), "SKRIVERI_FORMS_UPLOADS_DISK") {
		t.Fatalf("err = %v", err)
	}
	// A submission without files is taken as always.
	if _, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}}); err != nil {
		t.Fatal(err)
	}
}

func TestPruneAndDeleteAskTheUploadsSeamToCleanUp(t *testing.T) {
	s, u := newUploadSite(t, nil)
	if _, err := s.cms.PruneSubmissions(s.ctx(), "apply"); err != nil {
		t.Fatal(err)
	}
	if _, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.cms.DeleteForm(s.ctx(), "apply", true); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(u.Recorded(), ",")
	if !strings.Contains(got, "expire apply") || !strings.Contains(got, "discardForm apply") {
		t.Errorf("calls = %s", got)
	}
}

func TestVisitorsNeverUploadActiveContentWhateverTheAssetExtensionsAre(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true, configure: func(c *skriveri.Config) {
			c.AssetExtensions = append(c.AssetExtensions, "svg", "html", "js", "php")
		}})
		s.saveForm(t, "any", "fields:\n  - {handle: file, type: upload, config: {max_files: 3}}\n")
		u := &skriveri.FakeUploads{}
		skriveri.SetUploads(s.cms, u)
		for _, name := range []string{"logo.svg", "page.html", "x.js", "shell.php"} {
			_, err := s.cms.SubmitForm(s.ctx(), "any", skriveri.FormInput{Files: map[string][]skriveri.FormFile{"file": {formFile(name, "<svg/>")}}})
			var verr *content.ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("%s: err = %v", name, err)
			}
			msg := verr.Error()
			if got := fieldRules(err); len(got) == 0 || got[0] != "file:file_type" || strings.Contains(msg, "svg,") || !strings.Contains(msg, "pdf") {
				t.Errorf("%s: rules %v, message %s", name, got, msg)
			}
		}
		if calls := u.Recorded(); len(calls) != 0 {
			t.Errorf("files were kept: %v", calls)
		}
	})
}

func TestAFormThatListsActiveContentExtensionsIsRefused(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true})
	f := parseForm(t, "bad", "fields:\n  - {handle: file, type: upload, config: {extensions: [pdf, svg]}}\n")
	err := s.cms.SaveForm(s.ctx(), f, true)
	if err == nil || !strings.Contains(err.Error(), `"svg"`) || !strings.Contains(err.Error(), "active content") {
		t.Fatalf("SaveForm = %v", err)
	}
}
