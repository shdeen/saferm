package main

import (
	"fmt"
	"sync"

	"github.com/shdeen/saferm/cmd/saferm-app/desktop"
	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/release"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// reviewEvent is emitted to the frontend each time another launch activates
// this instance.
const reviewEvent = "saferm:review"

// failureEvent is emitted to the frontend with the text of an error that a
// menu command met.
const failureEvent = "saferm:failure"

// documentationURL is the address of the SafeRM documentation.
const documentationURL = "https://saferm.app/docs"

// WindowService holds what a launch asked the application to show, and gives
// the frontend the build's version and the documentation.
type WindowService struct {
	// window is the application window, which a launch shows and focuses.
	window *application.WebviewWindow
	// mutex guards activation.
	mutex sync.Mutex
	// activation is what the most recent launch asked the frontend to show and
	// the frontend has yet to take.
	activation desktop.Activation
}

// TakeReview returns what the most recent launch asked the frontend to show,
// or the empty activation when there is nothing. It clears that activation, so
// the next call returns the empty one.
func (service *WindowService) TakeReview() desktop.Activation {
	service.mutex.Lock()
	defer service.mutex.Unlock()

	activation := service.activation
	service.activation = desktop.Activation{}

	return activation
}

// Version returns the version of the running build, as release.Version
// returns it, or the catalog's unset marker for a build that carries none.
func (*WindowService) Version() string {
	if version := release.Version(); version != "" {
		return version
	}

	return appstrings.Text("display.unset")
}

// OpenDocumentation opens the SafeRM documentation in the default browser.
func (*WindowService) OpenDocumentation() error {
	if err := application.Get().Browser.OpenURL(documentationURL); err != nil {
		return fmt.Errorf("%q: %w: %w", documentationURL, errs.ErrDocumentationOpen, err)
	}

	return nil
}

// formatAbout returns the text that About SafeRM shows under the
// application's name: the version that Version returns, once.
func (service *WindowService) formatAbout() string {
	return fmt.Sprintf(appstrings.Text("about.version"), service.Version())
}

// learnMore handles a click on the Learn More menu item by opening the
// documentation. It logs a failure to open it and emits failureEvent with the
// failure's text, so that the frontend shows it.
func (service *WindowService) learnMore(_ *application.Context) {
	if err := service.OpenDocumentation(); err != nil {
		desktop.LogError(err)
		application.Get().Event.Emit(failureEvent, err.Error())
	}
}

// activate handles another launch of the application, given that launch's
// command line. It performs the following:
//   - replaces the activation with the one that the launch names; a launch that names no action leaves an activation that the frontend has yet to take
//   - shows and focuses the window
//   - emits reviewEvent
func (service *WindowService) activate(data application.SecondInstanceData) {
	if activation := desktop.ParseActivation(data.Args); activation.ID != 0 {
		service.mutex.Lock()
		service.activation = activation
		service.mutex.Unlock()
	}

	if service.window != nil {
		service.window.Show()
		service.window.Focus()
	}

	application.Get().Event.Emit(reviewEvent)
}
