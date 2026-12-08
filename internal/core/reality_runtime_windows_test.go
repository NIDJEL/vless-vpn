//go:build windows

package core

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

func TestBundledXrayRepairsCorruptCache(t *testing.T) {
	directory := t.TempDir()
	path, err := ensureXrayExecutable(directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("corrupt cache"), 0600); err != nil {
		t.Fatal(err)
	}
	repaired, err := ensureXrayExecutable(directory)
	if err != nil {
		t.Fatal(err)
	}
	if repaired != path || !matchesFileHash(path, xrayExecutableSHA256) {
		t.Fatal("runtime cache was not repaired from the verified bundle")
	}
}

// Exercise both cores against a real local REALITY server, including a child
// crash/recovery. No external host, Windows route or system proxy is changed.
func TestRealityRuntimeRoundTripAndRecovery(t *testing.T) {
	executable, err := ensureXrayExecutable(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	target.EnableHTTP2 = true
	target.StartTLS()
	defer target.Close()
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "REALITY tunnel OK") }))
	defer destination.Close()
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	profile := profileFor(model.TransportTCP, model.SecurityReality)
	profile.Server = "127.0.0.1"
	profile.Port, err = FreePort()
	if err != nil {
		t.Fatal(err)
	}
	profile.SNI = "example.com"
	profile.Flow = "xtls-rprx-vision"
	profile.RealityPublicKey = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	serverConfig := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []any{map[string]any{
			"listen": "127.0.0.1", "port": profile.Port, "protocol": "vless",
			"settings": map[string]any{"clients": []any{map[string]any{"id": profile.UserID, "flow": profile.Flow}}, "decryption": "none"},
			"streamSettings": map[string]any{"network": "tcp", "security": "reality", "realitySettings": map[string]any{
				"dest": target.Listener.Addr().String(), "serverNames": []string{profile.SNI},
				"privateKey": base64.RawURLEncoding.EncodeToString(key.Bytes()), "shortIds": []string{profile.RealityShortID},
			}},
		}},
		"outbounds": []any{map[string]any{"protocol": "freedom", "settings": map[string]any{"finalRules": []any{map[string]any{"action": "allow"}}}}},
	}
	data, err := json.Marshal(serverConfig)
	if err != nil {
		t.Fatal(err)
	}
	serverPath := filepath.Join(t.TempDir(), "server.json")
	if err := os.WriteFile(serverPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	newTestXrayProcess(t, executable, serverPath, profile.Port)
	options := baseOptions(profile)
	options.DataDirectory = t.TempDir()
	options.Settings.LatencyTestURL = destination.URL
	options.ProxyPort, _ = FreePort()
	options.DirectProxyPort, _ = FreePort()
	options.ControllerPort, _ = FreePort()
	engine := NewEngine()
	if err := engine.Start(options); err != nil {
		t.Fatal(err)
	}
	defer engine.Stop()
	if engine.reality == nil {
		t.Fatal("REALITY did not start the bundled runtime")
	}
	proxy, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(int(options.ProxyPort)))
	transport := &http.Transport{Proxy: http.ProxyURL(proxy)}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 8 * time.Second}
	check := func() {
		t.Helper()
		response, err := client.Get(destination.URL)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || string(body) != "REALITY tunnel OK" {
			t.Fatalf("unexpected tunneled response: %q, %v", body, err)
		}
	}
	check()
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, peer, err := udp.ReadFromUDP(buffer)
			if err != nil {
				return
			}
			_, _ = udp.WriteToUDP(buffer[:n], peer)
		}
	}()
	if got := testSOCKSUDP(t, options.ProxyPort, *udp.LocalAddr().(*net.UDPAddr), []byte("REALITY UDP OK")); string(got) != "REALITY UDP OK" {
		t.Fatalf("UDP round trip failed: %q", got)
	}
	runtime := engine.reality
	runtime.mu.Lock()
	pid := runtime.command.Process.Pid
	_ = runtime.command.Process.Kill()
	done := runtime.done
	runtime.mu.Unlock()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("test child did not exit")
	}
	if err := engine.ensureRealityTransport(); err != nil {
		t.Fatal(err)
	}
	runtime.mu.Lock()
	if runtime.command.Process.Pid == pid {
		runtime.mu.Unlock()
		t.Fatal("the failed child was not replaced")
	}
	runtime.mu.Unlock()
	transport.CloseIdleConnections()
	check()
	if err := engine.Stop(); err != nil {
		t.Fatal(err)
	}
	if runtime.alive.Load() {
		t.Fatal("REALITY process survived engine shutdown")
	}
	connection, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(runtime.port))), 200*time.Millisecond)
	if err == nil {
		connection.Close()
		t.Fatal("REALITY port survived shutdown")
	}
}

func TestRealityRuntimeLogRedactsCredentials(t *testing.T) {
	log := &runtimeLog{}
	_, _ = log.Write([]byte("vless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@example.com:443?token=secret"))
	if strings.Contains(log.String(), "secret") || strings.Contains(log.String(), "24aa6d78") {
		t.Fatal("credentials appeared in the runtime log")
	}
}

// Keep the local server helper separate from the production client launcher.
func newTestXrayProcess(t *testing.T, executable, config string, port uint16) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	command := hiddenRuntimeCommand(ctx, executable, "run", "-config", config)
	log := &runtimeLog{}
	command.Stdout, command.Stderr = log, log
	if err := command.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait(); close(done) }()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
	t.Cleanup(stop)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		connection, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))), 100*time.Millisecond)
		if err == nil {
			connection.Close()
			return
		}
		select {
		case err := <-done:
			cancel()
			t.Fatalf("test Xray server exited: %v: %s", err, log.String())
		case <-time.After(25 * time.Millisecond):
		}
	}
	t.Fatal("test Xray server did not start: " + log.String())
}
