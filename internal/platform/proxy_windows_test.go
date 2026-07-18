//go:build windows

package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProxySnapshotPresence(t *testing.T) {
	manager := NewProxyManager(t.TempDir())
	if manager.HasSnapshot() {
		t.Fatal("new proxy manager unexpectedly has a snapshot")
	}
	if err := os.WriteFile(manager.statePath, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !manager.HasSnapshot() {
		t.Fatalf("snapshot was not detected at %s", filepath.Base(manager.statePath))
	}
}
