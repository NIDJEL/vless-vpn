package socks5

import (
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

// Parse accepts either socks5://user:password@host:port or the compact
// host:port:user:password form commonly supplied by proxy providers.
func Parse(raw string) (model.Profile, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\r\n\t ") {
		return model.Profile{}, errors.New("SOCKS5 proxy must be a single line")
	}

	var profile model.Profile
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "socks5://") || strings.HasPrefix(lower, "socks://") {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Hostname() == "" {
			return model.Profile{}, errors.New("invalid SOCKS5 URL")
		}
		port, err := parsePort(parsed.Port())
		if err != nil {
			return model.Profile{}, err
		}
		profile.Server = parsed.Hostname()
		profile.Port = port
		if parsed.User != nil {
			profile.Username = parsed.User.Username()
			profile.Password, _ = parsed.User.Password()
		}
		profile.Name, _ = url.PathUnescape(parsed.Fragment)
	} else {
		parts := strings.SplitN(raw, ":", 4)
		if len(parts) != 2 && len(parts) != 4 {
			return model.Profile{}, errors.New("use host:port:user:password or a socks5:// URL")
		}
		profile.Server = strings.TrimSpace(parts[0])
		port, err := parsePort(parts[1])
		if err != nil {
			return model.Profile{}, err
		}
		profile.Port = port
		if len(parts) == 4 {
			profile.Username = strings.TrimSpace(parts[2])
			profile.Password = parts[3]
		}
	}

	profile.ID = model.NewID()
	profile.Protocol = model.ProtocolSOCKS5
	profile.Normalize()
	if err := profile.Validate(); err != nil {
		return model.Profile{}, err
	}
	return profile, nil
}

func parsePort(value string) (uint16, error) {
	port, err := strconv.ParseUint(strings.TrimSpace(value), 10, 16)
	if err != nil || port == 0 {
		return 0, errors.New("invalid SOCKS5 port")
	}
	return uint16(port), nil
}
