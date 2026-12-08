package core

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/model"
	"github.com/NIDJEL/vless-vpn/internal/vless"
)

// This opt-in integration check exercises the exact core used by the GUI
// without changing Windows proxy settings or the active VPN session.
func TestLiveRealityProfile(t *testing.T) {
	profileFile := os.Getenv("VLESSVPN_TEST_REALITY_PROFILE_FILE")
	if profileFile == "" {
		t.Skip("VLESSVPN_TEST_REALITY_PROFILE_FILE is not set")
	}
	data, err := os.ReadFile(profileFile)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := vless.ParseURI(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal("could not parse the REALITY test profile")
	}
	if profile.Security != model.SecurityReality {
		t.Fatal("the test profile must use REALITY")
	}
	settings := model.DefaultSettings()
	settings.BypassRussianServices = false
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
	options := StartOptions{
		Profile: profile, Settings: settings, Mode: model.ModeSystemProxy,
		DataDirectory: t.TempDir(), ProxyPort: ports[0], DirectProxyPort: ports[1],
		ControllerPort: ports[2], ControllerSecret: RandomSecret(),
	}
	engine := NewEngine()
	if err := engine.Start(options); err != nil {
		t.Fatal(err)
	}
	if engine.reality == nil {
		t.Fatal("the REALITY profile did not use Xray")
	}
	t.Cleanup(func() {
		if err := engine.Stop(); err != nil {
			t.Error(err)
		}
	})
	for attempt := 1; attempt <= 3; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		started := time.Now()
		err := probeThroughTunnel(ctx, options)
		elapsed := time.Since(started)
		cancel()
		if err != nil {
			t.Fatalf("REALITY tunnel attempt %d failed: %v", attempt, err)
		}
		t.Logf("REALITY tunnel attempt %d passed in %s", attempt, elapsed.Round(time.Millisecond))
	}
	if expected := os.Getenv("VLESSVPN_TEST_EXPECTED_IP"); expected != "" {
		proxy, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(int(options.ProxyPort)))
		transport := &http.Transport{Proxy: http.ProxyURL(proxy)}
		defer transport.CloseIdleConnections()
		client := &http.Client{Transport: transport, Timeout: 15 * time.Second}
		response, err := client.Get("https://api.ipify.org")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(io.LimitReader(response.Body, 128))
		response.Body.Close()
		if err != nil || strings.TrimSpace(string(body)) != expected {
			t.Fatalf("unexpected exit IP: %q, %v", body, err)
		}
		t.Log("confirmed the expected exit IP through both cores")
	}
	testLiveUDPDNS(t, options.ProxyPort)
}

func testLiveUDPDNS(t *testing.T, port uint16) {
	t.Helper()
	dns := []byte{0x37, 0x19, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 3, 'c', 'o', 'm', 0, 0, 1, 0, 1}
	response := testSOCKSUDP(t, port, net.UDPAddr{IP: net.IPv4(1, 1, 1, 1), Port: 53}, dns)
	if len(response) < 12 || response[0] != 0x37 || response[1] != 0x19 || response[3]&15 != 0 || binary.BigEndian.Uint16(response[6:]) == 0 {
		t.Fatal("invalid DNS response through the REALITY tunnel")
	}
	t.Log("UDP DNS passed through sing-box and Xray")
}

func testSOCKSUDP(t *testing.T, port uint16, destination net.UDPAddr, payload []byte) []byte {
	t.Helper()
	control, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	_ = control.SetDeadline(time.Now().Add(10 * time.Second))
	_, err = control.Write([]byte{5, 1, 0})
	if err != nil {
		t.Fatal(err)
	}
	var negotiation [2]byte
	if _, err = io.ReadFull(control, negotiation[:]); err != nil || negotiation != [2]byte{5, 0} {
		t.Fatalf("SOCKS negotiation failed: %v", err)
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	_ = udp.SetDeadline(time.Now().Add(10 * time.Second))
	request := []byte{5, 3, 0, 1, 127, 0, 0, 1, 0, 0}
	binary.BigEndian.PutUint16(request[8:], uint16(udp.LocalAddr().(*net.UDPAddr).Port))
	if _, err = control.Write(request); err != nil {
		t.Fatal(err)
	}
	var header [4]byte
	if _, err = io.ReadFull(control, header[:]); err != nil || header[1] != 0 {
		t.Fatalf("SOCKS UDP association failed: %v", err)
	}
	var address net.IP
	switch header[3] {
	case 1:
		address = make([]byte, 4)
	case 4:
		address = make([]byte, 16)
	default:
		t.Fatal("unexpected SOCKS relay address type")
	}
	if _, err = io.ReadFull(control, address); err != nil {
		t.Fatal(err)
	}
	var portBytes [2]byte
	if _, err = io.ReadFull(control, portBytes[:]); err != nil {
		t.Fatal(err)
	}
	if address.IsUnspecified() {
		address = net.IPv4(127, 0, 0, 1)
	}
	datagram := append([]byte{0, 0, 0, 1}, destination.IP.To4()...)
	datagram = append(datagram, byte(destination.Port>>8), byte(destination.Port))
	datagram = append(datagram, payload...)
	if _, err = udp.WriteToUDP(datagram, &net.UDPAddr{IP: address, Port: int(binary.BigEndian.Uint16(portBytes[:]))}); err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 4096)
	count, _, err := udp.ReadFromUDP(buffer)
	if err != nil {
		t.Fatal(err)
	}
	if count < 10 {
		t.Fatal("truncated SOCKS UDP response")
	}
	offset := 10
	if buffer[3] == 4 {
		offset = 22
	}
	if buffer[3] == 3 {
		offset = 7 + int(buffer[4])
	}
	if count < offset {
		t.Fatal("truncated SOCKS UDP payload")
	}
	return append([]byte(nil), buffer[offset:count]...)
}
