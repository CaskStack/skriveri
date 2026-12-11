package skriveri_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// docBlueprintYAML is the blueprint of the structured site tests' "docs"
// collection: a group (with a group inside), a grid, and a replicator
// whose sets nest a group, a grid, and every kind of reference.
const docBlueprintYAML = `title: Doc
fields:
  - {handle: title, type: text, required: true}
  - {handle: intro, type: markdown}
  - handle: address
    type: group
    fields:
      - {handle: street, type: text}
      - {handle: city, type: text}
      - {handle: note, type: markdown}
      - {handle: opened, type: date}
      - handle: geo
        type: group
        fields:
          - {handle: lat, type: text}
          - {handle: lng, type: text}
  - handle: cast
    type: grid
    fields:
      - {handle: actor, type: text}
      - {handle: bio, type: markdown}
      - {handle: photo, type: assets}
  - handle: blocks
    type: replicator
    sets:
      - handle: text
        fields:
          - {handle: body, type: markdown}
      - handle: image
        fields:
          - {handle: photo, type: assets}
          - {handle: caption, type: text}
      - handle: quote
        fields:
          - {handle: words, type: textarea}
          - handle: author
            type: group
            fields:
              - {handle: name, type: text}
              - {handle: role, type: text}
      - handle: gallery
        fields:
          - handle: items
            type: grid
            fields:
              - {handle: caption, type: markdown}
              - {handle: pic, type: assets}
      - handle: more
        fields:
          - {handle: picks, type: entries, config: {collection: blog}}
          - {handle: topics, type: terms, config: {taxonomy: tags}}
          - {handle: form, type: form}
      - handle: signup
        fields:
          - {handle: form, type: form}
`

// tagBlueprintYAML is the blueprint of the tags taxonomy in the structured
// site tests.
const tagBlueprintYAML = `title: Tag
fields:
  - handle: meta
    type: group
    fields:
      - {handle: label, type: text}
      - {handle: note, type: markdown}
  - handle: sections
    type: replicator
    sets:
      - handle: text
        fields:
          - {handle: body, type: markdown}
`

