package core

import (
	"context"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/NIDJEL/vless-vpn/internal/model"
	approuting "github.com/NIDJEL/vless-vpn/internal/routing"
	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter/endpoint"
	"github.com/sagernet/sing-box/adapter/inbound"
	"github.com/sagernet/sing-box/adapter/outbound"
	boxservice "github.com/sagernet/sing-box/adapter/service"
	"github.com/sagernet/sing-box/dns"
	dnstransport "github.com/sagernet/sing-box/dns/transport"
	localdns "github.com/sagernet/sing-box/dns/transport/local"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/protocol/direct"
	"github.com/sagernet/sing-box/protocol/mixed"
	socksprotocol "github.com/sagernet/sing-box/protocol/socks"
	tunprotocol "github.com/sagernet/sing-box/protocol/tun"
	"github.com/sagernet/sing-box/protocol/vless"
	singjson "github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/service/filemanager"
)

type StartOptions struct {
	Profile          model.Profile  `json:"profile"`
	Settings         model.Settings `json:"settings"`
	Mode             string         `json:"mode"`
	DataDirectory    string         `json:"dataDirectory"`
	ProxyPort        uint16         `json:"proxyPort,omitempty"`
	ControllerPort   uint16         `json:"controllerPort,omitempty"`
	ControllerSecret string         `json:"controllerSecret,omitempty"`
}

func (o *StartOptions) Normalize() error {
	o.Profile.Normalize()
	if err := o.Profile.Validate(); err != nil {
		return err
	}
	o.Settings.Normalize()
	if o.Mode == "" {
		o.Mode = o.Settings.Mode
	}
	if o.Mode != model.ModeSystemProxy && o.Mode != model.ModeTUN {
		return fmt.Errorf("unsupported connection mode %q", o.Mode)
	}
	o.Settings.Mode = o.Mode
	if o.DataDirectory == "" {
		return errors.New("data directory is required")
	}
	if o.ProxyPort == 0 {
		return errors.New("proxy port is required")
	}
	if o.ControllerPort == 0 || o.ControllerSecret == "" {
		return errors.New("controller port and secret are required")
	}
	return nil
}

