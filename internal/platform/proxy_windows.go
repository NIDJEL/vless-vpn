//go:build windows

package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const internetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

var defaultProxyBypassRules = []string{
	"<local>", "localhost", "127.*", "[::1]",
	"10.*", "192.168.*", "169.254.*",
	"172.16.*", "172.17.*", "172.18.*", "172.19.*", "172.2*", "172.30.*", "172.31.*",
	// Russian sites use the user's direct connection and therefore their
	// regular Russian public IP. xn--p1ai is the ASCII form of .рф.
	"*.ru", "*.xn--p1ai",
	"vk.com", "*.vk.com", "userapi.com", "*.userapi.com",
	"vkuseraudio.net", "*.vkuseraudio.net", "vkuserlive.net", "*.vkuserlive.net", "vk-cdn.net", "*.vk-cdn.net",
	"yandex.com", "*.yandex.com", "yandex.net", "*.yandex.net", "yastatic.net", "*.yastatic.net",
	"mycdn.me", "*.mycdn.me", "2gis.com", "*.2gis.com",
	"avito.st", "*.avito.st", "avcdn.net", "*.avcdn.net",
	"ozonusercontent.com", "*.ozonusercontent.com", "wbstatic.net", "*.wbstatic.net",
}

var (
	wininet                = windows.NewLazySystemDLL("wininet.dll")
	procInternetSetOptionW = wininet.NewProc("InternetSetOptionW")
)

type ProxySnapshot struct {
	Enabled       uint64    `json:"enabled"`
	Server        string    `json:"server"`
	Override      string    `json:"override"`
	AppliedServer string    `json:"appliedServer"`
	SavedAt       time.Time `json:"savedAt"`
}

type ProxyManager struct {
	statePath string
}

func NewProxyManager(dataDirectory string) *ProxyManager {
	return &ProxyManager{statePath: filepath.Join(dataDirectory, "proxy-state.json")}
}

func (p *ProxyManager) HasSnapshot() bool {
	_, err := os.Stat(p.statePath)
	return err == nil
}

func (p *ProxyManager) Enable(port uint16) error {
	if port == 0 {
		return errors.New("proxy port is required")
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	enabled, _, _ := key.GetIntegerValue("ProxyEnable")
	server, _, _ := key.GetStringValue("ProxyServer")
	override, _, _ := key.GetStringValue("ProxyOverride")
	applied := fmt.Sprintf("127.0.0.1:%d", port)
	snapshot := ProxySnapshot{
		Enabled: enabled, Server: server, Override: override,
		AppliedServer: applied, SavedAt: time.Now().UTC(),
	}
	if err := writeJSONAtomic(p.statePath, snapshot); err != nil {
		return err
	}
	if err := key.SetDWordValue("ProxyEnable", 1); err != nil {
		return err
	}
	if err := key.SetStringValue("ProxyServer", applied); err != nil {
		return err
	}
	if err := key.SetStringValue("ProxyOverride", buildProxyOverride(override)); err != nil {
		return err
	}
	refreshInternetSettings()
	return nil
}

func buildProxyOverride(existing string) string {
	rules := make([]string, 0, len(defaultProxyBypassRules)+8)
	seen := make(map[string]struct{}, len(defaultProxyBypassRules)+8)
	add := func(rule string) {
		rule = strings.TrimSpace(rule)
		if rule == "" {
			return
		}
		key := strings.ToLower(rule)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		rules = append(rules, rule)
	}
	for _, rule := range strings.Split(existing, ";") {
		add(rule)
	}
	for _, rule := range defaultProxyBypassRules {
		add(rule)
	}
	return strings.Join(rules, ";")
}

func (p *ProxyManager) Restore() error {
	data, err := os.ReadFile(p.statePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var snapshot ProxySnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	current, _, _ := key.GetStringValue("ProxyServer")
	if current != snapshot.AppliedServer {
		return os.Remove(p.statePath)
	}
	if err := key.SetDWordValue("ProxyEnable", uint32(snapshot.Enabled)); err != nil {
		return err
	}
	if snapshot.Server == "" {
		_ = key.DeleteValue("ProxyServer")
	} else if err := key.SetStringValue("ProxyServer", snapshot.Server); err != nil {
		return err
	}
	if snapshot.Override == "" {
		_ = key.DeleteValue("ProxyOverride")
	} else if err := key.SetStringValue("ProxyOverride", snapshot.Override); err != nil {
		return err
	}
	refreshInternetSettings()
	return os.Remove(p.statePath)
}

func refreshInternetSettings() {
	const (
		internetOptionSettingsChanged = 39
		internetOptionRefresh         = 37
	)
	procInternetSetOptionW.Call(0, internetOptionSettingsChanged, 0, 0)
	procInternetSetOptionW.Call(0, internetOptionRefresh, 0, 0)
}

func writeJSONAtomic(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".proxy-*.tmp")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	source, _ := windows.UTF16PtrFromString(name)
	destination, _ := windows.UTF16PtrFromString(path)
	if err := windows.MoveFileEx(source, destination, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return err
	}
	return nil
}

var _ = unsafe.Pointer(nil)