// structViews are the views of the structured site tests: the page "p/NAME"
// is at /p/NAME, and shows the "docs" entry whose slug is "show", or what
// the test's own template says.
func structViews(extra map[string]string) fstest.MapFS {
	views := fstest.MapFS{
		"blocks/text.html":    {Data: []byte(`<section class="text" data-i="{{.Index}}">{{.HTML "body"}}</section>`)},
		"blocks/image.html":   {Data: []byte(`<figure data-i="{{.Index}}">{{with .Asset "photo"}}<img src="{{.URL}}" alt="">{{end}}<figcaption>{{.HTML "caption"}}</figcaption><small>{{.Entry.Title}}|{{.Owner.Slug}}|{{.Path}}</small></figure>`)},
		"blocks/quote.html":   {Data: []byte(`<blockquote>{{.Get "words"}}{{with .Group "author"}}<cite>{{.Get "name"}}, {{.Get "role"}}</cite>{{end}}</blockquote>`)},
		"blocks/gallery.html": {Data: []byte(`<div class="gallery">{{range .Rows "items"}}<i data-first="{{.First}}" data-last="{{.Last}}">{{.HTML "caption"}}{{with .Asset "pic"}}{{.Name}}{{end}}</i>{{end}}</div>`)},
		"blocks/more.html":    {Data: []byte(`<aside>{{range .Related "picks"}}<a href="{{.URL}}">{{.Title}}</a>{{end}}{{range .Terms "topics"}}<b>{{.Slug}}</b>{{end}}{{with .Form "form"}}<em>{{.Handle}}</em>{{end}}</aside>`)},
		"wide/text.html":      {Data: []byte(`<div class="wide">{{.HTML "body"}}{{with .Extra}}|{{.Compact}}{{end}}</div>`)},
		"p/blocks.html":       {Data: []byte(`{{with skriveriEntry "docs" "show"}}<main>{{skriveriBlocks (.Blocks "blocks")}}</main>{{end}}`)},
		"p/wide.html":         {Data: []byte(`{{with skriveriEntry "docs" "show"}}<main>{{skriveriBlocks (.Blocks "blocks") "wide" (dict "Compact" "yes")}}</main>{{end}}`)},
		"p/range.html":        {Data: []byte(`{{with skriveriEntry "docs" "show"}}{{range .Blocks "blocks"}}{{if eq .Type "text"}}<p class="t">{{.HTML "body"}}</p>{{else if eq .Type "image"}}<p class="i">{{.Get "caption"}}</p>{{end}}{{end}}{{end}}`)},
		"p/fields.html": {Data: []byte(`{{with skriveriEntry "docs" "show"}}
<div id="addr">{{with .Group "address"}}{{.Get "street"}}|{{.Has "street"}}|{{.Has "zip"}}|{{.HTML "note"}}|{{.HTML "street"}}|{{.Path}}|{{.First}}{{with .Group "geo"}}|geo={{.Get "lat"}},{{.Get "lng"}}|{{.Path}}{{end}}{{end}}</div>
<ul id="cast">{{range .Rows "cast"}}<li>{{.Index}}:{{.First}}:{{.Last}}:{{.Get "actor"}}:{{.HTML "bio"}}:{{with .Asset "photo"}}{{.URL}}{{end}}:{{len (.Assets "photo")}}</li>{{end}}</ul>
<ul id="blocks">{{range .Blocks "blocks"}}<li>{{.Index}}/{{.Type}}/{{.First}}/{{.Last}}/{{.Path}}</li>{{end}}</ul>
<div id="nested">{{range .Blocks "blocks"}}{{if eq .Type "quote"}}{{with .Group "author"}}{{.Get "name"}}@{{.Path}}{{end}}{{end}}{{if eq .Type "gallery"}}{{range .Rows "items"}}[{{.HTML "caption"}}{{with .Asset "pic"}}{{.Name}}{{end}}@{{.Path}}]{{end}}{{end}}{{end}}</div>
<div id="refs">{{range .Blocks "blocks"}}{{if eq .Type "more"}}{{range .Related "picks"}}rel={{.Slug}} {{end}}{{range .Terms "topics"}}term={{.Slug}} {{end}}{{with .Form "form"}}form={{.Handle}}{{end}}{{end}}{{end}}</div>
<div id="entry">{{.Has "title"}}{{.Has "nothing"}}{{.Has "address"}}</div>
{{end}}`)},
		"p/compound.html":    {Data: []byte(`<p>[{{(skriveriEntry "docs" "show").HTML "address"}}]</p>`)},
		"p/misuse.html":      {Data: []byte(`<p>[{{with (skriveriEntry "docs" "show").Group "cast"}}x{{end}}]</p>`)},
		"p/unknown.html":     {Data: []byte(`<p>[{{range (skriveriEntry "docs" "show").Rows "nope"}}x{{end}}]</p>`)},
		"p/global.html":      {Data: []byte(`{{with skriveriGlobal "landing"}}<h1>{{.HTML "intro"}}</h1>{{with .Group "address"}}<i>{{.Get "city"}}</i>{{end}}{{range .Rows "cast"}}<u>{{.Get "actor"}}</u>{{end}}{{skriveriBlocks (.Blocks "blocks")}}{{end}}`)},
		"p/nogroup.html":     {Data: []byte(`{{with skriveriGlobal "landing"}}{{with .Group "address"}}HAS{{else}}none{{end}}[{{len (.Rows "cast")}}][{{len (.Blocks "blocks")}}]{{end}}`)},
		"p/term.html":        {Data: []byte(`{{with skriveriTerm "tags" "go"}}{{with .Group "meta"}}<h2>{{.Get "label"}}</h2>{{.HTML "note"}}{{end}}{{range .Blocks "sections"}}<p class="sec">{{.HTML "body"}}</p>{{end}}{{.Has "meta"}}{{end}}`)},
		"p/missing.html":     {Data: []byte(`{{with skriveriEntry "docs" "show"}}<main>{{skriveriBlocks (.Blocks "blocks")}}</main>{{end}}`)},
		"p/badargs.html":     {Data: []byte(`{{with skriveriEntry "docs" "show"}}{{skriveriBlocks (.Blocks "blocks") 5}}{{end}}`)},
		"p/emptyblocks.html": {Data: []byte(`<main>[{{skriveriBlocks (index (list) 0)}}]</main>`)},
	}
	for name, data := range extra {
		views[name] = &fstest.MapFile{Data: []byte(data)}
	}

	return views
}