func BuildConfig(options StartOptions) ([]byte, error) {
	if err := options.Normalize(); err != nil {
		return nil, err
	}
	dohURL, err := url.Parse(options.Settings.DoHURL)
	if err != nil || dohURL.Scheme != "https" || dohURL.Hostname() == "" {
		return nil, errors.New("DoH URL must use https")
	}
	dohPort := uint16(443)
	if dohURL.Port() != "" {
		var port int
		if _, err := fmt.Sscan(dohURL.Port(), &port); err != nil || port < 1 || port > 65535 {
			return nil, errors.New("invalid DoH port")
		}
		dohPort = uint16(port)
	}
	dohPath := dohURL.EscapedPath()
	if dohPath == "" {
		dohPath = "/dns-query"
	}

	proxyInbound := map[string]any{
		"type": "mixed", "tag": "inbound", "listen": "127.0.0.1",
		"listen_port": options.ProxyPort,
	}
	inbounds := []any{proxyInbound}
	if options.Mode == model.ModeTUN {
		inbounds = append(inbounds, map[string]any{
			"type": "tun", "tag": "tun-in", "interface_name": "VlessVPN",
			"address": []string{"172.19.0.1/30"}, "mtu": 9000, "stack": "system",
			"auto_route": true, "strict_route": options.Settings.StrictRoute,
		})
	}

	var proxyOutbound map[string]any
	if options.Profile.Protocol == model.ProtocolSOCKS5 {
		proxyOutbound = map[string]any{
			"type": "socks", "tag": "proxy", "server": options.Profile.Server,
			"server_port": options.Profile.Port, "version": "5",
			"domain_resolver": "bootstrap",
		}
		if options.Profile.Username != "" {
			proxyOutbound["username"] = options.Profile.Username
			proxyOutbound["password"] = options.Profile.Password
		}
	} else {
		proxyOutbound = map[string]any{
			"type": "vless", "tag": "proxy", "server": options.Profile.Server,
			"server_port": options.Profile.Port, "uuid": options.Profile.UserID,
			"domain_resolver": "bootstrap",
		}
		if options.Profile.Flow != "" {
			proxyOutbound["flow"] = options.Profile.Flow
		}
		tlsOptions := map[string]any{
			"enabled": true, "server_name": options.Profile.SNI,
			"insecure": options.Profile.AllowInsecure,
			"utls":     map[string]any{"enabled": true, "fingerprint": options.Profile.Fingerprint},
		}
		if len(options.Profile.ALPN) > 0 {
			tlsOptions["alpn"] = options.Profile.ALPN
		}
		if options.Profile.Security == model.SecurityReality {
			tlsOptions["reality"] = map[string]any{
				"enabled": true, "public_key": options.Profile.RealityPublicKey,
				"short_id": options.Profile.RealityShortID,
			}
		}
		proxyOutbound["tls"] = tlsOptions
		switch options.Profile.Transport {
		case model.TransportTCP:
		case model.TransportWebSocket:
			transport := map[string]any{"type": "ws", "path": options.Profile.Path}
			if options.Profile.Host != "" {
				transport["headers"] = map[string]string{"Host": options.Profile.Host}
			}
			proxyOutbound["transport"] = transport
		case model.TransportGRPC:
			proxyOutbound["transport"] = map[string]any{"type": "grpc", "service_name": options.Profile.ServiceName}
		}
	}

	bootstrap := map[string]any{"type": "local", "tag": "bootstrap", "prefer_go": true}
	doh := map[string]any{
		"type": "https", "tag": "remote", "server": dohURL.Hostname(),
		"server_port": dohPort, "path": dohPath, "detour": "proxy",
		"domain_resolver": "bootstrap",
		"tls":             map[string]any{"enabled": true, "server_name": dohURL.Hostname()},
	}
	routeRules := make([]map[string]any, 0, 5)
	if options.Mode == model.ModeTUN && len(options.Settings.DirectApps) > 0 {
		routeRules = append(routeRules, map[string]any{
			"inbound": "tun-in", "process_path": options.Settings.DirectApps,
			"action": "route", "outbound": "direct",
		})
	}
	routeRules = append(routeRules, map[string]any{"port": 53, "action": "hijack-dns"})
	if options.Mode == model.ModeTUN && options.Settings.BypassRussianServices {
		// Sniffing recovers HTTP Host and TLS/QUIC SNI for applications that
		// use encrypted DNS, where the TUN inbound otherwise sees only an IP.
		routeRules = append(routeRules, map[string]any{
			"inbound": "tun-in",
			"action":  "sniff",
		})
	}
	if options.Settings.BypassRussianServices {
		routeRules = append(routeRules, map[string]any{
			"domain_suffix": approuting.RussianServiceDomainSuffixes,
			"action":        "route",
			"outbound":      "direct",
		})
	}
	routeRules = append(routeRules, map[string]any{
		"ip_is_private": true,
		"action":        "route",
		"outbound":      "direct",
	})
	dnsRules := []any{
		map[string]any{
			"domain_suffix": []string{"local", "lan", "home.arpa"},
			"action":        "route",
			"server":        "bootstrap",
		},
	}
	if options.Settings.BypassRussianServices {
		dnsRules = append(dnsRules, map[string]any{
			"domain_suffix": approuting.RussianServiceDomainSuffixes,
			"action":        "route",
			"server":        "bootstrap",
		})
	}
	config := map[string]any{
		"log": map[string]any{"level": "info", "timestamp": true},
		"dns": map[string]any{
			"servers": []any{bootstrap, doh},
			"rules":   dnsRules,
			"final":   "remote", "strategy": "prefer_ipv4", "independent_cache": true,
		},
		"inbounds":  inbounds,
		"outbounds": []any{proxyOutbound, map[string]any{"type": "direct", "tag": "direct"}},
		"route": map[string]any{
			"rules": routeRules, "final": "proxy", "auto_detect_interface": true,
			"default_domain_resolver": map[string]any{"server": "bootstrap", "strategy": "prefer_ipv4"},
		},
		"experimental": map[string]any{
			"clash_api": map[string]any{
				"external_controller": net.JoinHostPort("127.0.0.1", fmt.Sprint(options.ControllerPort)),
				"secret":              options.ControllerSecret,
			},
		},
	}
	return stdjson.MarshalIndent(config, "", "  ")
}

func ParseConfig(data []byte, dataDirectory string) (option.Options, context.Context, error) {
	if strings.TrimSpace(dataDirectory) == "" {
		return option.Options{}, nil, errors.New("data directory is required")
	}
	ctx := context.Background()
	ctx = filemanager.WithDefault(ctx, dataDirectory, filepath.Join(dataDirectory, "tmp"), 0, 0)
	ctx = minimalContext(ctx)
	parsed, err := singjson.UnmarshalExtendedContext[option.Options](ctx, data)
	if err != nil {
		return option.Options{}, ctx, err
	}
	return parsed, ctx, nil
}

// minimalContext deliberately registers only the protocols used by this
// client. Importing sing-box/include also links unrelated server protocols and
// Cronet binaries for every supported operating system.
func minimalContext(ctx context.Context) context.Context {
	inboundRegistry := inbound.NewRegistry()
	mixed.RegisterInbound(inboundRegistry)
	tunprotocol.RegisterInbound(inboundRegistry)

	outboundRegistry := outbound.NewRegistry()
	direct.RegisterOutbound(outboundRegistry)
	socksprotocol.RegisterOutbound(outboundRegistry)
	vless.RegisterOutbound(outboundRegistry)

	dnsRegistry := dns.NewTransportRegistry()
	dnstransport.RegisterTCP(dnsRegistry)
	dnstransport.RegisterUDP(dnsRegistry)
	dnstransport.RegisterTLS(dnsRegistry)
	dnstransport.RegisterHTTPS(dnsRegistry)
	localdns.RegisterTransport(dnsRegistry)

	return box.Context(
		ctx, inboundRegistry, outboundRegistry, endpoint.NewRegistry(),
		dnsRegistry, boxservice.NewRegistry(),
	)
}
