package skriveri_test

import (
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
)

func TestStaticCacheScheduledChange(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := publicSite(t, blogRoutes(skriveri.StaticCache(time.Hour)), driver...)
		s.TravelTo(day)
		e := dated(s, t, "walk", "Before", "", day, nil)
		const path = "/blog/walk"
		s.NewBrowser().Get(path).AssertOK().AssertHeader("X-Skriveri-Cache", "MISS").AssertSee("Before")
		draft := e.Clone()
		draft.Data["title"] = "After"
		due := day.Add(time.Minute)
		if _, err := s.cms.SaveWorkingCopy(s.ctx(), draft, s.cms.WorkingCopyBase(e), due); err != nil {
			t.Fatal(err)
		}
		s.NewBrowser().Get(path).AssertOK().AssertHeader("X-Skriveri-Cache", "HIT").AssertSee("Before").AssertDontSee("After")
		s.TravelTo(due)
		if n, err := s.cms.PublishDue(s.ctx()); n != 1 || err != nil {
			t.Fatalf("published %d, %v", n, err)
		}
		s.NewBrowser().Get(path).AssertOK().AssertHeader("X-Skriveri-Cache", "MISS").AssertSee("After").AssertDontSee("Before")
	})
}

func TestStaticCacheAssetChanges(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		paths := []string{"intro.txt", "guide.txt"}
		data := skriveri.WithData(func(r *web.Request) (map[string]any, error) {
			files, err := skriveri.From(r).LookupAssets(r, paths)
			if err != nil {
				return nil, err
			}
			note := "No attachment"
			for _, path := range paths {
				if a := files[path]; a != nil {
					note = a.Name + " " + a.Caption
				}
			}
			return map[string]any{"note": note}, nil
		})
		s := publicSite(t, blogRoutes(skriveri.StaticCache(time.Hour), data), append(driver, laraveltest.FakeDisk("public"))...)
		dated(s, t, "walk", "Walk", "", day, nil)
		check := func(err error, want string) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
			for _, state := range []string{"MISS", "HIT"} {
				s.NewBrowser().Get("/blog/walk").AssertOK().AssertHeader("X-Skriveri-Cache", state).AssertSee(want)
			}
		}
		ctx := s.ctx()
		check(nil, "No attachment")
		_, err := s.cms.StoreAsset(ctx, "", paths[0], strings.NewReader("example"))
		check(err, "intro.txt")
		_, err = s.cms.SetAssetMetadata(ctx, paths[0], "", "Walk map")
		check(err, "intro.txt Walk map")
		_, err = s.cms.MoveAsset(ctx, paths[0], paths[1])
		check(err, "guide.txt Walk map")
		check(s.cms.DeleteAsset(ctx, paths[1]), "No attachment")
	})
}
