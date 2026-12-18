package content_test

import (
	"regexp"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func schemaProp(t *testing.T, f content.Field) map[string]any {
	t.Helper()
	bp := &content.Blueprint{Handle: "p", Fields: []content.Field{f}}
	return bp.JSONSchema(content.NewFieldTypes())["properties"].(map[string]any)[f.Handle].(map[string]any)
}

func TestSchemaRequiredStringRejectsEmpty(t *testing.T) {
	p := schemaProp(t, content.Field{Handle: "t", Type: "text", Required: true})
	if p["minLength"] != 1 {
		t.Errorf("required text schema minLength = %v, want 1", p["minLength"])
	}
	p = schemaProp(t, content.Field{Handle: "t", Type: "text"})
	if _, ok := p["minLength"]; ok {
		t.Error("optional text schema must not set minLength")
	}
}

func TestSchemaAssetsPathAgreesWithValidation(t *testing.T) {
	p := schemaProp(t, content.Field{Handle: "a", Type: "assets"})
	pat, _ := p["items"].(map[string]any)["pattern"].(string)
	if pat == "" {
		t.Fatal("assets items have no pattern")
	}
	re := regexp.MustCompile(pat)
	for _, s := range []string{"images/cover.jpg", "a", "a/.keep", "a..b/c", "..a"} {
		if !content.ValidAssetPath(s) || !re.MatchString(s) {
			t.Errorf("%q: validation %v, schema %v", s, content.ValidAssetPath(s), re.MatchString(s))
		}
	}
	for _, s := range []string{"../secret.png", "/a", "a/../b", "a//b", "a/", "./a", "a/.", "a\\b", "."} {
		if content.ValidAssetPath(s) || re.MatchString(s) {
			t.Errorf("%q: validation %v, schema %v, want both false", s, content.ValidAssetPath(s), re.MatchString(s))
		}
	}
}

func TestSchemaTermsAcceptsFreeText(t *testing.T) {
	f := content.Field{Handle: "tags", Type: "terms"}
	if _, err := content.NewFieldTypes().Normalize(f, []any{"Laravel Go"}); err != nil {
		t.Fatalf("validation rejects free text: %v", err)
	}
	items := schemaProp(t, f)["items"].(map[string]any)
	if _, ok := items["pattern"]; ok {
		t.Errorf("terms items pattern %v rejects free text that validation slugifies", items["pattern"])
	}
}
