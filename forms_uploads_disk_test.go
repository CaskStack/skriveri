package skriveri_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"

	"github.com/caskstack/skriveri"
)

const applyYAML = `title: Apply
fields:
  - {handle: name, type: name, display: Name, required: true}
  - handle: cv
    type: upload
    display: CV
    config: {max_files: 2, extensions: [pdf, txt], store: true, folder: applications}
  - handle: note
    type: upload
    display: Note
    config: {extensions: [txt]}
connections:
  email:
    - {id: hr, to: hr@example.com, attachments: true}
`

func newDiskUploadSite(t *testing.T, driver []laraveltest.Option, env map[string]string) (*formSite, *mailtest.Fake, *[]string) {
	t.Helper()
	s := newFormSite(t, driver, formOptions{noContact: true, env: env, with: []laraveltest.Option{laraveltest.FakeDisk("local")}})
	var warnings []string
	skriveri.SetWarn(s.cms, func(msg string) { warnings = append(warnings, msg) })
	s.saveForm(t, "apply", applyYAML)

	return s, mailtest.New(s.Client), &warnings
}

func files(pairs ...string) map[string][]skriveri.FormFile {
	out := map[string][]skriveri.FormFile{}
	for i := 0; i+2 < len(pairs)+1; i += 3 {
		out[pairs[i]] = append(out[pairs[i]], formFile(pairs[i+1], pairs[i+2]))
	}

	return out
}

func TestUploadsAreKeptOnAPrivateDiskUnderSafeNames(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s, _, warnings := newDiskUploadSite(t, driver, nil)
		sub, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: files("note", "../../Évil Name.txt", "a note", "cv", "My CV.txt", "my cv")})
		if err != nil {
			t.Fatal(err)
		}
		dir := skriveri.UploadsPath(s.cms, "apply", sub.ID)
		if dir == "" || !strings.HasSuffix(dir, "/apply/"+sub.ID) || !strings.HasPrefix(dir, "skriveri/form-uploads/") {
			t.Fatalf("dir = %q", dir)
		}
		// The cv comes first in the form, so it is file 1.
		disk := s.Disk("local")
		disk.AssertContents(dir+"/1-my-cv.txt", "my cv")
		disk.AssertContents(dir+"/2-evil-name.txt", "a note")
		if len(*warnings) != 0 {
			t.Errorf("warnings = %q", *warnings)
		}
		note := uploadList(t, sub.Data["note"])
		if note[0]["name"] != "Évil Name.txt" || note[0]["size"] != int64(6) || note[0]["type"] != "text/plain" {
			t.Errorf("note value = %v", note)
		}
		if _, ok := note[0]["path"]; ok {
			t.Errorf("a file that is not stored has a path: %v", note)
		}
	})
}

func TestAFieldThatStoresMovesItsFilesIntoTheAssetsWithoutOverwriting(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s, _, warnings := newDiskUploadSite(t, driver, nil)
		for i, body := range []string{"first", "second"} {
			sub, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: files("cv", "Résumé.txt", body)})
			if err != nil {
				t.Fatal(err)
			}
			want := "applications/resume.txt"
			if i == 1 {
				want = "applications/resume-2.txt"
			}
			cv := uploadList(t, sub.Data["cv"])
			if cv[0]["path"] != want {
				t.Fatalf("cv value = %v, want path %s", cv, want)
			}
			s.Disk("public").AssertContents("assets/"+want, body)
		}
		var kept []string
		for _, x := range s.listed(t, "apply", skriveri.SubmissionFilter{}) {
			kept = append(kept, uploadList(t, x.Data["cv"])[0]["path"].(string))
		}
		slices.Sort(kept)
		if !slices.Equal(kept, []string{"applications/resume-2.txt", "applications/resume.txt"}) {
			t.Errorf("the stored submissions hold the paths %v", kept)
		}
		if len(*warnings) != 0 {
			t.Errorf("warnings = %q", *warnings)
		}
	})
}

