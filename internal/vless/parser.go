package vless

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

// ParseURI parses the Xray-compatible VLESS URI subset supported by Vless VPN.
func ParseURI(raw string) (model.Profile, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "vless") {
		return model.Profile{}, errors.New("invalid vless:// URI")
	}
	if u.User == nil || u.User.Username() == "" {
		return model.Profile{}, errors.New("VLESS UUID is missing")
	}
	portValue := u.Port()
	if portValue == "" {
		return model.Profile{}, errors.New("server port is missing")
	}
	port64, err := strconv.ParseUint(portValue, 10, 16)
	if err != nil || port64 == 0 {
		return model.Profile{}, errors.New("invalid server port")
	}
	host := u.Hostname()
	if host == "" {
		return model.Profile{}, errors.New("server address is missing")
	}

	query := u.Query()
	transport := strings.ToLower(first(query, "type", "network"))
	if transport == "" {
		transport = model.TransportTCP
	}
	if transport == "websocket" {
		transport = model.TransportWebSocket
	}
	if transport == "gun" {
		transport = model.TransportGRPC
	}
	if transport == "h2" {
		transport = model.TransportHTTP
	}
	if transport == "http-upgrade" || transport == "http_upgrade" {
		transport = model.TransportHTTPUpgrade
	}
	security := strings.ToLower(query.Get("security"))
	if security == "" && query.Get("pbk") != "" {
		security = model.SecurityReality
	}
	if security == "xtls" {
		security = model.SecurityTLS
	}
	if security == "none" || security == "" {
		return model.Profile{}, errors.New("unencrypted VLESS profiles are not supported")
	}
	name, _ := url.PathUnescape(u.Fragment)
	profile := model.Profile{
		ID: model.NewID(), Name: name, Protocol: model.ProtocolVLESS,
		Server: strings.Trim(host, "[]"), Port: uint16(port64),
		UserID: u.User.Username(), Transport: transport, Security: security,
		Flow: query.Get("flow"), SNI: first(query, "sni", "serverName"),
		ALPN: splitList(query.Get("alpn")), Fingerprint: first(query, "fp", "fingerprint"),
		AllowInsecure:    parseBool(first(query, "allowInsecure", "insecure")),
		RealityPublicKey: first(query, "pbk", "publicKey"),
		RealityShortID:   first(query, "sid", "shortId"),
		Host:             query.Get("host"), Path: query.Get("path"),
		ServiceName: first(query, "serviceName", "service_name"),
	}
	profile.Normalize()
	if err := profile.Validate(); err != nil {
		return model.Profile{}, err
	}
	return profile, nil
}

func ParseMany(content string) ([]model.Profile, []error) {
	normalized := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(content)
	fields := strings.FieldsFunc(normalized, func(r rune) bool { return r == '\n' || r == '\t' || r == ' ' })
	profiles := make([]model.Profile, 0, len(fields))
	errs := make([]error, 0)
	seen := make(map[string]struct{})
	for _, field := range fields {
		if !strings.HasPrefix(strings.ToLower(field), "vless://") {
			continue
		}
		profile, err := ParseURI(field)
		if err != nil {
			errs = append(errs, fmt.Errorf("profile %d: %w", len(profiles)+len(errs)+1, err))
			continue
		}
		key := Identity(profile)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		profiles = append(profiles, profile)
	}
	if len(profiles) == 0 && len(errs) == 0 {
		errs = append(errs, errors.New("no vless:// links found"))
	}
	return profiles, errs
}

func Identity(p model.Profile) string {
	p.Normalize()
	if p.Protocol == model.ProtocolSOCKS5 {
		canonical := strings.Join([]string{
			p.Protocol, strings.ToLower(p.Server), strconv.Itoa(int(p.Port)),
			p.Username, p.Password,
		}, "\x00")
		digest := sha256.Sum256([]byte(canonical))
		return hex.EncodeToString(digest[:])
	}
	canonical := strings.Join([]string{
		p.Protocol, strings.ToLower(p.Server), strconv.Itoa(int(p.Port)), strings.ToLower(p.UserID),
		p.Transport, p.Security, p.Flow, p.SNI, p.RealityPublicKey, p.RealityShortID,
		p.Host, p.Path, p.ServiceName, strings.Join(p.ALPN, ","), p.Fingerprint,
		strconv.FormatBool(p.AllowInsecure),
	}, "\x00")
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func DisplayAddress(p model.Profile) string {
	return net.JoinHostPort(p.Server, strconv.Itoa(int(p.Port)))
}

func first(values url.Values, keys ...string) string {
	for _, key := range keys {
		if value := values.Get(key); value != "" {
			return value
		}
	}
	return ""
}

func splitList(value string) []string {
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func parseBool(value string) bool {
	parsed, _ := strconv.ParseBool(value)
	return parsed || value == "1"
}
