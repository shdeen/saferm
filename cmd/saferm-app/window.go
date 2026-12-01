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

// reviewEvent tells the frontend that another launch activated this instance.
const reviewEvent = "saferm:review"

// failureEvent carries a menu command’s error message to the frontend.
const failureEvent = "saferm:failure"

// documentationURL is the address of the SafeRM documentation.
const documentationURL = "https://saferm.app/docs"

// WindowService gives the frontend access to pending review requests, the build
// version, and the documentation.
type WindowService struct {
	// window is the application window, which a launch shows and focuses.
	window *application.WebviewWindow
	// mutex guards activation.
	mutex sync.Mutex
	// activation is the latest review request that TakeReview has yet to consume.
	activation desktop.Activation
}

// TakeReview returns and clears the window service’s pending activation. It returns an
// empty activation when none is waiting.
func (service *WindowService) TakeReview() desktop.Activation {
	service.mutex.Lock()
	defer service.mutex.Unlock()

	activation := service.activation
	service.activation = desktop.Activation{}

	return activation
}

// Version returns the running build’s version or the display marker for an unset
// version.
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

// formatAbout returns the version text for the About SafeRM dialog.
func (service *WindowService) formatAbout() string {
	return fmt.Sprintf(appstrings.Text("about.version"), service.Version())
}

// learnMore opens the documentation when the user selects Learn More.
// If it cannot open the documentation, it logs the error and sends its message
// to the frontend.
func (service *WindowService) learnMore(_ *application.Context) {
	if err := service.OpenDocumentation(); err != nil {
		desktop.LogError(err)
		application.Get().Event.Emit(failureEvent, err.Error())
	}
}

// activate handles the arguments from another launch.
//   - Stores the new activation if the arguments identify an action.
//   - Shows and focuses the application window if it exists.
//   - Sends the review event to the frontend.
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
