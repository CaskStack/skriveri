package feature_test

import (
	"app/database/factories"
	"app/models"
	"app/tests"
	"go.laravel.com/laraveltest"
	"net/url"
	"regexp"
	"testing"
)

func TestAppearanceHostAndPreview(t *testing.T) {
	const page = "https://site.example/manage/appearance"
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_URL": "https://site.example", "SKRIVERI_APPEARANCE_EDITOR": "alice@example.test"}))
	client.Get(page).AssertForbidden()
	client.Create(factories.User, func(u *models.User) { u.Email = "alice@example.test" })
	client.WithoutRedirects().Post("https://site.example/login", url.Values{"email": {"alice@example.test"}, "password": {"password"}}).AssertRedirect("/cp")
	client.Get("https://other.example/manage/appearance").AssertForbidden()
	res := client.Get(page).AssertOK()
	token := regexp.MustCompile(`name="version" value="([a-f0-9]{64})"`).FindStringSubmatch(string(res.Body))
	if token == nil {
		t.Fatal("missing appearance version")
	}
	form := url.Values{"version": {token[1]}, "accent": {"#16605b"}, "dark_accent": {"#81d9c8"}, "measure": {"42"}, "headings": {"sans"}, "spacing": {"airy"}, "logo": {"mark"}, "icon": {"default"}, "mode": {"auto"}, "header": {"inline"}, "footer": {"stacked"}, "action": {"preview"}}
	client.Post(page, form).AssertOK().AssertSee("#16605b")
	form.Set("spacing", "unsafe")
	client.Post(page, form).AssertStatus(422)
	form.Set("version", "stale")
	form.Set("action", "apply")
	client.Post(page, form).AssertStatus(409)
}
