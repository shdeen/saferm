package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/shdeen/saferm/cmd/saferm-app/desktop"
	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/notify"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// reviewCategory identifies the notification category that offers the Approve,
// Deny, and Review responses.
const reviewCategory = "saferm-review"

// notRunningExitCode is the exit code of a --quit launch that found no running
// SafeRM Notify.
const notRunningExitCode = 2

// notificationNameKey selects the name that SafeRM Notify uses as its application
// name.
const notificationNameKey = "notification.appName"

// Service receives pending action IDs and handles responses to their review
// notifications.
type Service struct {
	// notifications is the native notification service.
	notifications *notifications.NotificationService
	// listener receives the pushed action IDs. It is nil until startup opens it.
	listener *notify.Listener
	// workers tracks the goroutine that receives from the listener.
	workers sync.WaitGroup
}

// runNotifier forwards a second launch or runs the notification service and returns its
// exit status. A --quit request with no running instance returns notRunningExitCode.
func runNotifier() (int, error) {
	if forwarded, err := desktop.ForwardActivation(desktop.NotifierID); forwarded || err != nil {
		return 0, err
	}

	service := &Service{notifications: notifications.New()}
	app := application.New(application.Options{
		Name:           appstrings.Text(notificationNameKey),
		Services:       []application.Service{application.NewService(service.notifications), application.NewService(service)},
		Mac:            application.MacOptions{ActivationPolicy: application.ActivationPolicyAccessory},
		SingleInstance: &application.SingleInstanceOptions{UniqueID: desktop.NotifierID, OnSecondInstanceLaunch: activate},
	})

	if quitRequested(os.Args) {
		return notRunningExitCode, nil
	}

	return 0, app.Run() //nolint:wrapcheck // The executable reports the application error unchanged.
}

// activate quits the running notifier when the second launch requests --quit.
func activate(data application.SecondInstanceData) {
	if quitRequested(data.Args) {
		application.Get().Quit()
	}
}

// quitRequested reports whether the command line consists of the program name
// and --quit.
func quitRequested(arguments []string) bool {
	return len(arguments) == 2 && arguments[1] == "--quit"
}

// ServiceStartup initializes review notifications. It returns an error if the home
// directory is unavailable and logs subsequent failures.
//   - Registers the response handler and the review category.
//   - Requests permission to show notifications.
//   - Stores the listener on the service and starts a worker if registration and listening succeed.
func (service *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	home, err := config.Home()
	if err != nil {
		return err
	}

	service.notifications.OnNotificationResponse(service.respond)

	err = service.notifications.RegisterNotificationCategory(notifications.NotificationCategory{
		ID: reviewCategory,
		Actions: []notifications.NotificationAction{
			{ID: store.ApproveDecision, Title: appstrings.Text("notification.approve")},
			{ID: store.DenyDecision, Title: appstrings.Text("notification.deny")},
			{ID: "review", Title: appstrings.Text("notification.review")},
		},
	})
	if err != nil {
		desktop.LogError(err)

		return nil
	}
	// Keep receiving future requests if permission is denied. The user can
	// enable notifications in system settings without restarting SafeRM Notify.
	_, err = service.notifications.RequestNotificationAuthorization()
	desktop.LogError(err)

	service.listener, err = notify.Listen(ctx, home)
	if err != nil {
		desktop.LogError(err)

		return nil
	}

	service.workers.Add(1)
	go service.receive(ctx)

	return nil
}

// ServiceShutdown closes the listener and waits for the receiving goroutine to
// exit.
func (service *Service) ServiceShutdown() error {
	if service.listener == nil {
		return nil
	}

	err := service.listener.Close()
	service.workers.Wait()

	return err
}

// receive shows a review notification for each action ID that arrives on the
// listener, until the listener closes. It skips an action that is no longer
// pending and logs every failure.
func (service *Service) receive(ctx context.Context) {
	defer service.workers.Done()

	for {
		actionID, err := service.listener.Receive()
		if errors.Is(err, net.ErrClosed) {
			return
		}

		if err != nil {
			desktop.LogError(err)

			continue
		}

		result, err := saferm.Run(ctx, &saferm.Request{Command: saferm.View, ID: strconv.FormatInt(actionID, 10)})
		if err != nil {
			desktop.LogError(err)

			continue
		}

		if len(result.Actions) == 1 && result.Actions[0].Status == store.Pending {
			desktop.LogError(service.notifications.SendNotificationWithActions(requestNotification(&result.Actions[0])))
		}
	}
}

// respond handles a notification click or a review decision for a positive action ID.
//   - Submits an Approve or Deny response through decideNotification.
//   - Opens the desktop application for a review, a confirmation, or a failed decision.
//   - Logs notification response and application launch errors.
func (*Service) respond(result notifications.NotificationResult) { //nolint:gocritic // Wails requires a value parameter for this callback.
	if result.Error != nil {
		desktop.LogError(result.Error)

		return
	}

	actionID, err := strconv.ParseInt(result.Response.ID, 10, 64)
	if err != nil || actionID <= 0 {
		return
	}

	activation := desktop.Activation{ID: actionID}

	switch result.Response.ActionIdentifier {
	case store.ApproveDecision, store.DenyDecision:
		var hasActivation bool

		activation, hasActivation = decideNotification(actionID, result.Response.ActionIdentifier)
		if !hasActivation {
			return
		}
	case "review", notifications.DefaultActionIdentifier:
	default:
		return
	}

	desktop.LogError(desktop.Open(&activation))
}

// decideNotification submits the decision for the action ID and returns the activation,
// if any, to show in the GUI.
func decideNotification(actionID int64, decision string) (activation desktop.Activation, hasActivation bool) {
	result, err := saferm.Run(context.Background(), &saferm.Request{Command: saferm.Dispose, ID: strconv.FormatInt(actionID, 10), Decision: decision})

	return chooseActivation(actionID, decision, result, err)
}

// chooseActivation returns no activation when the decision succeeds. When the only
// error is ErrConfirmation and the result contains a question, it returns an activation
// with the requested decision and result. For other failures it logs the error and
// returns an activation containing its message and the operation result.
func chooseActivation(actionID int64, decision string, result saferm.Result, runErr error) (activation desktop.Activation, hasActivation bool) {
	if runErr == nil {
		return desktop.Activation{}, false
	}

	activation = desktop.Activation{ID: actionID, Result: result}
	if errs.HasOnlyCauses(runErr, errs.ErrConfirmation) && result.Confirmation != nil {
		activation.Decision = decision

		return activation, true
	}

	desktop.LogError(runErr)

	activation.Failure = runErr.Error()

	return activation, true
}

// requestNotification builds the review notification for an action. The title
// gives the operation type and the base name of the source, and the body names
// the requester when the action has one.
func requestNotification(action *store.Action) notifications.NotificationOptions {
	body := ""
	if action.Requester != "" {
		body = fmt.Sprintf(appstrings.Text("notification.requester"), action.Requester)
	}

	return notifications.NotificationOptions{
		ID:         strconv.FormatInt(action.ID, 10),
		Title:      appstrings.Text("operation."+action.Type) + ": " + filepath.Base(action.Source),
		Body:       body,
		CategoryID: reviewCategory,
	}
}
