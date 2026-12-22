// Package dbtest gives tests a migrated SQLite store in a temp dir: the rules that matter live in SQL,
// so tests use the real store.
package dbtest

import (
	"os"
	"testing"
	"time"

	"schemo/internal/db"
	"schemo/internal/platform"
)

// Dir is t.TempDir for a folder a database lives in. Windows may list the files of a closed database for
// a moment after they are deleted, and t.TempDir fails the test on the "directory is not empty" that
// comes of it.
func Dir(t testing.TB) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "schemo-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		deadline := time.Now().Add(2 * time.Second)
		for {
			err := os.RemoveAll(dir)
			if err == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Errorf("removing %s: %v", dir, err)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
	return dir
}

func New(t testing.TB) *db.Store {
	t.Helper()
	store, err := db.NewStore(platform.DataDir(Dir(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return store
}
