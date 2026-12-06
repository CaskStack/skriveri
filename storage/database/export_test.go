package database

import (
	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
)

// RunsInSQL reports whether q runs entirely in SQL (conditions, order,
// limit, and offset), rather than loading rows and finishing in memory.
func RunsInSQL(q content.EntryQuery) bool { return newPlan(db.SQLite, q).exact }