func TestEmailsAttachTheUploadedFiles(t *testing.T) {
	s, emails, warnings := newDiskUploadSite(t, nil, nil)
	if _, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: files("cv", "cv.txt", "my cv", "note", "n.txt", "a note")}); err != nil {
		t.Fatal(err)
	}
	if len(*warnings) != 0 {
		t.Fatalf("warnings = %q", *warnings)
	}
	sent := emails.Emails()
	if len(sent) != 1 || len(sent[0].Attachments) != 2 {
		t.Fatalf("sent %d emails: %+v", len(sent), sent)
	}
}

func TestDeletingASubmissionOrAFormDeletesItsTemporaryFiles(t *testing.T) {
	s, _, _ := newDiskUploadSite(t, nil, nil)
	sub, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: files("note", "n.txt", "x")})
	if err != nil {
		t.Fatal(err)
	}
	dir := skriveri.UploadsPath(s.cms, "apply", sub.ID)
	s.Disk("local").AssertExists(dir + "/1-n.txt")
	if err := s.cms.DeleteSubmission(s.ctx(), "apply", sub.ID); err != nil {
		t.Fatal(err)
	}
	s.Disk("local").AssertMissing(dir + "/1-n.txt")

	sub, err = apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: files("note", "n.txt", "x")})
	if err != nil {
		t.Fatal(err)
	}
	dir = skriveri.UploadsPath(s.cms, "apply", sub.ID)
	if err := s.cms.DeleteForm(s.ctx(), "apply", true); err != nil {
		t.Fatal(err)
	}
	s.Disk("local").AssertMissing(dir + "/1-n.txt")
}

func TestPruningDeletesFilesOlderThanADay(t *testing.T) {
	s, _, _ := newDiskUploadSite(t, nil, nil)
	sub, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: files("note", "n.txt", "x")})
	if err != nil {
		t.Fatal(err)
	}
	dir := skriveri.UploadsPath(s.cms, "apply", sub.ID)
	s.Travel(23 * time.Hour)
	if res, err := s.cms.PruneSubmissions(s.ctx(), "apply"); err != nil || res.Uploads != 0 {
		t.Fatalf("prune after 23 hours = %+v, %v", res, err)
	}
	s.Disk("local").AssertExists(dir + "/1-n.txt")
	s.Travel(2 * time.Hour)
	res, err := s.cms.PruneSubmissions(s.ctx(), "apply")
	if err != nil || res.Uploads != 1 {
		t.Fatalf("prune after 25 hours = %+v, %v", res, err)
	}
	s.Disk("local").AssertMissing(dir + "/1-n.txt")
}

func TestAPublicUploadsDiskIsRefusedAndReported(t *testing.T) {
	s, _, _ := newDiskUploadSite(t, nil, map[string]string{"SKRIVERI_FORMS_UPLOADS_DISK": "public"})
	_, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: files("note", "n.txt", "x")})
	if !errors.Is(err, skriveri.ErrUploadsUnavailable) || !strings.Contains(err.Error(), "use a private disk") {
		t.Fatalf("err = %v", err)
	}
	var found bool
	for _, p := range s.cms.Problems(s.ctx()) {
		if p.Kind == skriveri.ProblemInvalid && strings.Contains(p.Message, "public URLs") && strings.Contains(p.Message, "private disk") {
			found = true
		}
	}
	if !found {
		t.Errorf("problems: %s", problemsText(s))
	}
}

func TestAMissingUploadsDiskIsReported(t *testing.T) {
	s, _, _ := newDiskUploadSite(t, nil, map[string]string{"SKRIVERI_FORMS_UPLOADS_DISK": "nowhere"})
	if text := problemsText(s); !strings.Contains(text, `no storage disk named "nowhere"`) {
		t.Errorf("problems: %s", text)
	}
	// With the default disk, nothing is reported.
	ok, _, _ := newDiskUploadSite(t, nil, nil)
	if text := problemsText(ok); strings.Contains(text, "uploads") {
		t.Errorf("problems: %s", text)
	}
}

