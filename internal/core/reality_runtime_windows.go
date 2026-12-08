//go:build windows

package core

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/NIDJEL/vless-vpn/internal/diagnostics"
	"github.com/NIDJEL/vless-vpn/internal/model"
	box "github.com/sagernet/sing-box"
	"golang.org/x/sys/windows"
)

//go:embed assets/xray-windows-amd64.zip
var bundledXray []byte

var xrayCacheMu sync.Mutex

const xrayArchiveSHA256 = "1262522266337b824f07beb8e1375786b437683b3890105469088f8e17e0a69d"
const xrayExecutableSHA256 = "1ca7a2cf61ba2c5d20b21a80d405b57933939751081cb289f07bd8ddf7cc3185"

type runtimeLog struct {
	mu   sync.Mutex
	data []byte
}

func (l *runtimeLog) Write(data []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.data = append(l.data, data...)
	if len(l.data) > 8192 {
		l.data = append([]byte(nil), l.data[len(l.data)-8192:]...)
	}
	return len(data), nil
}

func (l *runtimeLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return diagnostics.Sanitize(string(l.data))
}

type realityRuntime struct {
	mu            sync.Mutex
	ctx           context.Context
	profile       model.Profile
	port          uint16
	executable    string
	interfaceName string
	command       *exec.Cmd
	cancel        context.CancelFunc
	done          chan error
	job           windows.Handle
	alive         *atomic.Bool
	log           *runtimeLog
}

func prepareRealityOptions(options *StartOptions) error {
	if err := options.Normalize(); err != nil {
		return err
	}
	if !usesXrayReality(options.Profile) {
		return nil
	}
	for attempt := 0; attempt < 20; attempt++ {
		port, err := freePort()
		if err != nil {
			return err
		}
		if port != options.ProxyPort && port != options.DirectProxyPort && port != options.ControllerPort {
			options.RealityProxyPort = port
			return nil
		}
	}
	return errors.New("could not allocate a REALITY transport port")
}

func realityInterface(instance *box.Box, profile model.Profile) (string, error) {
	if address := net.ParseIP(profile.Server); address != nil && address.IsLoopback() {
		return "", nil
	}
	if network := instance.Network().DefaultNetworkInterface(); network != nil && network.Name != "" {
		return network.Name, nil
	}
	if monitor := instance.Network().InterfaceMonitor(); monitor != nil {
		if network := monitor.DefaultInterface(); network != nil && network.Name != "" {
			return network.Name, nil
		}
	}
	return "", errors.New("no physical network interface is available for REALITY")
}

func startRealityRuntime(ctx context.Context, options StartOptions, instance *box.Box) (*realityRuntime, error) {
	if options.RealityProxyPort == 0 {
		return nil, nil
	}
	executable, err := ensureXrayExecutable(options.DataDirectory)
	if err != nil {
		return nil, err
	}
	runtime := &realityRuntime{ctx: ctx, profile: options.Profile, port: options.RealityProxyPort, executable: executable}
	name, err := realityInterface(instance, options.Profile)
	if err != nil {
		return nil, err
	}
	if err := runtime.Ensure(name); err != nil {
		runtime.Stop()
		return nil, err
	}
	return runtime, nil
}

