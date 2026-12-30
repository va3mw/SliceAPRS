// sliceaprs-gui is the SliceAPRS desktop app for Windows and Linux: the same
// receiver as the headless program, with its GUI in a window (Wails). It
// also serves the page over HTTP on the port set in Settings.
//
// Build (no Wails CLI needed):
//
//	Windows: go build -tags desktop,production -ldflags "-H windowsgui" ./cmd/sliceaprs-gui
//	Linux:   go build -tags desktop,production,webkit2_41 ./cmd/sliceaprs-gui
//	         (needs CGO and libgtk-3-dev, libwebkit2gtk-4.1-dev)
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"github.com/va3mw/SliceAPRS/internal/app"
	"github.com/va3mw/SliceAPRS/internal/config"
	"github.com/va3mw/SliceAPRS/internal/wailssetup"
	"github.com/va3mw/SliceAPRS/internal/web"
	"github.com/va3mw/SliceAPRS/internal/winsetup"
)

var version = "0.1.6" // set by the build scripts

func main() {
	winsetup.Startup() // must be first: this may be the elevated installer
	cfgPath := flag.String("config", "", "configuration file")
	replay := flag.String("replay", "", "run on a WAV recording instead of the radio")
	flag.Parse()

	path := config.Find(*cfgPath)
	cfg, saved, err := config.LoadOrDefault(path)
	if err != nil {
		// Start anyway on defaults so the settings can be fixed in the window.
		cfg = config.Default()
		cfg.Resolve()
		saved = false
	}
	os.MkdirAll(cfg.DataDir, 0o755)
	logOut := openLog(filepath.Join(cfg.DataDir, "sliceaprs.log"))
	st := app.NewStation(path, cfg, saved, version, logOut)
	st.Replay = *replay
	if err != nil {
		st.Log().Error("config file could not be read; using defaults", "file", path, "err", err)
	}

	// Serve the same GUI as a web page too (web.listen), so the openings can
	// be watched from a phone or another PC.
	defer web.Start(cfg.Web.Listen, st, true).Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { st.Run(ctx); close(done) }()

	// These are in a native menu, not on the page, because the page can also be
	// opened from other computers.
	setup := &wailssetup.Setup{
		Program: winsetup.Program{Name: "SliceAPRS", Desc: "2 m APRS opening detector for FlexRadio"},
		Warning: "Reception stops for a few seconds.",
		Log:     func(msg string) { st.Log().Info(msg) },
		Prepare: func() error { return config.CopyToDefault(path) },
	}

	err = wails.Run(&options.App{
		Title:     "SliceAPRS " + version,
		Width:     1280,
		Height:    880,
		MinWidth:  720,
		MinHeight: 480,
		AssetServer: &assetserver.Options{
			Handler: web.Handler(st, web.Options{Local: true}),
		},
		Menu:               wailssetup.Menu(setup),
		OnStartup:          func(ctx context.Context) { setup.Ctx = ctx },
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: "a4e1c7b2-sliceaprs-gui"},
		OnShutdown: func(context.Context) {
			cancel()
			<-done // remove our panadapter and stream from the radio
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		cancel()
		<-done
		os.Exit(1)
	}
}

// openLog appends to the log file, keeping one previous file once it passes
// 10 MB. With no file it logs to stderr.
func openLog(path string) io.Writer {
	if fi, err := os.Stat(path); err == nil && fi.Size() > 10<<20 {
		os.Rename(path, path+".old")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return os.Stderr
	}
	return f
}
