package skriveri

import (
	"encoding/json"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func TestContentFields(t *testing.T) {
	t.Parallel()
	cms := &CMS{types: content.NewFieldTypes()}
	blocks := content.Field{Handle: "blocks", Type: "replicator", Sets: []content.FieldSet{
		{Handle: "note", Fields: []content.Field{
			{Handle: "body", Type: "markdown"},
			{Handle: "day", Type: "date"},
		}},
	}}
	rows := content.Field{Handle: "rows", Type: "grid", Fields: []content.Field{blocks}}
	bp := &content.Blueprint{Fields: []content.Field{
		{Handle: "section", Type: "group", Fields: []content.Field{rows}},
		{Handle: "private", Type: "text"},
		{Handle: "bad", Type: "text"},
		{Handle: "custom", Type: "application"},
		{Handle: "featured", Type: "toggle"},
		{Handle: "photos", Type: "assets"},
	}}
	e := &content.Entry{Data: map[string]any{
		"private": "not selected", "old": "not declared",
		"bad": map[string]any{"secret": "wrong type"}, "custom": "unknown",
		"featured": false, "photos": []string{"a.jpg", "b.jpg"},
		"section": map[string]any{"extra": "old", "rows": []any{
			"bad row",
			map[string]any{"private": true, "blocks": []any{
				map[string]any{"type": "note", "body": "**Hello**", "day": "2026-01-02", "old": "secret"},
				map[string]any{"type": "note", "enabled": false, "body": "hidden"},
				map[string]any{"type": "note", "enabled": "false", "body": "bad flag"},
				map[string]any{"type": "removed", "body": "kept"},
				map[string]any{"type": "note", "enabled": true, "body": "Bye"},
			}},
		}},
	}}
	for _, tc := range []struct {
		fields []string
		want   string
	}{
		{nil, "{}"},
		{[]string{"old", "bad", "custom", "section.rows"}, "{}"},
		{[]string{"featured", "photos"}, `{"featured":false,"photos":["a.jpg","b.jpg"]}`},
		{[]string{"section", "section.*", "section.rows.0.blocks.0.body", "section.rows.blocks.note"}, "{}"},
		{[]string{"section.rows.blocks.note.body", "section.rows.blocks.note.day"}, `{"section":{"rows":[{"blocks":[{"body":"**Hello**","day":"2026-01-02","type":"note"},{"body":"Bye","type":"note"}]}]}}`},
	} {
		got, err := json.Marshal(cms.contentFields(bp, tc.fields)(e))
		if err != nil || string(got) != tc.want {
			t.Errorf("selection %q got %s, %v, want %s", tc.fields, got, err, tc.want)
		}
	}
}

type overriddenText struct{ content.FieldType }

func (overriddenText) Name() string { return "text" }

func TestContentAPIReplacedFieldType(t *testing.T) {
	t.Parallel()
	cms := &CMS{types: content.NewFieldTypes()}
	cms.cfg.FieldTypes = []content.FieldType{overriddenText{}}
	cms.types.Register(overriddenText{})
	title := content.Field{Handle: "title", Type: "text"}
	bp := &content.Blueprint{Fields: []content.Field{title, {Handle: "more", Type: "group", Fields: []content.Field{title}}}}
	e := &content.Entry{Data: map[string]any{"title": "private", "more": map[string]any{"title": "also private"}}}
	got, err := json.Marshal(cms.contentFields(bp, []string{"title", "more.title"})(e))
	if err != nil || string(got) != `{}` {
		t.Fatalf("got %s, %v", got, err)
	}
}