// structSite is a site with the docs collection (and the blog and its
// posts' tags), the global "landing", the tags taxonomy with nested
// fields, and structViews. Its pages are /p/NAME, for each of the views
// "p/NAME".
func structSite(t *testing.T, views fstest.MapFS, opts ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeTaxonomyConfig(t, dir)
	writeFile(t, dir, "blueprints/doc.yaml", docBlueprintYAML)
	writeFile(t, dir, "blueprints/tag.yaml", tagBlueprintYAML)
	writeFile(t, dir, "collections/docs.yaml", "title: Docs\nblueprint: doc\nroute: /docs/{slug}\n")
	writeFile(t, dir, "collections/paramdocs.yaml", "title: Param docs\nblueprint: doc\nroute: /x/{address}/{cast}/{blocks}/{slug}\n")
	writeFile(t, dir, "globals/landing.yaml", "title: Landing\nblueprint: doc\n")
	writeFile(t, dir, "forms/contact.yaml", strings.Replace(contactYAML, "connections:\n  fake:\n    - {id: conn1, label: main}\n", "", 1))

	cms := skriveri.New()
	t.Cleanup(func() { _ = cms.Close() })
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms},
		Views:    views,
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			for name := range views {
				if page, ok := strings.CutPrefix(name, "p/"); ok {
					route.View("/p/"+strings.TrimSuffix(page, ".html"), "p."+strings.TrimSuffix(page, ".html"), nil)
				}
			}
			route.Get("/docs/{slug}", skriveri.ShowPage("docs", "Docs/Show"))
			route.Get("/docs", skriveri.IndexPage("docs", "Docs/Index"))
		}},
	}, append([]laraveltest.Option{laraveltest.FakeDisk("public"), inertiaSite, laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH": dir,
		"SKRIVERI_WATCH":        "false",
		"APP_URL":               "http://example.com",
	})}, opts...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

// page returns the body of the page at /p/name.
func (s *site) page(t *testing.T, name string) string {
	t.Helper()
	res := s.Get("/p/" + name).AssertOK()

	return res.Body
}

// doc saves the docs entry "show" with data, published.
func (s *site) doc(t *testing.T, data map[string]any) *content.Entry {
	t.Helper()
	if _, ok := data["title"]; !ok {
		data["title"] = "The show"
	}

	return s.save(t, &content.Entry{Collection: "docs", Slug: "show", Status: content.StatusPublished, Data: data})
}

// mustContain fails unless body has every fragment.
func mustContain(t *testing.T, body string, fragments ...string) {
	t.Helper()
	for _, f := range fragments {
		if !strings.Contains(body, f) {
			t.Errorf("the page lacks %q:\n%s", f, body)
		}
	}
}

// mustNotContain fails if body has any fragment.
func mustNotContain(t *testing.T, body string, fragments ...string) {
	t.Helper()
	for _, f := range fragments {
		if strings.Contains(body, f) {
			t.Errorf("the page has %q:\n%s", f, body)
		}
	}
}

// showData is a docs entry with every kind of value.
func showData(t *testing.T, s *site) map[string]any {
	t.Helper()
	post := s.post(t, "other", "Other post", content.StatusPublished)
	draft := s.post(t, "hidden", "Hidden", content.StatusDraft)
	if _, err := s.cms.SaveTerm(s.ctx(), &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go"}); err != nil {
		t.Fatal(err)
	}

	return map[string]any{
		"intro": "Intro *text*",
		"address": map[string]any{
			"street": "123 <Main> Street", "city": "Oslo", "note": "A **bold** note",
			"geo": map[string]any{"lat": "59.9", "lng": "10.7"},
		},
		"cast": []any{
			map[string]any{"actor": "Mark Hamill", "bio": "Played *Luke*", "photo": []any{"images/mark.png"}},
			map[string]any{"actor": "Carrie <Fisher>"},
		},
		"blocks": []any{
			map[string]any{"type": "text", "body": "First *block*"},
			map[string]any{"type": "image", "photo": []any{"images/night.png"}, "caption": "The <Night> Manager"},
			map[string]any{"type": "signup", "enabled": false, "form": "contact"},
			map[string]any{"type": "quote", "words": "To be", "author": map[string]any{"name": "Will", "role": "Bard"}},
			map[string]any{"type": "gallery", "items": []any{
				map[string]any{"caption": "One *pic*", "pic": []any{"images/one.png"}},
				map[string]any{"caption": "Two"},
			}},
			map[string]any{"type": "more", "picks": []any{post.ID, draft.ID}, "topics": []any{"go"}, "form": "contact"},
		},
	}
}

