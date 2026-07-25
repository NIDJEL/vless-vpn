//go:build windows

package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/Microsoft/go-winio"
	"github.com/NIDJEL/vless-vpn/internal/core"
	"golang.org/x/sys/windows"
)

type Server struct {
	pipe          string
	engine        *core.Engine
	allowShutdown bool
	shutdown      chan struct{}
	shutdownOnce  sync.Once
}

func NewServer(pipe string, engine *core.Engine, allowShutdown bool) *Server {
	return &Server{
		pipe: pipe, engine: engine, allowShutdown: allowShutdown,
		shutdown: make(chan struct{}),
	}
}

func (s *Server) ShutdownRequested() <-chan struct{} { return s.shutdown }

func (s *Server) Serve(ctx context.Context) error {
	securityDescriptor, err := currentUserPipeSecurityDescriptor()
	if err != nil {
		return fmt.Errorf("build control pipe security descriptor: %w", err)
	}
	listener, err := winio.ListenPipe(s.pipe, &winio.PipeConfig{
		SecurityDescriptor: securityDescriptor,
		InputBufferSize:    64 * 1024,
		OutputBufferSize:   64 * 1024,
	})
	if err != nil {
		return fmt.Errorf("listen on control pipe: %w", err)
	}
	defer listener.Close()
	go func() {
		select {
		case <-ctx.Done():
			listener.Close()
		case <-s.shutdown:
			listener.Close()
		}
	}()
	for {
		connection, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil || isClosedError(err) {
				return nil
			}
			return err
		}
		go s.handle(connection)
	}
}

func currentUserPipeSecurityDescriptor() (string, error) {
	tokenUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	if tokenUser.User.Sid == nil {
		return "", errors.New("current user SID is unavailable")
	}
	return "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GRGW;;;" + tokenUser.User.Sid.String() + ")", nil
}

func (s *Server) handle(connection net.Conn) {
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(45 * time.Second))
	var request Request
	if err := json.NewDecoder(connection).Decode(&request); err != nil {
		return
	}
	response := Response{Version: ProtocolVersion, ID: request.ID}
	if request.Version != ProtocolVersion {
		response.Error = fmt.Sprintf("unsupported IPC version %d", request.Version)
		_ = json.NewEncoder(connection).Encode(response)
		return
	}
	payload, err := s.dispatch(request)
	if err != nil {
		response.Error = err.Error()
	} else {
		response.OK = true
		if payload != nil {
			response.Payload, _ = json.Marshal(payload)
		}
	}
	_ = json.NewEncoder(connection).Encode(response)
}

func (s *Server) dispatch(request Request) (any, error) {
	switch request.Command {
	case CommandPing:
		return map[string]any{"version": ProtocolVersion}, nil
	case CommandStart:
		var options core.StartOptions
		if err := json.Unmarshal(request.Payload, &options); err != nil {
			return nil, errors.New("invalid start request")
		}
		if current := s.engine.Status(); current.State != "stopped" && current.State != "error" {
			if err := s.engine.Stop(); err != nil {
				return nil, err
			}
		}
		if err := s.engine.Start(options); err != nil {
			return nil, err
		}
		return s.engine.Status(), nil
	case CommandStop:
		if err := s.engine.Stop(); err != nil {
			return nil, err
		}
		return s.engine.Status(), nil
	case CommandStatus:
		return s.engine.Status(), nil
	case CommandLatency:
		var options LatencyRequest
		if err := json.Unmarshal(request.Payload, &options); err != nil {
			return nil, errors.New("invalid latency request")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		duration, err := s.engine.Latency(ctx, options.Profile, options.Settings, options.DataDirectory)
		if err != nil {
			return nil, err
		}
		return LatencyResponse{Duration: duration, MS: duration.Milliseconds()}, nil
	case CommandShutdown:
		if !s.allowShutdown {
			return nil, errors.New("shutdown is not allowed for the installed service")
		}
		_ = s.engine.Stop()
		s.shutdownOnce.Do(func() { close(s.shutdown) })
		return map[string]bool{"stopped": true}, nil
	default:
		return nil, fmt.Errorf("unknown IPC command %q", request.Command)
	}
}

func isClosedError(err error) bool {
	return errors.Is(err, net.ErrClosed) || errors.Is(err, context.Canceled)
}
