package subscription

import (
	"encoding/base64"
	"testing"
)

const testLink = "vless://24aa6d78-ced7-4661-9b6c-28b2b41152b5@example.com:443?security=reality&type=tcp&sni=example.com&pbk=key#Server"

func TestParseRawAndBase64(t *testing.T) {
	for _, payload := range [][]byte{
		[]byte(testLink),
		[]byte(base64.StdEncoding.EncodeToString([]byte(testLink))),
		[]byte(base64.RawURLEncoding.EncodeToString([]byte(testLink))),
	} {
		profiles, errs := ParsePayload(payload, "subscription-id")
		if len(profiles) != 1 || len(errs) != 0 {
			t.Fatalf("profiles=%d errors=%v", len(profiles), errs)
		}
		if profiles[0].SourceID != "subscription-id" || profiles[0].ID == "" {
			t.Fatalf("missing source metadata: %#v", profiles[0])
		}
	}
}

func TestStableIDs(t *testing.T) {
	first, _ := ParsePayload([]byte(testLink), "subscription-id")
	second, _ := ParsePayload([]byte(testLink), "subscription-id")
	if first[0].ID != second[0].ID {
		t.Fatalf("subscription profile ID changed: %s != %s", first[0].ID, second[0].ID)
	}
}

func TestIDsAreScopedToSubscription(t *testing.T) {
	first, _ := ParsePayload([]byte(testLink), "subscription-a")
	second, _ := ParsePayload([]byte(testLink), "subscription-b")
	if first[0].ID == second[0].ID {
		t.Fatal("same profile from different subscriptions must not share an ID")
	}
}