func TestAFileLargerThanItSaidIsRefusedAndNothingIsLeft(t *testing.T) {
	s, _, _ := newDiskUploadSite(t, nil, map[string]string{"SKRIVERI_FORMS_UPLOAD_MAX_SIZE": "10"})
	liar := skriveri.FormFile{Name: "n.txt", Size: 3, Open: func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(strings.Repeat("x", 100))), nil
	}}
	_, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: map[string][]skriveri.FormFile{"note": {liar}}})
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("err = %v", err)
	}
	if n := len(s.listed(t, "apply", skriveri.SubmissionFilter{})); n != 0 {
		t.Errorf("%d submissions kept", n)
	}
}

func TestRandomNamesKeepAFilesPublicURLFromBeingGuessed(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true, with: []laraveltest.Option{laraveltest.FakeDisk("local")}})
		s.saveForm(t, "apply", strings.Replace(applyYAML, "store: true,", "store: true, random_names: true,", 1))
		var paths []string
		for range 2 {
			sub, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: files("cv", "Résumé.txt", "x")})
			if err != nil {
				t.Fatal(err)
			}
			p, _ := uploadList(t, sub.Data["cv"])[0]["path"].(string)
			if !regexp.MustCompile(`^applications/[0-9a-f]{16}-resume\.txt$`).MatchString(p) {
				t.Fatalf("path = %q", p)
			}
			s.Disk("public").AssertContents("assets/"+p, "x")
			paths = append(paths, p)
		}
		if paths[0] == paths[1] {
			t.Errorf("two files share the path %q", paths[0])
		}
	})
}

// noAssets is an extension that lets nobody upload assets.
type noAssets struct{}

func (noAssets) ExtensionName() string { return "no-assets" }

func (noAssets) Authorize(_ context.Context, a skriveri.Ability) error {
	if a.Kind == skriveri.AbilityAssets || a.Kind == skriveri.AbilityAssetFolders {
		return &skriveri.ForbiddenError{Permission: "upload assets", Action: a.Action}
	}

	return nil
}

func TestAVisitorsFilesAreStoredEvenWhereTheActorMayNotUploadAssets(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true, exts: []skriveri.Extension{noAssets{}}, with: []laraveltest.Option{laraveltest.FakeDisk("local")}})
	s.saveForm(t, "apply", applyYAML)
	ctx := skriveri.WithActor(s.ctx(), skriveri.Actor{ID: "1"})
	sub, err := s.cms.SubmitForm(ctx, "apply", skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: files("cv", "cv.txt", "x")})
	if err != nil {
		t.Fatal(err)
	}
	if got := uploadList(t, sub.Data["cv"]); got[0]["path"] != "applications/cv.txt" {
		t.Errorf("value = %v", got)
	}
	// Uploading assets by hand is still refused.
	if _, err := s.cms.StoreAsset(ctx, "", "x.txt", strings.NewReader("x")); err == nil {
		t.Error("an actor who may not upload assets uploaded one")
	}
}

const keepsNothingYAML = `title: Quick
store: false
fields:
  - {handle: name, type: name, display: Name}
  - {handle: note, type: upload, display: Note, config: {extensions: [txt]}}
connections:
  email:
    - {id: ops, to: ops@example.com, attachments: true}
`

func TestDeletingAFormThatStoresNothingDeletesItsTemporaryFiles(t *testing.T) {
	s, _, _ := newDiskUploadSite(t, nil, nil)
	s.saveForm(t, "quick", keepsNothingYAML)
	sub, err := s.cms.SubmitForm(s.ctx(), "quick", skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: files("note", "n.txt", "x")})
	if err != nil {
		t.Fatal(err)
	}
	dir := skriveri.UploadsPath(s.cms, "quick", sub.ID)
	s.Disk("local").AssertExists(dir + "/1-n.txt")
	if err := s.cms.DeleteForm(s.ctx(), "quick", false); err != nil {
		t.Fatal(err)
	}
	s.Disk("local").AssertMissing(dir + "/1-n.txt")
}

