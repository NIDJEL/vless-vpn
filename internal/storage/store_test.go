package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

type failingProtector struct{}

func (failingProtector) Protect([]byte) ([]byte, error)   { return nil, errors.New("protect failed") }
func (failingProtector) Unprotect([]byte) ([]byte, error) { return nil, errors.New("unprotect failed") }

func validProfile(name string) model.Profile {
	return model.Profile{
		Name: name, Server: "example.com", Port: 443,
		UserID:    "24aa6d78-ced7-4661-9b6c-28b2b41152b5",
		Transport: model.TransportTCP, Security: model.SecurityTLS, SNI: "example.com",
	}
}

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store, err := New(dir, PlainProtector{})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := store.SaveProfile(validProfile("Alpha"))
	if err != nil {
		t.Fatal(err)
	}
	settings := model.DefaultSettings()
	settings.LastProfileID = profile.ID
	settings.Locale = "en"
	if err := store.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	reloaded, err := New(dir, PlainProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.ListProfiles()) != 1 || reloaded.Settings().Locale != "en" {
		t.Fatalf("store did not round-trip: %#v %#v", reloaded.ListProfiles(), reloaded.Settings())
	}
	if filepath.Base(reloaded.path) != "vault.dat" {
		t.Fatalf("unexpected vault path: %s", reloaded.path)
	}
}

func TestStoreAppliesDefaultsToSettingsMissingFromOlderVault(t *testing.T) {
	dir := t.TempDir()
	legacyVault := []byte(`{
	  "version": 1,
	  "profiles": [],
	  "subscriptions": [],
	  "settings": {
	    "mode": "system_proxy",
	    "locale": "ru",
	    "dohUrl": "https://cloudflare-dns.com/dns-query",
	    "strictRoute": true,
	    "directApps": [],
	    "launchAtLogin": false,
	    "autoConnect": false,
	    "minimizeToTray": true,
	    "latencyTestUrl": "https://cp.cloudflare.com/generate_204"
	  }
	}`)
	if err := os.WriteFile(filepath.Join(dir, "vault.dat"), legacyVault, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := New(dir, PlainProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if !store.Settings().BypassRussianServices {
		t.Fatal("Russian services bypass was not enabled for an older vault")
	}
}

func TestSubscriptionMergePreservesLocalName(t *testing.T) {
	store, err := New(t.TempDir(), PlainProtector{})
	if err != nil {
		t.Fatal(err)
	}
	p := validProfile("Remote name")
	p.ID = "profile-id"
	p.SourceID = "source-id"
	if err := store.MergeSubscription("source-id", []model.Profile{p}); err != nil {
		t.Fatal(err)
	}
	saved, _ := store.Profile("profile-id")
	saved.Name = "My name"
	if _, err := store.SaveProfile(saved); err != nil {
		t.Fatal(err)
	}
	p.Name = "Updated remote name"
	if err := store.MergeSubscription("source-id", []model.Profile{p}); err != nil {
		t.Fatal(err)
	}
	merged, _ := store.Profile("profile-id")
	if merged.Name != "My name" {
		t.Fatalf("local name was overwritten: %q", merged.Name)
	}
}

func TestSubscriptionMergeRollsBackOnSaveFailure(t *testing.T) {
	store, err := New(t.TempDir(), PlainProtector{})
	if err != nil {
		t.Fatal(err)
	}
	original := validProfile("Working profile")
	original.ID = "stable-id"
	original.SourceID = "source-id"
	if err := store.MergeSubscription("source-id", []model.Profile{original}); err != nil {
		t.Fatal(err)
	}
	store.protector = failingProtector{}
	replacement := original
	replacement.Name = "Broken update"
	if err := store.MergeSubscription("source-id", []model.Profile{replacement}); err == nil {
		t.Fatal("expected the protected write to fail")
	}
	current, ok := store.Profile("stable-id")
	if !ok || current.Name != "Working profile" {
		t.Fatalf("failed update replaced the working profile: %#v", current)
	}
}

func TestListSubscriptionsRedactsPathTokens(t *testing.T) {
	store, err := New(t.TempDir(), PlainProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveSubscription(model.Subscription{URL: "https://203.0.113.10:2096/sub/private-token"}); err != nil {
		t.Fatal(err)
	}
	listed := store.ListSubscriptions()
	if len(listed) != 1 || listed[0].URL != "https://203.0.113.10:2096/…" {
		t.Fatalf("subscription URL was not redacted: %#v", listed)
	}
}
