//go:build windows

package main

import (
	"crypto/sha256"
	"embed"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/NIDJEL/vless-vpn/internal/host"
	"github.com/NIDJEL/vless-vpn/internal/platform"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	helper := flag.Bool("core-helper", false, "run the portable core helper")
	pipe := flag.String("pipe", "", "core helper control pipe")
	parentPID := flag.Uint("parent-pid", 0, "parent GUI process ID")
	cleanup := flag.Bool("cleanup", false, "restore per-user settings before uninstall")
	uninstallService := flag.Bool("uninstall-service", false, "stop and remove the Windows service")
	dataDirectory := flag.String("data-dir", "", "use a separate portable profile directory")
	importFile := flag.String("import-file", "", "import and select one VLESS profile from a local file")
	connectImported := flag.Bool("connect-imported", false, "connect the profile selected by --import-file")
	_ = flag.Bool("autostart", false, "started automatically with Windows")
	flag.Parse()
	if *uninstallService {
		if err := host.RemoveService(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *cleanup {
		if configDirectory, err := os.UserConfigDir(); err == nil {
			_ = platform.NewProxyManager(filepath.Join(configDirectory, "Vless VPN")).Restore()
		}
		_ = platform.SetLaunchAtLogin(false)
		return
	}
	if *helper {
		if err := host.RunHelper(*pipe, uint32(*parentPID)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	instanceName := "VlessVPN"
	if *dataDirectory != "" {
		absolute, err := filepath.Abs(*dataDirectory)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return
		}
		*dataDirectory = absolute
		sum := sha256.Sum256([]byte(strings.ToLower(absolute)))
		instanceName += fmt.Sprintf("-%x", sum[:8])
	}
	singleInstance, secondary, err := platform.AcquireSingleInstance(instanceName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if secondary {
		return
	}
	defer singleInstance.Close()
	var app *App
	if *dataDirectory != "" {
		app, err = newAppAtDirectory(*dataDirectory)
	} else {
		app, err = NewApp()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	app.singleInstance = singleInstance
	if *importFile != "" {
		id, importErr := app.importStartupProfile(*importFile)
		if importErr != nil {
			fmt.Fprintln(os.Stderr, importErr)
			return
		}
		if *connectImported {
			app.startupProfileID = id
		}
	}
	err = wails.Run(&options.App{
		Title: "Vless VPN " + appVersion, Width: 500, Height: 760, DisableResize: true,
		MinWidth: 500, MinHeight: 760, MaxWidth: 500, MaxHeight: 760,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 245, G: 247, B: 251, A: 1},
		OnStartup:        app.startup, OnShutdown: app.shutdown, OnBeforeClose: app.beforeClose,
		Bind: []any{app},
		Windows: &windows.Options{
			WebviewIsTransparent: false, WindowIsTranslucent: false,
			Theme: windows.Light, WebviewUserDataPath: "",
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
