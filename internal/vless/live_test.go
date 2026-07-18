package vless

import (
	"os"
	"testing"
)

func TestLiveURIWhenConfigured(t *testing.T) {
	address := os.Getenv("VLESSVPN_TEST_VLESS_URI")
	if address == "" {
		t.Skip("VLESSVPN_TEST_VLESS_URI is not set")
	}
	if _, err := ParseURI(address); err != nil {
		t.Fatal(err)
	}
}
