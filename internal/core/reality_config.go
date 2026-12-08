package core

import (
	"encoding/json"
	"errors"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

const xrayVersion = "26.11.9"

func usesXrayReality(profile model.Profile) bool {
	return profile.Protocol == model.ProtocolVLESS && profile.Security == model.SecurityReality &&
		(profile.Transport == model.TransportTCP || profile.Transport == model.TransportGRPC)
}

func buildXrayRealityConfig(profile model.Profile, port uint16, interfaceName string) ([]byte, error) {
	profile.Normalize()
	if err := profile.Validate(); err != nil {
		return nil, err
	}
	if !usesXrayReality(profile) || port == 0 {
		return nil, errors.New("Xray REALITY requires TCP or gRPC and a local proxy port")
	}
	user := map[string]any{"id": profile.UserID, "encryption": "none"}
	if profile.Flow != "" {
		user["flow"] = profile.Flow
	}
	sockopt := map[string]any{}
	if interfaceName != "" {
		sockopt["interface"] = interfaceName
	}
	stream := map[string]any{
		"network": profile.Transport, "security": "reality", "sockopt": sockopt,
		"realitySettings": map[string]any{
			"serverName": profile.SNI, "fingerprint": profile.Fingerprint,
			"publicKey": profile.RealityPublicKey, "shortId": profile.RealityShortID, "spiderX": "/",
		},
		// Split only the authenticated ClientHello. Application traffic is
		// untouched; encryption and REALITY verification stay enabled.
		"finalmask": map[string]any{"tcp": []any{map[string]any{
			"type": "fragment", "settings": map[string]any{
				"packets": "tlshello", "lengths": []string{"100-200"}, "delays": []string{"10-20"},
			},
		}}},
	}
	if profile.Transport == model.TransportGRPC {
		stream["grpcSettings"] = map[string]any{"serviceName": profile.ServiceName}
	}
	config := map[string]any{
		"log": map[string]any{"loglevel": "warning", "access": "none"},
		"inbounds": []any{map[string]any{
			"listen": "127.0.0.1", "port": port, "protocol": "socks",
			"settings": map[string]any{"auth": "noauth", "udp": true},
		}},
		"outbounds": []any{map[string]any{
			"tag": "reality", "protocol": "vless", "streamSettings": stream,
			"settings": map[string]any{"vnext": []any{map[string]any{
				"address": profile.Server, "port": profile.Port, "users": []any{user},
			}}},
		}},
	}
	return json.Marshal(config)
}
