//go:build windows

package storage

import (
	"bytes"
	"testing"
)

func TestDPAPICurrentUserRoundTrip(t *testing.T) {
	protector := NewDPAPIProtector()
	plain := []byte("VLESS private profile test data")
	ciphertext, err := protector.Protect(plain)
	if err != nil {
		t.Fatalf("protect: %v", err)
	}
	if bytes.Equal(ciphertext, plain) {
		t.Fatal("DPAPI returned plaintext")
	}
	decoded, err := protector.Unprotect(ciphertext)
	if err != nil {
		t.Fatalf("unprotect: %v", err)
	}
	if !bytes.Equal(decoded, plain) {
		t.Fatalf("round trip mismatch: %q", decoded)
	}
}
