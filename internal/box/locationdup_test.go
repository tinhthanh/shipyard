package box

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// One folder is one project: a second name for it is refused, re-adding
// the same name is not, and once the first is removed the folder can be
// added under another name.
func TestAddRefusesAFolderTwice(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	l := NewLocations(filepath.Join(t.TempDir(), "locations.json"))
	if _, err := l.Add(ctx, "acme", dir); err != nil {
		t.Fatal(err)
	}
	_, err := l.Add(ctx, "acme-2", dir+string(filepath.Separator))
	if err == nil || !strings.Contains(err.Error(), `"acme"`) {
		t.Fatalf("second name for the same folder: %v", err)
	}
	if _, err := l.Add(ctx, "acme", dir); err != nil {
		t.Fatalf("re-adding the same name: %v", err)
	}
	if err := l.Remove("acme"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Add(ctx, "acme-2", dir); err != nil {
		t.Fatalf("adding under a new name once the old one went: %v", err)
	}
	all, _ := l.List(ctx)
	if len(all) != 1 || all[0].Name != "acme-2" {
		t.Fatalf("locations = %+v", all)
	}
}