func TestNestedValuesInTemplates(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structSite(t, structViews(nil), append([]laraveltest.Option{local}, driver...)...)
		s.doc(t, showData(t, s))

		body := s.page(t, "fields")
		mustContain(t, body,
			// A group, at depth 1 and 2.
			`<div id="addr">123 &lt;Main&gt; Street|true|false|<p>A <strong>bold</strong> note</p>`+"\n"+`|123 &lt;Main&gt; Street|address|true|geo=59.9,10.7|address.geo</div>`,
			// A grid: Index, First, Last, Markdown, assets.
			`<li>0:true:false:Mark Hamill:<p>Played <em>Luke</em></p>`+"\n"+`:http://example.com/storage/assets/images/mark.png:1</li>`,
			`<li>1:false:true:Carrie &lt;Fisher&gt;:::0</li>`,
			// The enabled blocks: the disabled signup is skipped, and
			// Index counts the rest; Path counts every set.
			`<li>0/text/true/false/blocks.0</li><li>1/image/false/false/blocks.1</li><li>2/quote/false/false/blocks.3</li><li>3/gallery/false/false/blocks.4</li><li>4/more/false/true/blocks.5</li>`,
			// Depth 2: a group in a block, a grid in a block.
			`Will@blocks.3.author`,
			`[<p>One <em>pic</em></p>`+"\n"+`one.png@blocks.4.items.0][<p>Two</p>`+"\n"+`@blocks.4.items.1]`,
			// References in a block: the draft post is left out.
			`rel=other term=go form=contact`,
			`<div id="entry">truefalsetrue</div>`,
		)
		mustNotContain(t, body, "Hidden", "rel=hidden")
	})
}

func TestRangeOverBlocksWithOneTemplate(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(nil))
	s.doc(t, showData(t, s))

	body := s.page(t, "range")
	mustContain(t, body, `<p class="t"><p>First <em>block</em></p>`, `<p class="i">The &lt;Night&gt; Manager</p>`)
}

func TestSkriveriBlocksRendersEachBlockWithItsView(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structSite(t, structViews(nil), append([]laraveltest.Option{local}, driver...)...)
		s.doc(t, showData(t, s))

		body := s.page(t, "blocks")
		mustContain(t, body,
			`<section class="text" data-i="0"><p>First <em>block</em></p>`+"\n"+`</section>`,
			// The block's data: Entry, Owner, Path; hostile text is escaped.
			`<figure data-i="1"><img src="http://example.com/storage/assets/images/night.png" alt=""><figcaption>The &lt;Night&gt; Manager</figcaption><small>The show|show|blocks.1</small></figure>`,
			`<blockquote>To be<cite>Will, Bard</cite></blockquote>`,
			`<div class="gallery"><i data-first="true" data-last="false"><p>One <em>pic</em></p>`+"\n"+`one.png</i><i data-first="false" data-last="true"><p>Two</p>`+"\n"+`</i></div>`,
			`<aside><a href="/blog/other">Other post</a><b>go</b><em>contact</em></aside>`,
		)
		// Blocks come in order, and the disabled one is not rendered.
		order := []string{`class="text"`, `<figure`, `<blockquote>`, `class="gallery"`, `<aside>`}
		last := -1
		for _, frag := range order {
			i := strings.Index(body, frag)
			if i <= last {
				t.Errorf("%s is out of order in:\n%s", frag, body)
			}
			last = i
		}
		mustNotContain(t, body, "signup")
	})
}

func TestSkriveriBlocksTakesADirectoryAndExtraData(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(nil), local)
	s.doc(t, map[string]any{"blocks": []any{map[string]any{"type": "text", "body": "Hi"}}})

	// "wide" has its own text view; the other sets have none there, and
	// the only block is a text one.
	mustContain(t, s.page(t, "wide"), `<div class="wide"><p>Hi</p>`+"\n"+`|yes</div>`)
}

func TestABlockWithoutAViewFailsLocally(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(nil), local)
	s.doc(t, map[string]any{"blocks": []any{
		map[string]any{"type": "text", "body": "Hi"},
		map[string]any{"type": "signup", "form": "contact"},
	}})

	res := s.Get("/p/missing").AssertServerError()
	mustContain(t, res.Body, "resources/views/blocks/signup.html")
}

