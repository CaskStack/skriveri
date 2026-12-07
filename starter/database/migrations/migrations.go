// Package migrations creates the database's tables: users and sessions,
// the cache (which the sign-in throttle uses), and the queue. Skriveri adds
// its own migration, for the database driver's skriveri_entries table.
package migrations

import "go.laravel.com/db"

// All is the application's migrations, in the order they run.
var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
}
