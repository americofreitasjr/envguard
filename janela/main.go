// Command envguard-janela shows one EnvGuard page in a window of its own
// (doc 06 §39.2, decision 86). It is a program apart from envguard, so that
// envguard runs without the graphics libraries the window needs (WebKitGTK on
// Linux). envguard starts it with the address of a local page:
//
//	envguard-janela --url http://127.0.0.1:<porta>/… --titulo EnvGuard --pasta <dir>
//
// What it does, and nothing else:
//   - opens only http pages on 127.0.0.1 or localhost (other addresses are
//     refused at start);
//   - exposes no Go function to the page (no Bind): the page talks to the
//     local server by HTTP, as in a browser;
//   - one window per page server: opening the same server again brings the
//     window to the front;
//   - closes when the server of its page stops (the approval window after the
//     decision, the app window when the app closes from the terminal);
//   - keeps a pid file in its folder while open, which envguard reads to know
//     the window is open.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed front
var front embed.FS

// icon is the shield, for the taskbar on Linux. On Windows it comes from the
// resources in icone_windows_*.syso (cmd/iconesyso).
//
//go:embed icone/256.png
var icon []byte

// version is set by the release build (scripts/build-janela.sh).
var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--versao" {
		fmt.Println(appwindow.WindowProgramName, version)
		return
	}
	o, err := appwindow.ParseWindowArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, appwindow.WindowProgramName+":", err)
		os.Exit(2)
	}
	if o.Dir == "" {
		o.Dir = filepath.Join(os.TempDir(), "envguard-janela")
	}
	release, err := appwindow.HoldPidFile(o.Dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, appwindow.WindowProgramName+":", err)
		os.Exit(1)
	}
	defer release()

	exe, _ := os.Executable()

	stop := make(chan struct{})
	goTo := func(ctx context.Context, url string) {
		js, _ := json.Marshal(url)
		runtime.WindowExecJS(ctx, "location.replace("+string(js)+")")
	}
	var wctx context.Context
	var first sync.Once
	app := &options.App{
		Title:       o.Title,
		Width:       o.Width,
		Height:      o.Height,
		MinWidth:    360,
		MinHeight:   420,
		AssetServer: &assetserver.Options{Assets: front},
		// The first page is the "Abrindo o EnvGuard…" above; then the window
		// goes to the local page, which is not served by Wails and sees
		// nothing of it (S13, P1).
		OnDomReady: func(ctx context.Context) {
			// Only the first page is ours; the local pages do not run the
			// Wails runtime and do not call this.
			first.Do(func() { guardFocus(); goTo(ctx, o.URL) })
		},
		OnStartup: func(ctx context.Context) {
			wctx = ctx
			go func() {
				if appwindow.NewServerWatch(o.Host, o.Stay, stop).Run() {
					runtime.Quit(ctx)
				}
			}()
		},
		OnShutdown: func(context.Context) { close(stop) },
		// One window per page server: the same address again brings it to
		// the front, at the page asked.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "envguard-janela-" + strconv.Itoa(o.Port),
			OnSecondInstanceLaunch: func(d options.SecondInstanceData) {
				if wctx == nil {
					return
				}
				runtime.WindowUnminimise(wctx)
				runtime.WindowShow(wctx)
				if n, err := appwindow.ParseWindowArgs(d.Args); err == nil && n.Port == o.Port {
					goTo(wctx, n.URL)
				}
			},
		},
		Windows: &windows.Options{
			WebviewUserDataPath:               filepath.Join(o.Dir, "webview"),
			DisableFramelessWindowDecorations: false,
		},
		Mac:   &mac.Options{About: &mac.AboutInfo{Title: o.Title}},
		Linux: &linux.Options{Icon: icon, ProgramName: appwindow.LauncherName(exe)},
	}
	if err := wails.Run(app); err != nil {
		fmt.Fprintln(os.Stderr, appwindow.WindowProgramName+":", err)
		release()
		os.Exit(1)
	}
}
