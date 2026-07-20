package core

import (
	"encoding/json"
	"testing"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

func baseOptions(profile model.Profile) StartOptions {
	settings := model.DefaultSettings()
	return StartOptions{
		Profile: profile, Settings: settings, Mode: model.ModeSystemProxy, ProxyPort: 10808,
		DataDirectory: tTempDirectory(), ControllerPort: 9099, ControllerSecret: "test-secret",
	}
}

func tTempDirectory() string { return "." }

func profileFor(transport, security string) model.Profile {
	return model.Profile{
		ID: "profile", Name: "Test", Server: "example.com", Port: 443,
		UserID: "24aa6d78-ced7-4661-9b6c-28b2b41152b5", Transport: transport,
		Security: security, SNI: "example.com", Fingerprint: "chrome",
		RealityPublicKey: "test-public-key", RealityShortID: "0123456789abcdef",
		Path: "/vless", Host: "cdn.example.com", ServiceName: "vless-grpc",
	}
}

func TestBuildConfigVariants(t *testing.T) {
	cases := []struct{ transport, security string }{
		{model.TransportTCP, model.SecurityTLS},
		{model.TransportTCP, model.SecurityReality},
		{model.TransportWebSocket, model.SecurityTLS},
		{model.TransportGRPC, model.SecurityTLS},
		{model.TransportGRPC, model.SecurityReality},
	}
	for _, item := range cases {
		t.Run(item.transport+"-"+item.security, func(t *testing.T) {
			data, err := BuildConfig(baseOptions(profileFor(item.transport, item.security)))
			if err != nil {
				t.Fatal(err)
			}
			var generic map[string]any
			if err := json.Unmarshal(data, &generic); err != nil {
				t.Fatal(err)
			}
			if _, _, err := ParseConfig(data, t.TempDir()); err != nil {
				t.Fatalf("sing-box rejected generated config:\n%s\n%v", data, err)
			}
		})
	}
}

func TestBuildConfigAllowsRealityGRPCWithoutServiceName(t *testing.T) {
	profile := profileFor(model.TransportGRPC, model.SecurityReality)
	profile.ServiceName = ""
	data, err := BuildConfig(baseOptions(profile))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ParseConfig(data, t.TempDir()); err != nil {
		t.Fatalf("sing-box rejected REALITY/gRPC config: %v", err)
	}
}

func TestBuildConfigSOCKS5(t *testing.T) {
	profile := model.Profile{
		ID: "socks-profile", Name: "SOCKS5 test", Protocol: model.ProtocolSOCKS5,
		Server: "203.0.113.25", Port: 1080, Username: "test-user", Password: "test-password",
	}
	data, err := BuildConfig(baseOptions(profile))
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Outbounds) == 0 || config.Outbounds[0]["type"] != "socks" || config.Outbounds[0]["version"] != "5" {
		t.Fatalf("unexpected SOCKS5 outbound: %#v", config.Outbounds)
	}
	if _, _, err := ParseConfig(data, t.TempDir()); err != nil {
		t.Fatalf("sing-box rejected SOCKS5 config: %v", err)
	}
}

func TestProxyConfigRequiresPort(t *testing.T) {
	options := baseOptions(profileFor(model.TransportTCP, model.SecurityTLS))
	options.ProxyPort = 0
	if _, err := BuildConfig(options); err == nil {
		t.Fatal("expected missing proxy port to fail")
	}
}

func TestTUNModeIsRejected(t *testing.T) {
	options := baseOptions(profileFor(model.TransportTCP, model.SecurityTLS))
	options.Mode = model.ModeTUN
	if _, err := BuildConfig(options); err == nil {
		t.Fatal("expected removed TUN mode to fail")
	}
}
