//go:build windows

package platform

import (
	"os"
	"path/filepath"
	"strings"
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

func TestProxyOverrideBypassesRussianSites(t *testing.T) {
	override := buildProxyOverride("custom.example;*.RU;custom.example", true)
	rules := strings.Split(strings.ToLower(override), ";")
	seen := make(map[string]int, len(rules))
	for _, rule := range rules {
		seen[rule]++
	}
	for _, required := range []string{
		"custom.example", "*.ru", "*.xn--p1ai", "vk.com", "*.vk.com",
		"yandex.com", "*.yandex.net", "2gis.com", "*.ozonusercontent.com",
	} {
		if seen[required] != 1 {
			t.Fatalf("expected one %q rule in %q", required, override)
		}
	}
}

func TestProxyOverrideCanDisableRussianSitesBypass(t *testing.T) {
	override := strings.ToLower(buildProxyOverride("custom.example", false))
	if strings.Contains(override, "*.ru") || strings.Contains(override, "vk.com") {
		t.Fatalf("Russian bypass rules remained enabled: %q", override)
	}
	for _, required := range []string{"custom.example", "<local>", "localhost", "127.*"} {
		if !strings.Contains(override, required) {
			t.Fatalf("required local rule %q is missing from %q", required, override)
		}
	}
}
