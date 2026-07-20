package diagnostics

import (
	"strings"
	"testing"
)

func TestSanitizeRemovesCredentials(t *testing.T) {
	input := "connect vless://11111111-1111-4111-8111-111111111111@example.com:443?pbk=public&token=private uuid=22222222-2222-4222-8222-222222222222 secret=value socks5://user:password@example.com:1080 203.0.113.25:1080:user:password"
	got := Sanitize(input)
	for _, sensitive := range []string{"11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "private", "secret=value", "user:password"} {
		if strings.Contains(got, sensitive) {
			t.Fatalf("sanitized output still contains %q: %s", sensitive, got)
		}
	}
	if !strings.Contains(got, "vless://[redacted]") || !strings.Contains(got, "socks5://[redacted]") || !strings.Contains(got, "203.0.113.25:1080:[redacted]") || !strings.Contains(got, "secret=[redacted]") {
		t.Fatalf("expected redaction markers, got %s", got)
	}
}

func TestLoggerLimitAndClear(t *testing.T) {
	logger := New(2)
	logger.Add("INFO", "one")
	logger.Add("WARNING", "two")
	logger.Add("ERROR", "three")
	entries := logger.Entries()
	if len(entries) != 2 || entries[0].Message != "two" || entries[1].Level != "error" {
		t.Fatalf("unexpected entries: %#v", entries)
	}
	logger.Clear()
	if len(logger.Entries()) != 0 {
		t.Fatal("clear did not remove diagnostic entries")
	}
}
