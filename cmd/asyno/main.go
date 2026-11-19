// Command asyno configures programmable USB buttons.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

	"asyno/internal/application"
	"asyno/internal/cli"
	"asyno/internal/devices"
	"asyno/internal/devices/ch552"
	"asyno/internal/hid"
)

// version is set at release time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	os.Exit(cli.Run(ctx, os.Args[1:], cli.Env{
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Version: version,
		NewService: func(log *slog.Logger) *application.Service {
			transport := hid.System()
			// Per-device locks shared by every asyno process (CLI and workspace).
			var lockDir string
			if dir, err := os.UserCacheDir(); err == nil {
				lockDir = filepath.Join(dir, "Asyno", "locks")
			}
			// Supported hardware: add new drivers here.
			drivers := []devices.Driver{ch552.NewDriver(transport, log, lockDir)}
			var store application.Store // nil: records last only for this process
			if path, err := application.DefaultStorePath(); err == nil {
				store = &application.FileStore{Path: path}
			}
			return application.New(store, drivers...)
		},
		OpenBrowser: openBrowser,
	}))
}

// openBrowser launches the user's default browser. Only macOS talks to hardware today,
// but opening a URL is the one OS-specific thing outside the HID transport, so keep the
// other platforms' equivalents here.
func openBrowser(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "linux":
		return exec.Command("xdg-open", url).Start()
	}
	return fmt.Errorf("don't know how to open a browser on %s", runtime.GOOS)
}
