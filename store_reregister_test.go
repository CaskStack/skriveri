package skriveri_test

import (
	"context"
	"errors"
	"testing"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
)

// A second Register with another content path opens the store again
// instead of keeping the one the first Register's path opened.
func TestRegisterAgainWithAnotherContentPathReopensTheStore(t *testing.T) {
	t.Parallel()
	first, second := t.TempDir(), t.TempDir()
	writeConfig(t, first)
	writeFile(t, second, "collections/other.yaml", "title: Other\n")
	writeFile(t, second, "blueprints/other.yaml", "fields: []\n")

	cms := skriveri.New()
	t.Cleanup(func() { _ = cms.Close() })
	boot := func(dir string) *laraveltest.Client {
		return laraveltest.New(t, laravel.Options{Packages: []laravel.Package{cms}}, local,
			laraveltest.Env(map[string]string{"SKRIVERI_CONTENT_PATH": dir, "SKRIVERI_WATCH": "false"}))
	}
	c1 := boot(first)
	if cols, err := cms.Collections(c1.Context()); err != nil || len(cols) != 2 {
		t.Fatalf("first: %v %v", cols, err)
	}
	c2 := boot(second)
	cols, err := cms.Collections(c2.Context())
	if err != nil || len(cols) != 1 || cols[0].Handle != "other" {
		t.Fatalf("second Register kept the first store: %v %v", cols, err)
	}
}

// failingCollections fails every save.
type failingCollections struct{ storage.CollectionRepository }

func (failingCollections) Save(context.Context, *content.Collection) error {
	return errors.New("disk full")
}

type failingGlobalSets struct{ storage.GlobalSetRepository }

func (failingGlobalSets) Save(context.Context, *content.GlobalSet) error {
	return errors.New("disk full")
}

type failingStore struct{ storage.Store }

func (s failingStore) Collections() storage.CollectionRepository {
	return failingCollections{s.Store.Collections()}
}
func (s failingStore) GlobalSets() storage.GlobalSetRepository {
	return failingGlobalSets{s.Store.GlobalSets()}
}

func TestCreateCollectionAndGlobalRollBackTheBlueprint(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	ff, err := flatfile.Open(dir, flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	client, cms := newCMS(t, dir, func(cfg *skriveri.Config) { cfg.Store = failingStore{ff} }, local)
	ctx := client.Context()

	if err := cms.CreateCollection(ctx, &content.Collection{Handle: "news"}, &content.Blueprint{Handle: "news"}); err == nil {
		t.Fatal("CreateCollection did not fail")
	}
	if _, err := ff.Blueprints().Find(ctx, "news"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("blueprint left behind after a failed CreateCollection: %v", err)
	}
	if err := cms.CreateGlobal(ctx, &content.GlobalSet{Handle: "footer"}, &content.Blueprint{Handle: "footer"}); err == nil {
		t.Fatal("CreateGlobal did not fail")
	}
	if _, err := ff.Blueprints().Find(ctx, "footer"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("blueprint left behind after a failed CreateGlobal: %v", err)
	}
}

// valueStore cannot be compared with ==.
type valueStore struct {
	storage.Store
	tags []string
}

// wrappedStore has a comparable type, but its value is not comparable when
// the store it wraps is a valueStore.
type wrappedStore struct {
	storage.Store
}

// A supplied store whose value is not comparable must not panic a second
// Register; it counts as a changed store.
func TestRegisterAgainWithAnUncomparableStoreDoesNotPanic(t *testing.T) {
	t.Parallel()
	for name, store := range map[string]func(storage.Store) storage.Store{
		"uncomparable type": func(ff storage.Store) storage.Store { return valueStore{Store: ff, tags: []string{"a"}} },
		"comparable wrapper of an uncomparable value": func(ff storage.Store) storage.Store {
			return wrappedStore{Store: valueStore{Store: ff, tags: []string{"a"}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			registerTwice(t, store)
		})
	}
}

func registerTwice(t *testing.T, store func(storage.Store) storage.Store) {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	ff, err := flatfile.Open(dir, flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ff.Close() })
	cms := skriveri.New(func(cfg *skriveri.Config) { cfg.Store = store(ff) })
	t.Cleanup(func() { _ = cms.Close() })
	env := laraveltest.Env(map[string]string{"SKRIVERI_CONTENT_PATH": dir, "SKRIVERI_WATCH": "false"})
	for range 2 {
		c := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{cms}}, local, env)
		if _, err := cms.Collections(c.Context()); err != nil {
			t.Fatal(err)
		}
	}
}
