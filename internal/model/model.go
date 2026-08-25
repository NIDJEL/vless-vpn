package model

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

const (
	ModeTUN         = "tun"
	ModeSystemProxy = "system_proxy"

	ProtocolVLESS  = "vless"
	ProtocolSOCKS5 = "socks5"

	TransportTCP         = "tcp"
	TransportWebSocket   = "ws"
	TransportGRPC        = "grpc"
	TransportHTTP        = "http"
	TransportHTTPUpgrade = "httpupgrade"

	AppRoutingAllVPN      = "all_vpn"
	AppRoutingSelectedVPN = "selected_vpn"

	SecurityTLS     = "tls"
	SecurityReality = "reality"

	StateStopped  = "stopped"
	StateStarting = "starting"
	StateRunning  = "connected"
	StateDegraded = "degraded"
	StateStopping = "stopping"
	StateError    = "error"

	maxDirectApps = 128
)

// Profile is the canonical representation used by imports, storage, UI and
// the sing-box configuration builder. UserID is deliberately omitted from
// list responses by ProfileSummary.
type Profile struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Protocol         string    `json:"protocol"`
	Server           string    `json:"server"`
	Port             uint16    `json:"port"`
	UserID           string    `json:"userId"`
	Username         string    `json:"username,omitempty"`
	Password         string    `json:"password,omitempty"`
	Transport        string    `json:"transport"`
	Security         string    `json:"security"`
	Flow             string    `json:"flow,omitempty"`
	SNI              string    `json:"sni,omitempty"`
	ALPN             []string  `json:"alpn,omitempty"`
	Fingerprint      string    `json:"fingerprint,omitempty"`
	AllowInsecure    bool      `json:"allowInsecure,omitempty"`
	RealityPublicKey string    `json:"realityPublicKey,omitempty"`
	RealityShortID   string    `json:"realityShortId,omitempty"`
	Host             string    `json:"host,omitempty"`
	Path             string    `json:"path,omitempty"`
	ServiceName      string    `json:"serviceName,omitempty"`
	SourceID         string    `json:"sourceId,omitempty"`
	NameOverridden   bool      `json:"nameOverridden,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type ProfileSummary struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Protocol      string `json:"protocol"`
	Server        string `json:"server"`
	Port          uint16 `json:"port"`
	Transport     string `json:"transport"`
	Security      string `json:"security"`
	SourceID      string `json:"sourceId,omitempty"`
	LatencyMS     int64  `json:"latencyMs,omitempty"`
	LatencyStatus string `json:"latencyStatus,omitempty"`
}

func (p Profile) Summary() ProfileSummary {
	return ProfileSummary{
		ID: p.ID, Name: p.Name, Protocol: p.Protocol, Server: p.Server, Port: p.Port,
		Transport: p.Transport, Security: p.Security, SourceID: p.SourceID,
	}
}

func (p *Profile) Normalize() {
	p.Name = strings.TrimSpace(p.Name)
	p.Protocol = strings.ToLower(strings.TrimSpace(p.Protocol))
	if p.Protocol == "" {
		p.Protocol = ProtocolVLESS
	}
	p.Server = strings.Trim(strings.TrimSpace(p.Server), "[]")
	p.UserID = strings.ToLower(strings.TrimSpace(p.UserID))
	p.Username = strings.TrimSpace(p.Username)
	p.Transport = strings.ToLower(strings.TrimSpace(p.Transport))
	p.Security = strings.ToLower(strings.TrimSpace(p.Security))
	p.Flow = strings.TrimSpace(p.Flow)
	p.SNI = strings.TrimSpace(p.SNI)
	p.Fingerprint = strings.ToLower(strings.TrimSpace(p.Fingerprint))
	p.RealityPublicKey = strings.TrimSpace(p.RealityPublicKey)
	p.RealityShortID = strings.TrimSpace(p.RealityShortID)
	p.Host = strings.TrimSpace(p.Host)
	p.Path = strings.TrimSpace(p.Path)
	p.ServiceName = strings.TrimSpace(p.ServiceName)
	if p.Protocol == ProtocolSOCKS5 {
		p.UserID = ""
		p.Transport = ""
		p.Security = ""
		p.Flow = ""
		p.SNI = ""
		p.ALPN = nil
		p.Fingerprint = ""
		p.AllowInsecure = false
		p.RealityPublicKey = ""
		p.RealityShortID = ""
		p.Host = ""
		p.Path = ""
		p.ServiceName = ""
	} else {
		p.Username = ""
		p.Password = ""
		if p.Transport == "websocket" {
			p.Transport = TransportWebSocket
		}
	}
	if p.Transport == "gun" {
		p.Transport = TransportGRPC
	}
	if p.Transport == "h2" {
		p.Transport = TransportHTTP
	}
	if p.Transport == "http-upgrade" || p.Transport == "http_upgrade" {
		p.Transport = TransportHTTPUpgrade
	}
	if p.Protocol == ProtocolVLESS && p.Path == "" && p.Transport == TransportWebSocket {
		p.Path = "/"
	}
	if p.Protocol == ProtocolVLESS && p.Fingerprint == "" {
		p.Fingerprint = "chrome"
	}
	if p.Protocol == ProtocolVLESS && p.Security == SecurityTLS && p.SNI == "" && net.ParseIP(p.Server) == nil {
		p.SNI = p.Server
	}
	if p.ID == "" {
		p.ID = NewID()
	}
	if p.Name == "" {
		p.Name = net.JoinHostPort(p.Server, fmt.Sprint(p.Port))
		if p.Protocol == ProtocolSOCKS5 {
			p.Name = "SOCKS5 " + p.Name
		}
	}
	now := time.Now().UTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	p.UpdatedAt = now
}

func (p Profile) Validate() error {
	if strings.TrimSpace(p.Server) == "" {
		return errors.New("server is required")
	}
	if p.Port == 0 {
		return errors.New("port must be between 1 and 65535")
	}
	switch p.Protocol {
	case ProtocolSOCKS5:
		if p.Username == "" && p.Password != "" {
			return errors.New("SOCKS5 username is required when a password is set")
		}
		return nil
	case ProtocolVLESS:
	default:
		return fmt.Errorf("unsupported protocol %q", p.Protocol)
	}
	if !validUUID(p.UserID) {
		return errors.New("invalid VLESS UUID")
	}
	switch p.Transport {
	case TransportTCP, TransportWebSocket, TransportGRPC, TransportHTTP, TransportHTTPUpgrade:
	default:
		return fmt.Errorf("unsupported transport %q", p.Transport)
	}
	switch p.Security {
	case SecurityTLS:
		if p.SNI == "" {
			return errors.New("SNI is required for TLS")
		}
	case SecurityReality:
		if p.Transport == TransportWebSocket {
			return errors.New("REALITY is not supported with WebSocket transport")
		}
		if p.SNI == "" || p.RealityPublicKey == "" {
			return errors.New("SNI and Reality public key are required")
		}
	default:
		return fmt.Errorf("unsupported security %q", p.Security)
	}
	return nil
}

func validUUID(value string) bool {
	parts := strings.Split(value, "-")
	if len(parts) != 5 || len(parts[0]) != 8 || len(parts[1]) != 4 || len(parts[2]) != 4 || len(parts[3]) != 4 || len(parts[4]) != 12 {
		return false
	}
	for _, part := range parts {
		if _, err := hex.DecodeString(part); err != nil {
			return false
		}
	}
	return true
}

type Subscription struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	URL         string    `json:"url"`
	LastRefresh time.Time `json:"lastRefresh,omitempty"`
	LastError   string    `json:"lastError,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (s *Subscription) Normalize() {
	s.Name = strings.TrimSpace(s.Name)
	s.URL = strings.TrimSpace(s.URL)
	if s.ID == "" {
		s.ID = NewID()
	}
	if s.Name == "" {
		if parsed, err := url.Parse(s.URL); err == nil && parsed.Hostname() != "" {
			s.Name = parsed.Hostname()
		} else {
			s.Name = "Subscription"
		}
	}
	if s.CreatedAt.IsZero() {
		s.CreatedAt = time.Now().UTC()
	}
}