func TestPruningDeletesTheOldFilesOfFormsThatNoLongerExist(t *testing.T) {
	s, _, _ := newDiskUploadSite(t, nil, nil)
	s.saveForm(t, "quick", keepsNothingYAML)
	sub, err := s.cms.SubmitForm(s.ctx(), "quick", skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: files("note", "n.txt", "x")})
	if err != nil {
		t.Fatal(err)
	}
	dir := skriveri.UploadsPath(s.cms, "quick", sub.ID)
	// The form's file is removed behind the service layer's back.
	store, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Forms().Delete(s.ctx(), "quick"); err != nil {
		t.Fatal(err)
	}
	s.Travel(23 * time.Hour)
	if _, err := s.cms.PruneSubmissions(s.ctx(), ""); err != nil {
		t.Fatal(err)
	}
	s.Disk("local").AssertExists(dir + "/1-n.txt")
	s.Travel(2 * time.Hour)
	res, err := s.cms.PruneSubmissions(s.ctx(), "")
	if err != nil || res.Uploads != 1 {
		t.Fatalf("prune = %+v, %v", res, err)
	}
	s.Disk("local").AssertMissing(dir + "/1-n.txt")
}

// twoStoredYAML has two upload fields, cv then letter, that store their
// files when store is true, and sends to the flaky connector.
const twoStoredYAML = `title: Two stored
fields:
  - {handle: name, type: name, display: Name, required: true}
  - handle: cv
    type: upload
    display: CV
    config: {extensions: [txt], store: %[1]s, folder: cvs}
  - handle: letter
    type: upload
    display: Letter
    config: {extensions: [txt], store: %[1]s, folder: letters}
connections:
  flaky:
    - {id: only, label: a}
`

func TestFilesMovedBeforeAFieldThatFailsAreNotMovedAgain(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		flaky := newFakeConnector("flaky")
		s := newFormSite(t, driver, formOptions{noContact: true, with: []laraveltest.Option{laraveltest.FakeDisk("local")}, configure: func(cfg *skriveri.Config) {
			cfg.FormConnectors = append(cfg.FormConnectors, flaky)
		}})
		skriveri.SetWarn(s.cms, func(string) {})
		// Kept, not finalized: the connection is down, and no field
		// stores yet.
		s.saveForm(t, "two-stored", fmt.Sprintf(twoStoredYAML, "false"))
		flaky.fail = errors.New("down")
		sub, err := s.cms.SubmitForm(s.ctx(), "two-stored", skriveri.FormInput{
			Data:  map[string]any{"name": "Ada"},
			Files: files("cv", "cv.txt", "my cv", "letter", "letter.txt", "my letter"),
		})
		if err != nil {
			t.Fatal(err)
		}
		flaky.fail = nil
		// Both fields store now, and the letter's file is gone, so each
		// redelivery moves the cv and fails on the letter.
		if err := s.cms.SaveForm(s.ctx(), parseForm(t, "two-stored", fmt.Sprintf(twoStoredYAML, "true")), false); err != nil {
			t.Fatal(err)
		}
		dir := skriveri.UploadsPath(s.cms, "two-stored", sub.ID)
		if err := s.Disk("local").Delete(s.ctx(), dir+"/2-letter.txt"); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := s.cms.RedeliverSubmission(s.ctx(), "two-stored", sub.ID); err == nil {
				t.Fatal("a redelivery whose letter is gone succeeded")
			}
		}
		public := s.Disk("public")
		public.AssertContents("assets/cvs/cv.txt", "my cv")
		public.AssertMissing("assets/cvs/cv-2.txt")
		stored, err := s.cms.Submission(s.ctx(), "two-stored", sub.ID)
		if err != nil {
			t.Fatal(err)
		}
		if cv := uploadList(t, stored.Data["cv"]); cv[0]["path"] != "cvs/cv.txt" {
			t.Errorf("the cv's path was not kept: %v", cv)
		}
		if stored.FinalizedAt != nil || len(flaky.deliveries()) != 0 {
			t.Errorf("delivered without the letter: %+v", stored)
		}
	})
}