func TestABlockWithoutAViewRendersNothingInProduction(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(nil), laraveltest.Env(map[string]string{"APP_ENV": "production"}))
	s.doc(t, map[string]any{"blocks": []any{
		map[string]any{"type": "text", "body": "Hi"},
		map[string]any{"type": "signup", "form": "contact"},
		map[string]any{"type": "text", "body": "Bye"},
	}})
	var warnings []string
	skriveri.SetWarn(s.cms, func(msg string) { warnings = append(warnings, msg) })

	for range 3 {
		body := s.page(t, "missing")
		mustContain(t, body, `<p>Hi</p>`, `<p>Bye</p>`)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "blocks/signup.html") {
		t.Errorf("warnings = %q: want one, for the missing view", warnings)
	}
	problems := s.cms.Problems(s.ctx())
	var found []string
	for _, p := range problems {
		if strings.Contains(p.Path, "blocks/signup.html") {
			found = append(found, p.Message)
		}
	}
	if len(found) != 1 || !strings.Contains(found[0], "create resources/views/blocks/signup.html") {
		t.Errorf("Problems = %+v", problems)
	}
}

func TestSkriveriBlocksRefusesWrongArguments(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(nil), local)
	s.doc(t, map[string]any{"blocks": []any{map[string]any{"type": "text", "body": "Hi"}}})

	mustContain(t, s.Get("/p/badargs").AssertServerError().Body, "directory of views")
}

func TestTextBlocksAreRenderedOncePerChange(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structSite(t, structViews(nil), append([]laraveltest.Option{local}, driver...)...)
		var blocks []any
		for i := range 30 {
			blocks = append(blocks, map[string]any{"type": "text", "body": fmt.Sprintf("Block *%d*", i)})
		}
		e := s.doc(t, map[string]any{"blocks": blocks})

		s.page(t, "blocks")
		first := skriveri.MarkdownRenders(s.cms)
		if first < 30 {
			t.Fatalf("rendered %d times for 30 blocks", first)
		}
		for range 3 {
			s.page(t, "blocks")
		}
		if got := skriveri.MarkdownRenders(s.cms); got != first {
			t.Errorf("later requests rendered Markdown again: %d, then %d", first, got)
		}

		// The entry changes: one block is new, and the page is rendered
		// again from the new values.
		e.Data["blocks"].([]any)[0].(map[string]any)["body"] = "Changed *text*"
		s.TravelTo(time.Now().Add(time.Hour))
		if _, err := s.cms.SaveEntry(s.ctx(), e); err != nil {
			t.Fatal(err)
		}
		body := s.page(t, "blocks")
		mustContain(t, body, "Changed <em>text</em>")
		if got := skriveri.MarkdownRenders(s.cms); got <= first {
			t.Errorf("a changed entry was not rendered again: %d, then %d", first, got)
		}
	})
}

func TestHostileNestedValuesAreEscaped(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(nil), local)
	s.doc(t, map[string]any{"blocks": []any{
		map[string]any{"type": "image", "caption": `<script>alert("c")</script>`},
		map[string]any{"type": "text", "body": "<script>alert('b')</script>\n\n[x](javascript:alert(1)) <b onclick=x>hi</b>"},
	}})

	for _, name := range []string{"blocks", "range"} {
		body := s.page(t, name)
		mustNotContain(t, body, "<script>", "javascript:", "<b onclick")
	}
	mustContain(t, s.page(t, "blocks"), `&lt;script&gt;alert(&#34;c&#34;)&lt;/script&gt;`)
}

func TestMismatchedDataNeverFailsAPage(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(nil), laraveltest.Env(map[string]string{"APP_ENV": "production"}))
	// A hand-edited file: every value has the wrong shape.
	st, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	e := &content.Entry{Collection: "docs", Slug: "show", Status: content.StatusPublished, Data: map[string]any{
		"title":   "Odd",
		"address": "not a group",
		"cast":    []any{"nope", map[string]any{"actor": "Real"}, 5},
		"blocks": []any{
			7,
			map[string]any{"type": "nope", "body": "x"},
			map[string]any{"type": "text", "body": 12},
			map[string]any{"type": "text", "enabled": "maybe", "body": "ok"},
			map[string]any{"type": "gallery", "items": "x"},
			map[string]any{"type": "quote", "author": []any{1}},
		},
	}}
	if err := st.Entries().Save(s.ctx(), e); err != nil {
		t.Skipf("the store refuses mismatched data (%v): the storage phase decides what it keeps", err)
	}

	body := s.page(t, "fields")
	mustContain(t, body, `<div id="addr"></div>`, `:Real:`)
	body = s.page(t, "blocks")
	mustContain(t, body, `<section class="text" data-i="1"><p>ok</p>`)
	asInertia(s.Client).Get("/docs/show").AssertOK()
}

