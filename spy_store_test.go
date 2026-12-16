package skriveri_test

import (
	"context"
	"sync"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// spyStore wraps a store to count the reads the CMS makes of entries and
// to run a hook before each entry save, so a test can see how many reads a
// page costs and make an edit between a read and a write.
type spyStore struct {
	storage.Store
	mu      sync.Mutex
	queries []content.EntryQuery
	counts  int
	items   int
	// beforeSave, when set, runs before each entry save.
	beforeSave func(e *content.Entry)
	// afterQuery, when set, runs after each entry query with its result.
	afterQuery func(q content.EntryQuery, page []*content.Entry)
}

func (s *spyStore) Entries() storage.EntryRepository {
	return &spyEntries{EntryRepository: s.Store.Entries(), s: s}
}

// reset forgets what was counted.
func (s *spyStore) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries, s.counts, s.items = nil, 0, 0
}

// fullLoads counts the queries of a collection that had no limit: reads of
// the whole collection at once.
func (s *spyStore) fullLoads(collection string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, q := range s.queries {
		if q.Collection == collection && q.Limit == 0 {
			n++
		}
	}

	return n
}

// reads is how many entry queries, counts, and item counts ran.
func (s *spyStore) reads() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.queries) + s.counts + s.items
}

type spyEntries struct {
	storage.EntryRepository
	s *spyStore
}

func (r *spyEntries) Query(ctx context.Context, q content.EntryQuery) ([]*content.Entry, error) {
	r.s.mu.Lock()
	r.s.queries = append(r.s.queries, q)
	r.s.mu.Unlock()

	page, err := r.EntryRepository.Query(ctx, q)
	if r.s.afterQuery != nil && err == nil {
		r.s.afterQuery(q, page)
	}

	return page, err
}

func (r *spyEntries) Count(ctx context.Context, q content.EntryQuery) (int, error) {
	r.s.mu.Lock()
	r.s.counts++
	r.s.mu.Unlock()

	return r.EntryRepository.Count(ctx, q)
}

func (r *spyEntries) CountItems(ctx context.Context, q content.EntryQuery, field string) (map[string]int, error) {
	r.s.mu.Lock()
	r.s.items++
	r.s.mu.Unlock()

	return r.EntryRepository.CountItems(ctx, q, field)
}

func (r *spyEntries) SupportsVersionedWrites() bool {
	v, ok := r.EntryRepository.(storage.VersionedWrites)
	return ok && v.SupportsVersionedWrites()
}

func (r *spyEntries) Save(ctx context.Context, e *content.Entry) error {
	if r.s.beforeSave != nil {
		r.s.beforeSave(e)
	}

	return r.EntryRepository.Save(ctx, e)
}