func (r *realityRuntime) Ensure(interfaceName string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.alive != nil && r.alive.Load() && r.interfaceName == interfaceName {
		return nil
	}
	r.stopLocked()
	if err := r.ctx.Err(); err != nil {
		return err
	}
	config, err := buildXrayRealityConfig(r.profile, r.port, interfaceName)
	if err != nil {
		return err
	}
	// Recheck the cached executable before every launch, including recovery.
	if !matchesFileHash(r.executable, xrayExecutableSHA256) {
		return errors.New("Xray runtime integrity check failed")
	}
	ctx, cancel := context.WithCancel(r.ctx)
	command := hiddenRuntimeCommand(ctx, r.executable, "run", "-config", "stdin:")
	command.Stdin = bytes.NewReader(config)
	log := &runtimeLog{}
	command.Stdout, command.Stderr = log, log
	job, err := createRealityJob()
	if err != nil {
		cancel()
		return fmt.Errorf("create REALITY process job: %w", err)
	}
	if err := command.Start(); err != nil {
		cancel()
		windows.CloseHandle(job)
		return fmt.Errorf("start Xray REALITY: %w", err)
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(command.Process.Pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, process)
		windows.CloseHandle(process)
	}
	if err != nil {
		cancel()
		_ = command.Wait()
		windows.CloseHandle(job)
		return fmt.Errorf("protect REALITY process lifetime: %w", err)
	}
	r.command, r.cancel, r.job, r.log = command, cancel, job, log
	r.done = make(chan error, 1)
	r.interfaceName = interfaceName
	// Each launch owns its state: a late Wait from the previous process must
	// never mark a replacement process as stopped.
	alive := &atomic.Bool{}
	alive.Store(true)
	r.alive = alive
	done := r.done
	go func() { err := command.Wait(); alive.Store(false); done <- err; close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !r.alive.Load() {
			r.stopLocked()
			return fmt.Errorf("Xray REALITY exited during startup: %s", log.String())
		}
		connection, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", r.port), 100*time.Millisecond)
		if err == nil {
			connection.Close()
			return nil
		}
		select {
		case <-ctx.Done():
			r.stopLocked()
			return ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
	}
	r.stopLocked()
	return fmt.Errorf("Xray REALITY did not open its local transport: %s", log.String())
}

func (r *realityRuntime) stopLocked() {
	if r.cancel != nil {
		r.cancel()
	}
	if r.job != 0 {
		windows.CloseHandle(r.job)
		r.job = 0
	}
	if r.done != nil {
		select {
		case <-r.done:
		case <-time.After(3 * time.Second):
		}
	}
	r.command, r.cancel, r.done = nil, nil, nil
	if r.alive != nil {
		r.alive.Store(false)
	}
}

func (r *realityRuntime) Stop() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopLocked()
}

func createRealityJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func hiddenRuntimeCommand(ctx context.Context, executable string, arguments ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, executable, arguments...)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return command
}

func matchesFileHash(path, expected string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return false
	}
	return hex.EncodeToString(hash.Sum(nil)) == expected
}

func ensureXrayExecutable(dataDirectory string) (string, error) {
	xrayCacheMu.Lock()
	defer xrayCacheMu.Unlock()
	if sha256Hex(bundledXray) != xrayArchiveSHA256 {
		return "", errors.New("bundled Xray archive integrity check failed")
	}
	directory := filepath.Join(dataDirectory, "cores", "xray-"+xrayVersion)
	path := filepath.Join(directory, "xray.exe")
	if matchesFileHash(path, xrayExecutableSHA256) {
		return path, nil
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	reader, err := zip.NewReader(bytes.NewReader(bundledXray), int64(len(bundledXray)))
	if err != nil {
		return "", err
	}
	var executable *zip.File
	for _, file := range reader.File {
		if file.Name == "xray.exe" {
			executable = file
			break
		}
	}
	if executable == nil || executable.UncompressedSize64 > 64<<20 {
		return "", errors.New("bundled Xray executable is missing or too large")
	}
	input, err := executable.Open()
	if err != nil {
		return "", err
	}
	defer input.Close()
	file, err := os.CreateTemp(directory, "xray-*.tmp")
	if err != nil {
		return "", err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	_, copyErr := io.Copy(file, io.LimitReader(input, 64<<20))
	closeErr := file.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if !matchesFileHash(temporary, xrayExecutableSHA256) {
		return "", errors.New("extracted Xray executable integrity check failed")
	}
	if err := os.Rename(temporary, path); err != nil {
		return "", err
	}
	return path, nil
}

func sha256Hex(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