func TestHTMLOfACompoundFieldIsAMistakeInTheTemplate(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(nil), local)
	s.doc(t, showData(t, s))
	body := s.Get("/p/compound").AssertServerError().Body
	mustContain(t, body, "Group, Rows, or Blocks")
	mustNotContain(t, body, "map[")

	// Elsewhere the page keeps working, without the compound's text.
	s = structSite(t, structViews(nil), laraveltest.Env(map[string]string{"APP_ENV": "production"}))
	s.doc(t, showData(t, s))
	body = s.Get("/p/compound").AssertOK().Body
	mustContain(t, body, "<p>[]</p>")
	mustNotContain(t, body, "map[")
}

func TestAMethodForTheWrongKindOfFieldNamesTheRightOne(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(nil), local)
	s.doc(t, showData(t, s))
	mustContain(t, s.Get("/p/misuse").AssertServerError().Body, "Rows reads")
	mustContain(t, s.Get("/p/unknown").AssertServerError().Body, `no field`)

	s = structSite(t, structViews(nil), laraveltest.Env(map[string]string{"APP_ENV": "production"}))
	s.doc(t, showData(t, s))
	mustContain(t, s.Get("/p/misuse").AssertOK().Body, "[]")
	mustContain(t, s.Get("/p/unknown").AssertOK().Body, "[]")
}

func TestGlobalsAndTermsHaveStructuredValues(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structSite(t, structViews(nil), append([]laraveltest.Option{local}, driver...)...)
		if _, err := s.cms.SaveGlobal(s.ctx(), "landing", map[string]any{
			"title":   "Landing",
			"intro":   "Welcome *home*",
			"address": map[string]any{"city": "Bergen"},
			"cast":    []any{map[string]any{"actor": "Ada"}},
			"blocks": []any{
				map[string]any{"type": "text", "body": "Global *text*"},
				map[string]any{"type": "image", "caption": "Cap", "enabled": false},
			},
		}); err != nil {
			t.Fatal(err)
		}
		body := s.page(t, "global")
		mustContain(t, body, `<h1><p>Welcome <em>home</em></p>`, `<i>Bergen</i>`, `<u>Ada</u>`, `<section class="text" data-i="0"><p>Global <em>text</em></p>`)
		mustNotContain(t, body, "Cap")

		if _, err := s.cms.SaveTerm(s.ctx(), &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go", Data: map[string]any{
			"meta":     map[string]any{"label": "The <Go> tag", "note": "A *note*"},
			"sections": []any{map[string]any{"type": "text", "body": "Section *one*"}, map[string]any{"type": "text", "enabled": false, "body": "Hidden"}},
		}}); err != nil {
			t.Fatal(err)
		}
		body = s.page(t, "term")
		mustContain(t, body, `<h2>The &lt;Go&gt; tag</h2><p>A <em>note</em></p>`, `<p class="sec"><p>Section <em>one</em></p>`, "true")
		mustNotContain(t, body, "Hidden")
	})
}

func TestInertiaPropsCarryNestedValues(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structSite(t, structViews(nil), append([]laraveltest.Option{local}, driver...)...)
		data := showData(t, s)
		data["address"].(map[string]any)["opened"] = time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		s.doc(t, data)

		res := asInertia(s.Client).Get("/docs/show").AssertOK()
		// The disabled signup is not sent, and the blocks after it keep the
		// positions the data has: html is keyed by path in the data.
		res.AssertProp("entry.data.blocks.0.type", "text").
			AssertProp("entry.data.blocks.1.type", "image").
			AssertProp("entry.data.blocks.2.type", "quote").
			AssertProp("entry.data.blocks.2.author.name", "Will").
			AssertProp("entry.data.blocks.3.type", "gallery").
			AssertProp("entry.data.blocks.4.type", "more").
			AssertProp("entry.data.cast.1.actor", "Carrie <Fisher>").
			AssertProp("entry.data.address.geo.lat", "59.9").
			AssertProp("entry.html", map[string]any{
				"intro":                    "<p>Intro <em>text</em></p>\n",
				"address.note":             "<p>A <strong>bold</strong> note</p>\n",
				"cast.0.bio":               "<p>Played <em>Luke</em></p>\n",
				"blocks.0.body":            "<p>First <em>block</em></p>\n",
				"blocks.3.items.0.caption": "<p>One <em>pic</em></p>\n",
				"blocks.3.items.1.caption": "<p>Two</p>\n",
			})
		body := res.Body
		mustNotContain(t, body, "signup", `"enabled"`)
		// A date inside a group is sent as text.
		mustContain(t, body, `"opened":"2024-05-01"`)

		// An index sends the same shape for each entry.
		asInertia(s.Client).Get("/docs").AssertOK().
			AssertProp("entries.0.data.blocks.4.type", "more").
			AssertProp("entries.0.html.intro", "<p>Intro <em>text</em></p>\n")
	})
}

