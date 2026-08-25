package core

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

func TestRealityUsesXrayCompatibleSingBox(t *testing.T) {
	module, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	const requiredReplacement = "replace github.com/sagernet/sing-box => github.com/NIDJEL/sing-box v1.13.12-nidjel.1"
	if !strings.Contains(string(module), requiredReplacement) {
		t.Fatal("the Xray-compatible sing-box replacement is missing")
	}
}

func baseOptions(profile model.Profile) StartOptions {
	settings := model.DefaultSettings()
	return StartOptions{
		Profile: profile, Settings: settings, Mode: model.ModeSystemProxy, ProxyPort: 10808, DirectProxyPort: 10809,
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
		{model.TransportHTTP, model.SecurityTLS},
		{model.TransportHTTP, model.SecurityReality},
		{model.TransportHTTPUpgrade, model.SecurityTLS},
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

func TestProxyConfigRequiresDistinctDirectPort(t *testing.T) {
	options := baseOptions(profileFor(model.TransportTCP, model.SecurityTLS))
	options.DirectProxyPort = 0
	if _, err := BuildConfig(options); err == nil {
		t.Fatal("expected missing direct proxy port to fail")
	}
	options.DirectProxyPort = options.ProxyPort
	if _, err := BuildConfig(options); err == nil {
		t.Fatal("expected duplicate browser proxy ports to fail")
	}
}

func TestBuildConfigTUNWithDirectApplications(t *testing.T) {
	options := baseOptions(profileFor(model.TransportTCP, model.SecurityTLS))
	options.Mode = model.ModeTUN
	options.Settings.Mode = model.ModeTUN
	options.Settings.DirectApps = []string{
		`C:\Program Files\Browser\browser.exe`,
		`C:\Games\Launcher\launcher.exe`,
	}
	data, err := BuildConfig(options)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Inbounds []map[string]any `json:"inbounds"`
		Route    struct {
			Rules []map[string]any `json:"rules"`
		} `json:"route"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Inbounds) != 3 || config.Inbounds[2]["type"] != "tun" {
		t.Fatalf("TUN inbound missing: %#v", config.Inbounds)
	}
	if config.Inbounds[2]["auto_route"] != true || config.Inbounds[2]["strict_route"] != true {
		t.Fatalf("unexpected TUN routing options: %#v", config.Inbounds[2])
	}
	if config.Inbounds[1]["tag"] != "direct-in" || config.Inbounds[1]["listen"] != "127.0.0.1" {
		t.Fatalf("loopback direct browser inbound missing: %#v", config.Inbounds[1])
	}
	if len(config.Route.Rules) == 0 || config.Route.Rules[0]["inbound"] != "direct-in" || config.Route.Rules[0]["outbound"] != "direct" {
		t.Fatalf("direct browser route must take precedence: %#v", config.Route.Rules)
	}
	var directRule map[string]any
	for _, rule := range config.Route.Rules {
		if rule["outbound"] == "direct" && rule["process_path"] != nil {
			directRule = rule
			break
		}
	}
	if directRule == nil {
		t.Fatalf("direct application route missing: %#v", config.Route.Rules)
	}
	paths, ok := directRule["process_path"].([]any)
	if !ok || len(paths) != 2 {
		t.Fatalf("unexpected process paths: %#v", directRule["process_path"])
	}
	if _, _, err := ParseConfig(data, t.TempDir()); err != nil {
		t.Fatalf("sing-box rejected TUN config:\n%s\n%v", data, err)
	}
}

func TestBuildConfigSelectedApplicationsUseVPNAndEverythingElseDirect(t *testing.T) {
	options := baseOptions(profileFor(model.TransportTCP, model.SecurityReality))
	options.Mode = model.ModeTUN
	options.Settings.Mode = model.ModeTUN
	options.Settings.AppRoutingMode = model.AppRoutingSelectedVPN
	options.Settings.VPNApps = []string{`C:\Program Files\Browser\browser.exe`}
	data, err := BuildConfig(options)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Route struct {
			Rules []map[string]any `json:"rules"`
			Final string           `json:"final"`
		} `json:"route"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if config.Route.Final != "direct" {
		t.Fatalf("selected-app mode final = %q, want direct", config.Route.Final)
	}
	var pathRule, nameRule, browserInbound bool
	for _, rule := range config.Route.Rules {
		if rule["inbound"] == "inbound" && rule["outbound"] == "proxy" {
			browserInbound = true
		}
		if rule["outbound"] != "proxy" {
			continue
		}
		pathRule = pathRule || rule["process_path"] != nil
		nameRule = nameRule || rule["process_name"] != nil
	}
	if !pathRule || !nameRule || !browserInbound {
		t.Fatalf("robust selected-app/browser rules missing: %#v", config.Route.Rules)
	}
	if _, _, err := ParseConfig(data, t.TempDir()); err != nil {
		t.Fatalf("sing-box rejected selected-app config:\n%s\n%v", data, err)
	}
}

func TestBuildConfigRoutesRussianServicesDirectly(t *testing.T) {
	options := baseOptions(profileFor(model.TransportTCP, model.SecurityTLS))
	options.Mode = model.ModeTUN
	options.Settings.Mode = model.ModeTUN
	data, err := BuildConfig(options)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		DNS struct {
			Rules []map[string]any `json:"rules"`
		} `json:"dns"`
		Route struct {
			Rules []map[string]any `json:"rules"`
		} `json:"route"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if !hasDomainSuffixRule(config.Route.Rules, "ru", "outbound", "direct") {
		t.Fatalf("Russian direct route missing: %#v", config.Route.Rules)
	}
	if !hasDomainSuffixRule(config.DNS.Rules, "ru", "server", "bootstrap") {
		t.Fatalf("Russian bootstrap DNS route missing: %#v", config.DNS.Rules)
	}
	if !hasActionRule(config.Route.Rules, "sniff", "inbound", "tun-in") {
		t.Fatalf("TUN sniff rule missing: %#v", config.Route.Rules)
	}
	if _, _, err := ParseConfig(data, t.TempDir()); err != nil {
		t.Fatalf("sing-box rejected Russian bypass config:\n%s\n%v", data, err)
	}
}

func TestBuildConfigCanDisableRussianServicesBypass(t *testing.T) {
	options := baseOptions(profileFor(model.TransportTCP, model.SecurityTLS))
	options.Settings.BypassRussianServices = false
	data, err := BuildConfig(options)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		DNS struct {
			Rules []map[string]any `json:"rules"`
		} `json:"dns"`
		Route struct {
			Rules []map[string]any `json:"rules"`
		} `json:"route"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if hasDomainSuffixRule(config.Route.Rules, "ru", "outbound", "direct") {
		t.Fatalf("Russian direct route remained enabled: %#v", config.Route.Rules)
	}
	if hasDomainSuffixRule(config.DNS.Rules, "ru", "server", "bootstrap") {
		t.Fatalf("Russian bootstrap DNS route remained enabled: %#v", config.DNS.Rules)
	}
}

func hasDomainSuffixRule(rules []map[string]any, suffix, targetKey, targetValue string) bool {
	for _, rule := range rules {
		if rule[targetKey] != targetValue {
			continue
		}
		values, ok := rule["domain_suffix"].([]any)
		if !ok {
			continue
		}
		for _, value := range values {
			if value == suffix {
				return true
			}
		}
	}
	return false
}

func hasActionRule(rules []map[string]any, action, matchKey, matchValue string) bool {
	for _, rule := range rules {
		if rule["action"] == action && rule[matchKey] == matchValue {
			return true
		}
	}
	return false
}
