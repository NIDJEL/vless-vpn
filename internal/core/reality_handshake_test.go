//go:build with_utls

package core

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/model"
	utls "github.com/metacubex/utls"
	boxtls "github.com/sagernet/sing-box/common/tls"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/logger"
)

// Inspect the actual wire handshake rather than pinning a particular fork:
// Xray 26.9.8+ requires the hybrid share before an optional X25519 share.
func TestRealityClientAdvertisesHybridKeyShare(t *testing.T) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	profile := profileFor(model.TransportTCP, model.SecurityReality)
	profile.RealityPublicKey = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	config, err := BuildConfig(baseOptions(profile))
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Outbounds []struct {
			TLS option.OutboundTLSOptions `json:"tls"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal(config, &parsed); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	tlsConfig, err := boxtls.NewClient(ctx, logger.NOP(), profile.Server, parsed.Outbounds[0].TLS)
	if err != nil {
		t.Fatal(err)
	}
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = boxtls.ClientHandshake(ctx, client, tlsConfig)
	}()
	_ = server.SetReadDeadline(time.Now().Add(3 * time.Second))
	var header [5]byte
	if _, err := io.ReadFull(server, header[:]); err != nil {
		t.Fatal(err)
	}
	if header[0] != 22 {
		t.Fatalf("expected a TLS handshake record, got %d", header[0])
	}
	record := make([]byte, binary.BigEndian.Uint16(header[3:]))
	if _, err := io.ReadFull(server, record); err != nil {
		t.Fatal(err)
	}
	_ = server.Close()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("REALITY handshake did not stop after the test peer closed")
	}
	hello := utls.UnmarshalClientHello(record)
	if hello == nil {
		t.Fatal("invalid TLS ClientHello")
	}
	hybrid, classical := -1, -1
	for i, share := range hello.KeyShares {
		switch share.Group {
		case utls.X25519MLKEM768:
			hybrid = i
		case utls.X25519:
			classical = i
		}
	}
	if hybrid < 0 || (classical >= 0 && hybrid > classical) {
		t.Fatalf("REALITY ClientHello must put X25519MLKEM768 before X25519: hybrid=%d, classical=%d", hybrid, classical)
	}
}