func TestACompoundFieldInARouteIsNotUsed(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(nil), local)
	e := s.save(t, &content.Entry{Collection: "paramdocs", Slug: "show", Status: content.StatusPublished, Data: map[string]any{
		"title":   "P",
		"address": map[string]any{"city": "Oslo"},
		"cast":    []any{map[string]any{"actor": "A"}},
		"blocks":  []any{map[string]any{"type": "text", "body": "x"}},
	}})
	url, err := s.cms.EntryURL(context.Background(), e)
	if err != nil || url != "" {
		t.Errorf("EntryURL = %q, %v: a route naming compound fields has no URL", url, err)
	}
	// A pattern of plain values still fills.
	docs := s.save(t, &content.Entry{Collection: "docs", Slug: "plain", Status: content.StatusPublished, Data: map[string]any{"title": "T"}})
	if url, _ := s.cms.EntryURL(context.Background(), docs); url != "/docs/plain" {
		t.Errorf("EntryURL = %q", url)
	}
}

func TestEmptyStructuredValuesRenderNothing(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(nil), local)
	// The global set has never been saved.
	mustContain(t, s.page(t, "nogroup"), "none[0][0]")
}

// docSnippet returns the first fenced block of docs/rendering.md that
// starts with first, without its fence, and fails when there is none, so
// the examples in the documentation are the ones the tests run.
func docSnippet(t *testing.T, first string) string {
	t.Helper()
	doc, err := os.ReadFile("docs/rendering.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, block := range strings.Split(string(doc), "```")[1:] {
		_, body, _ := strings.Cut(block, "\n")
		if strings.HasPrefix(body, first) {
			return strings.TrimRight(body, "\n")
		}
	}
	t.Fatalf("docs/rendering.md has no code block starting with %q", first)

	return ""
}

func TestTheDocumentedStructuredContentExamplesWork(t *testing.T) {
	t.Parallel()
	pageBlueprint := docSnippet(t, "# content/blueprints/page.yaml")
	showBlueprint := docSnippet(t, "# content/blueprints/show.yaml")
	groupsAndGrids := docSnippet(t, "{{with .Entry.Group \"address\"}}")
	oneTemplate := docSnippet(t, "{{range .Entry.Blocks \"blocks\"}}")
	textView := docSnippet(t, "<!-- resources/views/blocks/text.html -->")
	imageView := docSnippet(t, "<!-- resources/views/blocks/image.html -->")
	pageLine := docSnippet(t, "{{skriveriBlocks (.Entry.Blocks \"blocks\")}}\n{{skriveriBlocks")
	pageLines := strings.Split(pageLine, "\n")
	_, textView, _ = strings.Cut(textView, "\n")
	_, imageView, _ = strings.Cut(imageView, "\n")
	_, pageBlueprint, _ = strings.Cut(pageBlueprint, "\n")
	_, showBlueprint, _ = strings.Cut(showBlueprint, "\n")

	entryPage := func(body string) string {
		return `{{with (dict "Entry" (skriveriEntry "pages" "home"))}}` + body + `{{end}}`
	}
	views := fstest.MapFS{
		"blocks/text.html":          {Data: []byte(textView)},
		"blocks/image.html":         {Data: []byte(imageView)},
		"sidebar/text.html":         {Data: []byte(`<aside>{{.HTML "body"}}</aside>`)},
		"landing/blocks/text.html":  {Data: []byte(`<div>{{.HTML "body"}}{{.Extra.Compact}}</div>`)},
		"sidebar/image.html":        {Data: []byte(`<aside>image</aside>`)},
		"landing/blocks/image.html": {Data: []byte(`<div>image</div>`)},
		"p/page.html":               {Data: []byte(entryPage(pageLines[0]))},
		"p/sidebar.html":            {Data: []byte(entryPage(`{{skriveriBlocks (.Entry.Blocks "blocks") "sidebar"}}`))},
		"p/landing.html":            {Data: []byte(entryPage(`{{skriveriBlocks (.Entry.Blocks "blocks") "landing/blocks" (dict "Compact" true)}}`))},
		"p/onetemplate.html":        {Data: []byte(entryPage(oneTemplate))},
		"p/groups.html":             {Data: []byte(`{{with (dict "Entry" (skriveriEntry "shows" "x"))}}` + groupsAndGrids + `{{end}}`)},
		"p/global.html":             {Data: []byte(``)},
	}
	if len(pageLines) != 3 || pageLines[1] != `{{skriveriBlocks (.Entry.Blocks "sidebar") "sidebar"}}` || !strings.Contains(pageLines[2], `"landing/blocks" (dict "Compact" true)`) {
		t.Fatalf("the docs' skriveriBlocks lines changed: %q", pageLines)
	}
	s := structSite(t, views, local)
	writeFile(t, s.dir, "blueprints/page.yaml", pageBlueprint)
	writeFile(t, s.dir, "blueprints/show.yaml", showBlueprint)
	writeFile(t, s.dir, "collections/pages.yaml", "title: Pages\nblueprint: page\n")
	writeFile(t, s.dir, "collections/shows.yaml", "title: Shows\nblueprint: show\n")
	reloadStore(t, s)
	s.save(t, &content.Entry{Collection: "pages", Slug: "home", Status: content.StatusPublished, Data: map[string]any{
		"title": "Home",
		"blocks": []any{
			map[string]any{"type": "text", "body": "Hello *there*"},
			map[string]any{"type": "image", "photo": []any{"images/a.png"}, "caption": "A <b>pic</b>"},
		},
	}})
	s.save(t, &content.Entry{Collection: "shows", Slug: "x", Status: content.StatusPublished, Data: map[string]any{
		"title":   "X",
		"address": map[string]any{"street": "1 Main", "city": "Oslo"},
		"cast":    []any{map[string]any{"actor": "Ada", "bio": "Wrote *code*"}},
	}})

	mustContain(t, s.page(t, "page"),
		`<section class="text"><p>Hello <em>there</em></p>`,
		`<img src="http://example.com/storage/assets/images/a.png" alt="">`,
		`<figcaption>A &lt;b&gt;pic&lt;/b&gt;</figcaption>`)
	mustContain(t, s.page(t, "sidebar"), `<aside><p>Hello <em>there</em></p>`)
	mustContain(t, s.page(t, "landing"), `<div><p>Hello <em>there</em></p>`+"\n"+`true</div>`)
	mustContain(t, s.page(t, "onetemplate"), `<section class="text"><p>Hello <em>there</em></p>`, `<img src="http://example.com/storage/assets/images/a.png" alt="">`)
	mustContain(t, s.page(t, "groups"), `<address>1 Main, Oslo</address>`, `<li>Ada<p>Wrote <em>code</em></p>`)
}

func TestAKeptSetIsSkippedWithoutALogAndAnUnexpectedShapeIsLogged(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(nil), laraveltest.Env(map[string]string{"APP_ENV": "production"}))
	var warnings []string
	skriveri.SetWarn(s.cms, func(msg string) { warnings = append(warnings, msg) })
	st, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	e := &content.Entry{Collection: "docs", Slug: "show", Status: content.StatusPublished, Data: map[string]any{
		"title": "Kept",
		"blocks": []any{
			map[string]any{"type": "text", "body": "ok"},
			map[string]any{"type": "video", "url": "https://example.com/v"},
		},
	}}
	if err := st.Entries().Save(s.ctx(), e); err != nil {
		t.Fatal(err)
	}

	body := s.page(t, "blocks")
	mustContain(t, body, "<p>ok</p>")
	mustNotContain(t, body, "video", "example.com")
	mustContain(t, s.page(t, "range"), `<p class="t">`)
	asInertia(s.Client).Get("/docs/show").AssertOK()
	if len(warnings) != 0 {
		t.Errorf("rendering a kept set logged %q, want nothing", warnings)
	}

	// A set with no type is not a kept set: it is logged.
	e.Data["blocks"] = []any{map[string]any{"body": "typeless"}}
	if err := st.Entries().Save(s.ctx(), e); err != nil {
		t.Skipf("the store refuses mismatched data: %v", err)
	}
	s.page(t, "blocks")
	if len(warnings) == 0 || !strings.Contains(warnings[0], "does not have") {
		t.Errorf("warnings = %q, want the mismatch of a set with no type", warnings)
	}
}
