package model

import "testing"

func TestSettingsValidation(t *testing.T) {
	settings := DefaultSettings()
	if err := settings.Validate(); err != nil {
		t.Fatalf("defaults must be valid: %v", err)
	}
	settings.DoHURL = "http://dns.example/dns-query"
	if err := settings.Validate(); err == nil {
		t.Fatal("plain HTTP DoH URL was accepted")
	}
	settings = DefaultSettings()
	settings.LatencyTestURL = "file:///tmp/probe"
	if err := settings.Validate(); err == nil {
		t.Fatal("non-HTTP latency URL was accepted")
	}
}

func TestSettingsAreMigratedToSystemProxy(t *testing.T) {
	settings := DefaultSettings()
	if settings.Mode != ModeSystemProxy {
		t.Fatalf("default mode = %q, want system proxy", settings.Mode)
	}
	settings.Mode = ModeTUN
	settings.Normalize()
	if settings.Mode != ModeSystemProxy {
		t.Fatalf("legacy mode was not migrated: %q", settings.Mode)
	}
}
