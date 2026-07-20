package socks5

import (
	"strings"
	"testing"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

func TestParseCompactAuthenticatedProxy(t *testing.T) {
	profile, err := Parse("203.0.113.25:1080:test-user:test-password")
	if err != nil {
		t.Fatal(err)
	}
	if profile.Protocol != model.ProtocolSOCKS5 || profile.Server != "203.0.113.25" || profile.Port != 1080 {
		t.Fatalf("unexpected profile: %#v", profile)
	}
	if profile.Username != "test-user" || profile.Password != "test-password" {
		t.Fatal("SOCKS5 credentials were not parsed")
	}
	if strings.Contains(profile.Summary().Name, "test-password") {
		t.Fatal("profile summary exposed the password")
	}
}

func TestParseSOCKS5URL(t *testing.T) {
	profile, err := Parse("socks5://user%40mail:p%3Ass@[2001:db8::1]:1080#Private%20proxy")
	if err != nil {
		t.Fatal(err)
	}
	if profile.Server != "2001:db8::1" || profile.Username != "user@mail" || profile.Password != "p:ss" || profile.Name != "Private proxy" {
		t.Fatalf("unexpected URL profile: %#v", profile)
	}
}

func TestRejectMalformedSOCKS5(t *testing.T) {
	for _, raw := range []string{"", "host", "host:0:user:password", "host:not-a-port:user:password", "host:1080::password"} {
		if _, err := Parse(raw); err == nil {
			t.Errorf("expected %q to fail", raw)
		}
	}
}
