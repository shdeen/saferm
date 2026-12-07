package main

import (
	"os"
	"runtime"
	"sync"

	"github.com/shdeen/saferm/cmd/saferm-app/desktop"
	"github.com/shdeen/saferm/frontend"
	"github.com/shdeen/saferm/internal/config"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// windowName names the application window, which owns the question of SafeRM Notify's
// setup.
const windowName = "saferm"

// Window dimensions are measured in pixels.
//   - windowWidth: initial window width
//   - windowHeight: initial window height
//   - minimumWidth: smallest permitted window width
//   - minimumHeight: smallest permitted window height
const (
	windowWidth   = 1220
	windowHeight  = 820
	minimumWidth  = 780
	minimumHeight = 580
)

// runApplication forwards a second launch to the running application or starts the
// desktop window with its services. On Windows, a launch that is not forwarded first
// requires the WebView2 Runtime and ends without a window when the runtime is missing.
// It returns any error from forwarding the launch, requiring the runtime, or running
// the application.
func runApplication() error {
	if forwarded, err := desktop.ForwardActivation("com.shdeen.saferm"); forwarded || err != nil {
		return err
	}

	if hasWebView, err := desktop.RequireWebView(); !hasWebView {
		return err
	}

	windowService := &WindowService{activation: desktop.ParseActivation(os.Args)}
	app := application.New(application.Options{
		Name:        "SafeRM",
		Description: windowService.formatAbout(),
		Services: []application.Service{
			application.NewService(&OperationService{}),
			application.NewService(&FileDialogs{}),
			application.NewService(windowService),
		},
		Assets:         application.AssetOptions{Handler: application.AssetFileServerFS(frontend.Assets)},
		Mac:            application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		SingleInstance: &application.SingleInstanceOptions{UniqueID: "com.shdeen.saferm", OnSecondInstanceLaunch: windowService.activate},
	})

	windowOptions := application.WebviewWindowOptions{
		Name: windowName, Title: "SafeRM", Width: windowWidth, Height: windowHeight,
		MinWidth: minimumWidth, MinHeight: minimumHeight,
		URL: "/",
	}
	windowOptions.Mac.WebviewPreferences.TabFocusesLinks.Set(true)

	windowService.window = app.Window.NewWithOptions(windowOptions)
	if runtime.GOOS == "darwin" {
		app.Menu.SetApplicationMenu(newApplicationMenu(windowService))
	}

	registerNotifierSetup(app, windowService.window)

	return app.Run() //nolint:wrapcheck // The application error is reported unchanged by the executable.
}

// registerNotifierSetup arranges for setupNotifier to run once per launch. On Windows it runs
// when the Wails runtime in the application window reports that it is ready, which happens
// only after Wails has created the window: SafeRM Notify's question needs the window as its
// owner, and Wails can report that the application has started before the window exists.
// Elsewhere, where no question is asked, it runs when the application starts.
func registerNotifierSetup(app *application.App, window *application.WebviewWindow) {
	if runtime.GOOS != "windows" {
		app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(_ *application.ApplicationEvent) { setupNotifier() })

		return
	}

	// A reload of the page reports readiness again, and SafeRM Notify's setup runs only once.
	var setupOnce sync.Once

	window.OnWindowEvent(events.Common.WindowRuntimeReady, func(_ *application.WindowEvent) { setupOnce.Do(setupNotifier) })
}

// setupNotifier calls desktop.Setup for this executable, with the application window as the
// owner of its question, and logs any failure. It does nothing in a debug build.
func setupNotifier() {
	if application.Get().Env.Info().Debug {
		return
	}

	home, err := config.Home()
	if err != nil {
		desktop.LogError(err)

		return
	}

	executable, err := os.Executable()
	if err == nil {
		err = desktop.Setup(home, executable, readOwner())
	}

	desktop.LogError(err)
}

// readOwner returns the native handle of the application window, read on the main thread,
// or zero when the window does not exist.
func readOwner() uintptr {
	window, isFound := application.Get().Window.GetByName(windowName)
	if !isFound {
		return 0
	}

	return uintptr(application.InvokeSyncWithResult(window.NativeWindow))
}