func (s Subscription) Validate() error {
	parsed, err := url.Parse(s.URL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return errors.New("subscription URL must use http or https")
	}
	return nil
}

type Settings struct {
	Mode                  string   `json:"mode"`
	Locale                string   `json:"locale"`
	DoHURL                string   `json:"dohUrl"`
	StrictRoute           bool     `json:"strictRoute"`
	BypassRussianServices bool     `json:"bypassRussianServices"`
	DirectApps            []string `json:"directApps"`
	VPNApps               []string `json:"vpnApps"`
	AppRoutingMode        string   `json:"appRoutingMode"`
	LocalProxyPort        uint16   `json:"localProxyPort"`
	LocalDirectProxyPort  uint16   `json:"localDirectProxyPort"`
	LaunchAtLogin         bool     `json:"launchAtLogin"`
	AutoConnect           bool     `json:"autoConnect"`
	MinimizeToTray        bool     `json:"minimizeToTray"`
	LastProfileID         string   `json:"lastProfileId,omitempty"`
	LatencyTestURL        string   `json:"latencyTestUrl"`
}

func DefaultSettings() Settings {
	return Settings{
		Mode: ModeSystemProxy, Locale: "ru", DoHURL: "https://cloudflare-dns.com/dns-query",
		StrictRoute: true, BypassRussianServices: true, MinimizeToTray: true,
		AppRoutingMode: AppRoutingAllVPN, LocalProxyPort: 20809, LocalDirectProxyPort: 20810,
		LatencyTestURL: "https://cp.cloudflare.com/generate_204",
	}
}

