//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStartupProfileImportIsIdempotent(t *testing.T) {
	app, err := newAppAtDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "profile.txt")
	uri := "\ufeffvless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@example.com:443?security=reality&type=tcp&sni=example.com&pbk=test-public-key&sid=0123456789abcdef#Example"
	if err := os.WriteFile(path, []byte(uri), 0600); err != nil {
		t.Fatal(err)
	}
	id, err := app.importStartupProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	again, err := app.importStartupProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	if id != again || len(app.store.Profiles()) != 1 || app.store.Settings().LastProfileID != id {
		t.Fatal("startup import duplicated or failed to select the profile")
	}
	if app.store.Settings().AutoConnect {
		t.Fatal("import changed the user's autoconnect preference")
	}
}

func TestStartupImportRejectsInvalidOrOversizedFile(t *testing.T) {
	app, err := newAppAtDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range [][]byte{[]byte("not a VLESS profile"), make([]byte, 128*1024+1)} {
		path := filepath.Join(t.TempDir(), "invalid.txt")
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := app.importStartupProfile(path); err == nil {
			t.Fatal("invalid startup file was accepted")
		}
	}
	if len(app.store.Profiles()) != 0 {
		t.Fatal("invalid input modified the profile store")
	}
}
