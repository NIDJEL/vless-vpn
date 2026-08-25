package core

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/model"
	"github.com/NIDJEL/vless-vpn/internal/storage"
	"github.com/NIDJEL/vless-vpn/internal/vless"
)

func TestLiveGRPCPerformance(t *testing.T) {
	profileURI := os.Getenv("VLESSVPN_TEST_VLESS_URI")
	if profileURI == "" {
		t.Skip("VLESSVPN_TEST_VLESS_URI is not set")
	}
	profile, err := vless.ParseURI(profileURI)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Transport != model.TransportGRPC {
		t.Skip("live performance test requires a gRPC profile")
	}

	proxyPort, err := FreePort()
	if err != nil {
		t.Fatal(err)
	}
	directProxyPort, err := FreePort()
	if err != nil {
		t.Fatal(err)
	}
	for directProxyPort == proxyPort {
		directProxyPort, err = FreePort()
		if err != nil {
			t.Fatal(err)
		}
	}
	controllerPort, err := FreePort()
	if err != nil {
		t.Fatal(err)
	}
	for controllerPort == proxyPort || controllerPort == directProxyPort {
		controllerPort, err = FreePort()
		if err != nil {
			t.Fatal(err)
		}
	}
	settings := model.DefaultSettings()
	settings.BypassRussianServices = false
	engine := NewEngine()
	err = engine.Start(StartOptions{
		Profile:          profile,
		Settings:         settings,
		Mode:             model.ModeSystemProxy,
		DataDirectory:    t.TempDir(),
		ProxyPort:        proxyPort,
		DirectProxyPort:  directProxyPort,
		ControllerPort:   controllerPort,
		ControllerSecret: RandomSecret(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if stopErr := engine.Stop(); stopErr != nil {
			t.Errorf("stop engine: %v", stopErr)
		}
	})

	proxyURL, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", proxyPort))
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{
		Proxy:             http.ProxyURL(proxyURL),
		ForceAttemptHTTP2: true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 15 * time.Second}

	const downloadBytes = int64(2_000_000)
	for attempt := 1; attempt <= 3; attempt++ {
		if attempt == 2 {
			engine.mu.Lock()
			engine.lastTrafficAt = time.Time{}
			engine.mu.Unlock()
			if !engine.resetNetwork() {
				t.Fatal("running engine did not reset its network state")
			}
		}
		request, err := http.NewRequestWithContext(
			context.Background(),
			http.MethodGet,
			fmt.Sprintf("https://speed.cloudflare.com/__down?bytes=%d&attempt=%d", downloadBytes, attempt),
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		started := time.Now()
		response, err := client.Do(request)
		if err != nil {
			t.Fatalf("download %d: %v", attempt, err)
		}
		readBytes, readErr := io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if readErr != nil {
			t.Fatalf("download %d body: %v", attempt, readErr)
		}
		if response.StatusCode >= http.StatusInternalServerError {
			t.Fatalf("download %d returned HTTP %d", attempt, response.StatusCode)
		}
		if readBytes != downloadBytes {
			t.Fatalf("download %d returned %d bytes, want %d", attempt, readBytes, downloadBytes)
		}
		elapsed := time.Since(started)
		t.Logf(
			"download %d: %d bytes in %s (%.2f MiB/s)",
			attempt,
			readBytes,
			elapsed.Round(time.Millisecond),
			float64(readBytes)/elapsed.Seconds()/(1024*1024),
		)
	}
}

func TestLiveStoredProfile(t *testing.T) {
	if os.Getenv("VLESSVPN_TEST_STORED_PROFILE") != "1" {
		t.Skip("VLESSVPN_TEST_STORED_PROFILE is not enabled")
	}
	profile, settings, dataDirectory := loadStoredProfile(t)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	duration, err := NewEngine().Latency(ctx, profile, settings, dataDirectory)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("stored %s/%s profile passed the full tunnel test in %s", profile.Transport, profile.Security, duration.Round(time.Millisecond))
}

func TestLiveStoredProfileDirectBrowserRoute(t *testing.T) {
	if os.Getenv("VLESSVPN_TEST_STORED_PROFILE") != "1" {
		t.Skip("VLESSVPN_TEST_STORED_PROFILE is not enabled")
	}
	profile, settings, dataDirectory := loadStoredProfile(t)
	ports := make([]uint16, 0, 3)
	for len(ports) < 3 {
		port, err := FreePort()
		if err != nil {
			t.Fatal(err)
		}
		duplicate := false
		for _, existing := range ports {
			duplicate = duplicate || existing == port
		}
		if !duplicate {
			ports = append(ports, port)
		}
	}
	settings.Mode = model.ModeSystemProxy
	settings.BypassRussianServices = false
	engine := NewEngine()
	err := engine.Start(StartOptions{
		Profile: profile, Settings: settings, Mode: model.ModeSystemProxy,
		DataDirectory: dataDirectory, ProxyPort: ports[0], DirectProxyPort: ports[1],
		ControllerPort: ports[2], ControllerSecret: RandomSecret(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := engine.Stop(); err != nil {
			t.Errorf("stop engine: %v", err)
		}
	})
	proxyURL, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", ports[1]))
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{Proxy: http.ProxyURL(proxyURL), ForceAttemptHTTP2: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, settings.LatencyTestURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("direct browser route: %v", err)
	}
	response.Body.Close()
	if response.StatusCode >= http.StatusInternalServerError {
		t.Fatalf("direct browser route returned HTTP %d", response.StatusCode)
	}
	t.Log("loopback-only direct browser route passed a live HTTPS request")
}

func loadStoredProfile(t *testing.T) (model.Profile, model.Settings, string) {
	t.Helper()
	configDirectory, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.New(filepath.Join(configDirectory, "Vless VPN"), storage.NewDPAPIProtector())
	if err != nil {
		t.Fatal(err)
	}
	settings := store.Settings()
	profile, ok := store.Profile(settings.LastProfileID)
	if !ok {
		profiles := store.Profiles()
		if len(profiles) == 0 {
			t.Fatal("stored profile was not found")
		}
		profile = profiles[0]
	}
	return profile, settings, store.Directory()
}
