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
	settings.LocalDirectProxyPort = settings.LocalProxyPort
	if err := settings.Validate(); err == nil {
		t.Fatal("duplicate local browser proxy ports were accepted")
	}
	settings = DefaultSettings()
	settings.LatencyTestURL = "file:///tmp/probe"
	if err := settings.Validate(); err == nil {
		t.Fatal("non-HTTP latency URL was accepted")
	}
}

func TestSettingsNormalizeConnectionModeAndDirectApps(t *testing.T) {
	settings := DefaultSettings()
	if settings.Mode != ModeSystemProxy {
		t.Fatalf("default mode = %q, want system proxy", settings.Mode)
	}
	settings.Mode = ModeTUN
	settings.DirectApps = []string{
		`C:\Program Files\Browser\browser.exe`,
		`c:\program files\browser\BROWSER.EXE`,
		`relative.exe`,
		`C:\Program Files\Browser\notes.txt`,
	}
	settings.Normalize()
	if settings.Mode != ModeTUN {
		t.Fatalf("TUN mode was not preserved: %q", settings.Mode)
	}
	if len(settings.DirectApps) != 1 || settings.DirectApps[0] != `C:\Program Files\Browser\browser.exe` {
		t.Fatalf("unexpected direct applications: %#v", settings.DirectApps)
	}
	if err := settings.Validate(); err != nil {
		t.Fatalf("normalised settings are invalid: %v", err)
	}

	settings.Mode = "unsupported"
	settings.Normalize()
	if settings.Mode != ModeSystemProxy {
		t.Fatalf("unsupported mode was not reset: %q", settings.Mode)
	}
}

func TestSettingsNormalizeApplicationRouting(t *testing.T) {
	settings := DefaultSettings()
	if settings.AppRoutingMode != AppRoutingAllVPN || settings.LocalProxyPort != 20809 || settings.LocalDirectProxyPort != 20810 {
		t.Fatalf("unexpected routing defaults: %#v", settings)
	}
	settings.AppRoutingMode = AppRoutingSelectedVPN
	settings.DirectApps = []string{`C:\Apps\browser.exe`}
	settings.VPNApps = []string{`c:\apps\BROWSER.EXE`, `C:\Apps\game.exe`}
	settings.Normalize()
	if len(settings.DirectApps) != 0 || len(settings.VPNApps) != 2 {
		t.Fatalf("selected VPN rules were not preferred: %#v", settings)
	}
	if err := settings.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestSOCKS5ProfileValidationAndSummary(t *testing.T) {
	profile := Profile{
		Server: "203.0.113.25", Port: 1080, Protocol: ProtocolSOCKS5,
		Username: "test-user", Password: "test-password",
		UserID: "not-a-vless-uuid", Transport: TransportTCP, Security: SecurityTLS,
	}
	profile.Normalize()
	if err := profile.Validate(); err != nil {
		t.Fatal(err)
	}
	if profile.UserID != "" || profile.Transport != "" || profile.Security != "" {
		t.Fatalf("VLESS-only fields were retained: %#v", profile)
	}
	summary := profile.Summary()
	if summary.Protocol != ProtocolSOCKS5 || summary.Name == "" {
		t.Fatalf("unexpected summary: %#v", summary)
	}
}

func TestLegacyProfileDefaultsToVLESS(t *testing.T) {
	profile := Profile{
		Server: "example.com", Port: 443, UserID: "24aa6d78-ced7-4661-9b6c-28b2b41152b5",
		Transport: TransportTCP, Security: SecurityTLS, SNI: "example.com",
	}
	profile.Normalize()
	if profile.Protocol != ProtocolVLESS {
		t.Fatalf("legacy profile protocol = %q", profile.Protocol)
	}
}
