// Package workingcopy keeps private snapshots identical across drivers.
package workingcopy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/caskstack/skriveri/content"
)

func check(w *content.WorkingCopy) error {
	if w == nil || w.Entry == nil || !content.ValidID(w.Entry.ID) || w.Version == "" || len(w.Version) > 128 || w.Base == "" {
		return errors.New("skriveri: working copy requires a valid entry ID, base and version of 1-128 bytes")
	}
	return nil
}

// Encode produces a private snapshot, preserving numbers and UTC times.
func Encode(w *content.WorkingCopy, expected string) ([]byte, error) {
	if err := check(w); err != nil {
		return nil, err
	}
	if w.Version == expected {
		return nil, errors.New("skriveri: use a new version for each working copy edit")
	}
	c := *w
	c.PublishAt = w.PublishAt.UTC()
	e := *w.Entry
	e.Data = content.PlainData(e.Data)
	c.Entry = &e
	return json.Marshal(c)
}

// Decode checks the key before the scheduler can act on a snapshot.
func Decode(id string, data []byte) (*content.WorkingCopy, error) {
	var w content.WorkingCopy
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&w); err != nil {
		return nil, fmt.Errorf("skriveri: reading working copy %s: %w", id, err)
	}
	if err := check(&w); err != nil {
		return nil, err
	}
	if w.Entry.ID != id || !json.Valid(data) {
		return nil, fmt.Errorf("skriveri: invalid working copy for %s", id)
	}
	w.Entry.Data = content.PlainData(w.Entry.Data)
	return &w, nil
}
