package ipc

import (
	"encoding/json"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/core"
	"github.com/NIDJEL/vless-vpn/internal/model"
)

const (
	ProtocolVersion = 1
	ServicePipe     = `\\.\pipe\VlessVpnCore`

	CommandPing     = "ping"
	CommandStart    = "start"
	CommandStop     = "stop"
	CommandStatus   = "status"
	CommandLatency  = "latency"
	CommandShutdown = "shutdown"
)

type Request struct {
	Version int             `json:"version"`
	ID      string          `json:"id"`
	Command string          `json:"command"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type Response struct {
	Version int             `json:"version"`
	ID      string          `json:"id"`
	OK      bool            `json:"ok"`
	Error   string          `json:"error,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type LatencyRequest struct {
	Profile       model.Profile  `json:"profile"`
	Settings      model.Settings `json:"settings"`
	DataDirectory string         `json:"dataDirectory"`
}

type LatencyResponse struct {
	Duration time.Duration `json:"duration"`
	MS       int64         `json:"ms"`
}

func DurationMilliseconds(duration time.Duration) float64 {
	return float64(duration) / float64(time.Millisecond)
}

type StartRequest = core.StartOptions
