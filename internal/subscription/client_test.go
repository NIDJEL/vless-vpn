package subscription

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

func TestFetchRejectsOversizedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		response.WriteHeader(http.StatusOK)
		_, _ = response.Write([]byte(strings.Repeat("x", maxPayloadSize+1)))
	}))
	defer server.Close()
	client := NewClient()
	_, _, err := client.Fetch(context.Background(), model.Subscription{ID: "test", Name: "test", URL: server.URL})
	if err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("expected size error, got %v", err)
	}
}

func TestFetchPreservesValidProfilesWhenSomeLinesFail(t *testing.T) {
	payload := testLink + "\n" + "vless://invalid@example.com:443?security=tls&type=tcp&sni=example.com"
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		_, _ = response.Write([]byte(payload))
	}))
	defer server.Close()
	profiles, warnings, err := NewClient().Fetch(context.Background(), model.Subscription{ID: "test", URL: server.URL})
	if err != nil || len(profiles) != 1 || len(warnings) != 1 {
		t.Fatalf("profiles=%d warnings=%d err=%v", len(profiles), len(warnings), err)
	}
}
