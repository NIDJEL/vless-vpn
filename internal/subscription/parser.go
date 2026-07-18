package subscription

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/NIDJEL/vless-vpn/internal/model"
	"github.com/NIDJEL/vless-vpn/internal/vless"
)

func ParsePayload(payload []byte, sourceID string) ([]model.Profile, []error) {
	if len(payload) == 0 {
		return nil, []error{errors.New("subscription is empty")}
	}
	text := strings.TrimSpace(string(payload))
	if !strings.Contains(strings.ToLower(text), "vless://") {
		if decoded, ok := decodeBase64(text); ok {
			text = string(decoded)
		}
	}
	profiles, parseErrors := vless.ParseMany(text)
	for i := range profiles {
		profiles[i].SourceID = sourceID
		profiles[i].ID = stableProfileID(sourceID, vless.Identity(profiles[i]))
	}
	return profiles, parseErrors
}

func decodeBase64(value string) ([]byte, bool) {
	compact := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, value)
	encodings := []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding}
	for _, encoding := range encodings {
		if decoded, err := encoding.DecodeString(compact); err == nil && len(decoded) > 0 {
			return decoded, true
		}
	}
	return nil, false
}

func stableProfileID(sourceID, identity string) string {
	digest := sha256.Sum256([]byte(sourceID + "\x00" + identity))
	value := hex.EncodeToString(digest[:])[:32]
	return value[0:8] + "-" + value[8:12] + "-" + value[12:16] + "-" + value[16:20] + "-" + value[20:32]
}
