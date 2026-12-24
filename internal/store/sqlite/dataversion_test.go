package sqlite

import (
	"context"
	"path/filepath"
	"testing"
)

func TestDataVersionChangesOnExternalWrite(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	a, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	before, err := a.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err := b.CreateProject(ctx, "External")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.CreateTodo(ctx, p.ID, "", "from cli"); err != nil {
		t.Fatal(err)
	}
	after, err := a.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after == before {
		t.Fatalf("data_version did not change after external write: %d", after)
	}
}
