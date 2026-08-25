//go:build windows

package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type InstalledBrowser struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Icon string `json:"icon,omitempty"`
}

func ListInstalledBrowsers() []InstalledBrowser {
	programFiles := os.Getenv("ProgramFiles")
	programFilesX86 := os.Getenv("ProgramFiles(x86)")
	localAppData := os.Getenv("LOCALAPPDATA")
	candidates := []InstalledBrowser{
		{ID: "chrome", Name: "Google Chrome", Path: filepath.Join(programFiles, "Google", "Chrome", "Application", "chrome.exe")},
		{ID: "chrome-user", Name: "Google Chrome", Path: filepath.Join(localAppData, "Google", "Chrome", "Application", "chrome.exe")},
		{ID: "edge", Name: "Microsoft Edge", Path: filepath.Join(programFilesX86, "Microsoft", "Edge", "Application", "msedge.exe")},
		{ID: "edge-x64", Name: "Microsoft Edge", Path: filepath.Join(programFiles, "Microsoft", "Edge", "Application", "msedge.exe")},
		{ID: "brave", Name: "Brave", Path: filepath.Join(programFiles, "BraveSoftware", "Brave-Browser", "Application", "brave.exe")},
		{ID: "brave-user", Name: "Brave", Path: filepath.Join(localAppData, "BraveSoftware", "Brave-Browser", "Application", "brave.exe")},
		{ID: "firefox", Name: "Mozilla Firefox", Path: filepath.Join(programFiles, "Mozilla Firefox", "firefox.exe")},
		{ID: "firefox-x86", Name: "Mozilla Firefox", Path: filepath.Join(programFilesX86, "Mozilla Firefox", "firefox.exe")},
		{ID: "vivaldi", Name: "Vivaldi", Path: filepath.Join(localAppData, "Vivaldi", "Application", "vivaldi.exe")},
	}
	seen := make(map[string]struct{})
	result := make([]InstalledBrowser, 0, len(candidates))
	for _, browser := range candidates {
		if browser.Path == "" || !filepath.IsAbs(browser.Path) {
			continue
		}
		if info, err := os.Stat(browser.Path); err != nil || info.IsDir() {
			continue
		}
		key := strings.ToLower(filepath.Clean(browser.Path))
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		browser.Path = filepath.Clean(browser.Path)
		browser.Icon = executableIconDataURL(browser.Path)
		result = append(result, browser)
	}
	return result
}

func LaunchBrowserWorkspace(browserID, route string, proxyPort uint16, rawURLs []string, dataDirectory string) error {
	if proxyPort == 0 {
		return errors.New("local browser proxy is not available")
	}
	workspaceName, err := browserWorkspaceName(browserID, route)
	if err != nil {
		return err
	}
	var selected InstalledBrowser
	for _, browser := range ListInstalledBrowsers() {
		if browser.ID == browserID {
			selected = browser
			break
		}
	}
	if selected.Path == "" {
		return errors.New("selected browser is not installed")
	}
	urls, err := normalizeBrowserURLs(rawURLs)
	if err != nil {
		return err
	}
	workspace := filepath.Join(dataDirectory, "browser-workspaces", workspaceName)
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		return err
	}
	var arguments []string
	if strings.EqualFold(filepath.Base(selected.Path), "firefox.exe") {
		if err := writeFirefoxProxyPreferences(workspace, proxyPort); err != nil {
			return err
		}
		arguments = []string{"-no-remote", "-profile", workspace}
	} else {
		arguments = []string{
			"--user-data-dir=" + workspace,
			"--proxy-server=socks5://127.0.0.1:" + strconv.Itoa(int(proxyPort)),
			"--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE localhost",
			"--no-first-run", "--no-default-browser-check",
		}
	}
	arguments = append(arguments, urls...)
	command := exec.Command(selected.Path, arguments...)
	if err := command.Start(); err != nil {
		return fmt.Errorf("start %s: %w", selected.Name, err)
	}
	return command.Process.Release()
}

func browserWorkspaceName(browserID, route string) (string, error) {
	if route != "vpn" && route != "direct" {
		return "", fmt.Errorf("unsupported browser route %q", route)
	}
	if browserID == "" || strings.ContainsAny(browserID, `/\\`) || filepath.Base(browserID) != browserID {
		return "", errors.New("invalid browser identifier")
	}
	return route + "-" + browserID, nil
}

func normalizeBrowserURLs(input []string) ([]string, error) {
	if len(input) > 32 {
		return nil, errors.New("no more than 32 browser tabs are allowed")
	}
	result := make([]string, 0, len(input))
	for _, value := range input {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		parsed, err := url.Parse(value)
		if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return nil, fmt.Errorf("browser tab must be an http(s) URL: %q", value)
		}
		result = append(result, parsed.String())
	}
	return result, nil
}

func writeFirefoxProxyPreferences(profileDirectory string, proxyPort uint16) error {
	preferences := []string{
		`user_pref("network.proxy.type", 1);`,
		`user_pref("network.proxy.socks", "127.0.0.1");`,
		fmt.Sprintf(`user_pref("network.proxy.socks_port", %d);`, proxyPort),
		`user_pref("network.proxy.socks_version", 5);`,
		`user_pref("network.proxy.socks_remote_dns", true);`,
		`user_pref("network.proxy.no_proxies_on", "localhost, 127.0.0.1");`,
		`user_pref("network.trr.mode", 5);`,
		`user_pref("browser.shell.checkDefaultBrowser", false);`,
	}
	// Marshal once so an accidental newline/control character can never turn a
	// future dynamic preference value into executable JavaScript.
	if _, err := json.Marshal(preferences); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(profileDirectory, "user.js"), []byte(strings.Join(preferences, "\r\n")+"\r\n"), 0o600)
}