func (s *Settings) Normalize() {
	if s.Mode != ModeSystemProxy && s.Mode != ModeTUN {
		s.Mode = ModeSystemProxy
	}
	if s.Locale != "ru" && s.Locale != "en" {
		s.Locale = "ru"
	}
	if s.DoHURL == "" {
		s.DoHURL = DefaultSettings().DoHURL
	}
	if s.LatencyTestURL == "" {
		s.LatencyTestURL = DefaultSettings().LatencyTestURL
	}
	if s.AppRoutingMode != AppRoutingAllVPN && s.AppRoutingMode != AppRoutingSelectedVPN {
		s.AppRoutingMode = AppRoutingAllVPN
	}
	if s.LocalProxyPort == 0 {
		s.LocalProxyPort = DefaultSettings().LocalProxyPort
	}
	if s.LocalDirectProxyPort == 0 {
		s.LocalDirectProxyPort = DefaultSettings().LocalDirectProxyPort
	}
	s.DirectApps = normalizeApplications(s.DirectApps)
	s.VPNApps = normalizeApplications(s.VPNApps)
	// A process cannot be both direct and proxied. Prefer the explicit rule
	// that is meaningful for the selected routing mode.
	if s.AppRoutingMode == AppRoutingAllVPN {
		s.VPNApps = excludeApplications(s.VPNApps, s.DirectApps)
	} else {
		s.DirectApps = excludeApplications(s.DirectApps, s.VPNApps)
	}
}

func normalizeApplications(input []string) []string {
	seen := make(map[string]struct{}, len(input))
	applications := make([]string, 0, len(input))
	for _, application := range input {
		application = filepath.Clean(strings.TrimSpace(application))
		if !filepath.IsAbs(application) || !strings.EqualFold(filepath.Ext(application), ".exe") {
			continue
		}
		key := strings.ToLower(application)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		applications = append(applications, application)
		if len(applications) == maxDirectApps {
			break
		}
	}
	return applications
}

func excludeApplications(input, excluded []string) []string {
	blocked := make(map[string]struct{}, len(excluded))
	for _, application := range excluded {
		blocked[strings.ToLower(application)] = struct{}{}
	}
	result := input[:0]
	for _, application := range input {
		if _, exists := blocked[strings.ToLower(application)]; !exists {
			result = append(result, application)
		}
	}
	return result
}

func (s Settings) Validate() error {
	if s.Mode != ModeSystemProxy && s.Mode != ModeTUN {
		return fmt.Errorf("unsupported connection mode %q", s.Mode)
	}
	if len(s.DirectApps) > maxDirectApps {
		return fmt.Errorf("no more than %d direct applications are allowed", maxDirectApps)
	}
	if len(s.VPNApps) > maxDirectApps {
		return fmt.Errorf("no more than %d VPN applications are allowed", maxDirectApps)
	}
	for _, application := range s.DirectApps {
		if !filepath.IsAbs(application) || !strings.EqualFold(filepath.Ext(application), ".exe") {
			return fmt.Errorf("direct application must be an absolute .exe path: %q", application)
		}
	}
	for _, application := range s.VPNApps {
		if !filepath.IsAbs(application) || !strings.EqualFold(filepath.Ext(application), ".exe") {
			return fmt.Errorf("VPN application must be an absolute .exe path: %q", application)
		}
	}
	if s.AppRoutingMode != AppRoutingAllVPN && s.AppRoutingMode != AppRoutingSelectedVPN {
		return fmt.Errorf("unsupported application routing mode %q", s.AppRoutingMode)
	}
	if s.LocalProxyPort < 1024 {
		return errors.New("local proxy port must be between 1024 and 65535")
	}
	if s.LocalDirectProxyPort < 1024 {
		return errors.New("local direct proxy port must be between 1024 and 65535")
	}
	if s.LocalDirectProxyPort == s.LocalProxyPort {
		return errors.New("local VPN and direct proxy ports must be different")
	}
	doh, err := url.Parse(s.DoHURL)
	if err != nil || doh.Scheme != "https" || doh.Hostname() == "" {
		return errors.New("DoH URL must use https")
	}
	probe, err := url.Parse(s.LatencyTestURL)
	if err != nil || probe.Hostname() == "" || (probe.Scheme != "http" && probe.Scheme != "https") {
		return errors.New("latency test URL must use http or https")
	}
	return nil
}

type TrafficStats struct {
	UploadRate    int64 `json:"uploadRate"`
	DownloadRate  int64 `json:"downloadRate"`
	UploadTotal   int64 `json:"uploadTotal"`
	DownloadTotal int64 `json:"downloadTotal"`
	Connections   int   `json:"connections"`
}

type ConnectionStatus struct {
	State           string       `json:"state"`
	ActiveProfileID string       `json:"activeProfileId,omitempty"`
	Mode            string       `json:"mode,omitempty"`
	Since           time.Time    `json:"since,omitempty"`
	LastError       string       `json:"lastError,omitempty"`
	ProxyPort       uint16       `json:"proxyPort,omitempty"`
	DirectProxyPort uint16       `json:"directProxyPort,omitempty"`
	Stats           TrafficStats `json:"stats"`
}

type DiagnosticEntry struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
}

func NewID() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", value[0:4], value[4:6], value[6:8], value[8:10], value[10:16])
}
