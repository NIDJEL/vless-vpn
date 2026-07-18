package subscription

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

func TestLiveSubscriptionWhenConfigured(t *testing.T) {
	address := os.Getenv("VLESSVPN_TEST_SUBSCRIPTION_URL")
	if address == "" {
		t.Skip("VLESSVPN_TEST_SUBSCRIPTION_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 16*time.Second)
	defer cancel()
	profiles, warnings, err := NewClient().Fetch(ctx, model.Subscription{ID: "live-test", URL: address})
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) == 0 {
		t.Fatalf("subscription returned no supported profiles (warnings: %d)", len(warnings))
	}
}
