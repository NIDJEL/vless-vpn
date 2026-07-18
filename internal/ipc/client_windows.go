//go:build windows

package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Microsoft/go-winio"
	"github.com/NIDJEL/vless-vpn/internal/model"
)

type Client struct {
	Pipe string
}

func (c Client) Call(ctx context.Context, command string, input any, output any) error {
	if c.Pipe == "" {
		return errors.New("control pipe is not configured")
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return err
	}
	request := Request{
		Version: ProtocolVersion, ID: model.NewID(), Command: command, Payload: payload,
	}
	connection, err := winio.DialPipeContext(ctx, c.Pipe)
	if err != nil {
		return err
	}
	defer connection.Close()
	deadline := time.Now().Add(45 * time.Second)
	if value, ok := ctx.Deadline(); ok && value.Before(deadline) {
		deadline = value
	}
	_ = connection.SetDeadline(deadline)
	if err := json.NewEncoder(connection).Encode(request); err != nil {
		return err
	}
	var response Response
	if err := json.NewDecoder(connection).Decode(&response); err != nil {
		return err
	}
	if response.Version != ProtocolVersion || response.ID != request.ID {
		return errors.New("invalid IPC response")
	}
	if !response.OK {
		if response.Error == "" {
			response.Error = "core request failed"
		}
		return fmt.Errorf("%s", response.Error)
	}
	if output != nil && len(response.Payload) > 0 {
		return json.Unmarshal(response.Payload, output)
	}
	return nil
}

func (c Client) Ping(ctx context.Context) error {
	return c.Call(ctx, CommandPing, nil, nil)
}
