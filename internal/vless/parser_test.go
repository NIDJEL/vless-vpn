package vless

import (
	"strings"
	"testing"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

func TestParseRealityVision(t *testing.T) {
	raw := "vless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@example.com:443?security=reality&type=tcp&flow=xtls-rprx-vision&sni=www.microsoft.com&fp=chrome&pbk=public-key&sid=0123456789abcdef#Reality%20Moscow"
	profile, err := ParseURI(raw)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Security != model.SecurityReality || profile.Transport != model.TransportTCP {
		t.Fatalf("unexpected profile: %#v", profile)
	}
	if profile.Name != "Reality Moscow" || profile.RealityPublicKey != "public-key" {
		t.Fatalf("fields were not decoded: %#v", profile)
	}
}

func TestParseWebSocketTLSIPv6(t *testing.T) {
	raw := "vless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@[2001:db8::1]:8443?security=tls&type=ws&sni=edge.example.com&host=cdn.example.com&path=%2Fvless%3Fed%3D2048#IPv6"
	profile, err := ParseURI(raw)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Server != "2001:db8::1" || profile.Path != "/vless?ed=2048" || profile.Host != "cdn.example.com" {
		t.Fatalf("unexpected websocket profile: %#v", profile)
	}
}

func TestParseGRPCTLS(t *testing.T) {
	raw := "vless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@grpc.example.com:443?security=tls&type=grpc&sni=grpc.example.com&serviceName=vless-grpc"
	profile, err := ParseURI(raw)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Transport != model.TransportGRPC || profile.ServiceName != "vless-grpc" {
		t.Fatalf("unexpected grpc profile: %#v", profile)
	}
}

func TestParseHTTPAndHTTPUpgrade(t *testing.T) {
	for _, item := range []struct{ raw, want string }{
		{"vless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@example.com:443?security=tls&type=h2&sni=example.com&host=cdn.example.com&path=%2Fh2", model.TransportHTTP},
		{"vless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@example.com:443?security=tls&type=httpupgrade&sni=example.com&host=cdn.example.com&path=%2Fup", model.TransportHTTPUpgrade},
	} {
		profile, err := ParseURI(item.raw)
		if err != nil {
			t.Fatal(err)
		}
		if profile.Transport != item.want || profile.Host != "cdn.example.com" {
			t.Fatalf("unexpected imported transport: %#v", profile)
		}
	}
}

func TestParseTCPTLSWithALPN(t *testing.T) {
	raw := "vless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@tls.example.com:443?security=tls&type=tcp&sni=tls.example.com&fp=firefox&alpn=h2%2Chttp%2F1.1#TLS%20TCP"
	profile, err := ParseURI(raw)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Transport != model.TransportTCP || profile.Security != model.SecurityTLS || profile.Name != "TLS TCP" {
		t.Fatalf("unexpected TCP/TLS profile: %#v", profile)
	}
	if len(profile.ALPN) != 2 || profile.ALPN[0] != "h2" || profile.Fingerprint != "firefox" {
		t.Fatalf("ALPN or fingerprint was not parsed: %#v", profile)
	}
}

func TestParseGRPCRealityWithoutServiceName(t *testing.T) {
	raw := "vless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@203.0.113.10:443?encryption=none&fp=chrome&pbk=public-key&security=reality&sid=b0&sni=example.com&type=grpc#Reality%20gRPC"
	profile, err := ParseURI(raw)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Transport != model.TransportGRPC || profile.Security != model.SecurityReality || profile.ServiceName != "" {
		t.Fatalf("unexpected REALITY/gRPC profile: %#v", profile)
	}
}

func TestRejectUnsupportedAndMalformed(t *testing.T) {
	cases := []string{
		"https://example.com",
		"vless://bad@example.com:443?security=tls&type=tcp&sni=example.com",
		"vless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@example.com:443?security=none&type=tcp",
		"vless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@example.com:443?security=tls&type=xhttp&sni=example.com",
	}
	for _, raw := range cases {
		if _, err := ParseURI(raw); err == nil {
			t.Errorf("expected %q to fail", raw)
		}
	}
}

func TestParseManyDeduplicates(t *testing.T) {
	link := "vless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@example.com:443?security=tls&type=tcp&sni=example.com#One"
	profiles, errs := ParseMany(strings.Join([]string{link, link}, "\n"))
	if len(errs) != 0 || len(profiles) != 1 {
		t.Fatalf("profiles=%d errors=%v", len(profiles), errs)
	}
}