func TestPruningKeepsTheFilesOfSubmissionsNotFinalized(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		flaky := newFakeConnector("flaky")
		s := newFormSite(t, driver, formOptions{noContact: true, with: []laraveltest.Option{laraveltest.FakeDisk("local")}, configure: func(cfg *skriveri.Config) {
			cfg.FormConnectors = append(cfg.FormConnectors, flaky)
		}})
		skriveri.SetWarn(s.cms, func(string) {})
		s.saveForm(t, "two-stored", fmt.Sprintf(twoStoredYAML, "false"))
		flaky.fail = errors.New("down")
		sub, err := s.cms.SubmitForm(s.ctx(), "two-stored", skriveri.FormInput{
			Data:  map[string]any{"name": "Ada"},
			Files: files("cv", "cv.txt", "my cv"),
		})
		if err != nil {
			t.Fatal(err)
		}
		dir := skriveri.UploadsPath(s.cms, "two-stored", sub.ID)
		// Another submission, finalized, whose files are due to go.
		flaky.fail = nil
		done, err := s.cms.SubmitForm(s.ctx(), "two-stored", skriveri.FormInput{
			Data:  map[string]any{"name": "Grace"},
			Files: files("cv", "cv.txt", "her cv"),
		})
		if err != nil || done.FinalizedAt == nil {
			t.Fatalf("SubmitForm = %+v, %v", done, err)
		}

		// A day later the prune leaves the files of the one not finalized,
		// so a late redelivery still has them.
		s.Travel(25 * time.Hour)
		res, err := s.cms.PruneSubmissions(s.ctx(), "two-stored")
		if err != nil || res.Uploads != 1 {
			t.Fatalf("prune = %+v, %v; want the finalized submission's one file deleted", res, err)
		}
		s.Disk("local").AssertMissing(skriveri.UploadsPath(s.cms, "two-stored", done.ID) + "/1-cv.txt")
		s.Disk("local").AssertContents(dir+"/1-cv.txt", "my cv")
		// The field stores now, so the redelivery moves the file into
		// the assets.
		if err := s.cms.SaveForm(s.ctx(), parseForm(t, "two-stored", fmt.Sprintf(twoStoredYAML, "true")), false); err != nil {
			t.Fatal(err)
		}
		got, err := s.cms.RedeliverSubmission(s.ctx(), "two-stored", sub.ID)
		if err != nil || got.FinalizedAt == nil {
			t.Fatalf("a late redelivery = %+v, %v", got, err)
		}
		s.Disk("public").AssertContents("assets/cvs/cv.txt", "my cv")

		// Finalized, its files go with the next prune.
		res, err = s.cms.PruneSubmissions(s.ctx(), "two-stored")
		if err != nil || res.Uploads != 1 {
			t.Fatalf("prune after the redelivery = %+v, %v", res, err)
		}
		s.Disk("local").AssertMissing(dir + "/1-cv.txt")
	})
}

func TestASubmissionThatCannotBeClaimedStoresItsFilesInTheAssets(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		// The cache that holds the claims does not answer.
		s, _, _ := newDiskUploadSite(t, driver, map[string]string{
			"CACHE_STORE": "redis",
			"REDIS_URL":   "redis://127.0.0.1:1?dial_timeout=50ms&max_retries=-1",
		})
		sub, err := apply(s, skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: files("cv", "cv.txt", "my cv", "note", "n.txt", "a note")})
		if err != nil {
			t.Fatal(err)
		}
		stored, err := s.cms.Submission(s.ctx(), "apply", sub.ID)
		if err != nil || stored.FinalizedAt != nil {
			t.Fatalf("stored = %+v, %v; want kept, not finalized", stored, err)
		}
		if cv := uploadList(t, stored.Data["cv"]); cv[0]["path"] != "applications/cv.txt" {
			t.Fatalf("the cv was not moved to the assets: %v", cv)
		}
		s.Disk("public").AssertContents("assets/applications/cv.txt", "my cv")

		// The note, which no field stores, stays for the redelivery's
		// connections however late it comes.
		dir := skriveri.UploadsPath(s.cms, "apply", sub.ID)
		s.Travel(25 * time.Hour)
		if _, err := s.cms.PruneSubmissions(s.ctx(), "apply"); err != nil {
			t.Fatal(err)
		}
		s.Disk("local").AssertContents(dir+"/2-n.txt", "a note")
	})
}
