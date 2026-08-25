//go:build windows

package platform

import "testing"

func TestNormalizeBrowserURLs(t *testing.T) {
	urls, err := normalizeBrowserURLs([]string{" https://example.com/a ", "", "http://example.org"})
	if err != nil || len(urls) != 2 || urls[0] != "https://example.com/a" {
		t.Fatalf("unexpected URLs: %#v %v", urls, err)
	}
	if _, err := normalizeBrowserURLs([]string{"file:///C:/secret.txt"}); err == nil {
		t.Fatal("local file URL was accepted")
	}
}

func TestBrowserWorkspaceNameSeparatesRoutes(t *testing.T) {
	vpn, err := browserWorkspaceName("chrome", "vpn")
	if err != nil || vpn != "vpn-chrome" {
		t.Fatalf("unexpected VPN workspace: %q %v", vpn, err)
	}
	direct, err := browserWorkspaceName("chrome", "direct")
	if err != nil || direct != "direct-chrome" || direct == vpn {
		t.Fatalf("unexpected direct workspace: %q %v", direct, err)
	}
	if _, err := browserWorkspaceName("../chrome", "direct"); err == nil {
		t.Fatal("unsafe browser identifier was accepted")
	}
	if _, err := browserWorkspaceName("chrome", "unknown"); err == nil {
		t.Fatal("unknown route was accepted")
	}
}
