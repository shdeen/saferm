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

// Service shows a notification for each pending action that is pushed to
// SafeRM Notify, and carries out the response chosen on that notification.
// What a response leaves for the user to see is shown by the GUI.
type Service struct {
	// notifications is the native notification service.
	notifications *notifications.NotificationService
	// listener receives the pushed action IDs. It is nil until startup opens it.
	listener *notify.Listener
	// workers tracks the goroutine that receives from the listener.
	workers sync.WaitGroup
}

// runNotifier runs SafeRM Notify until it quits and returns the exit code for
// the process. A launch while another SafeRM Notify is running is handed to the
// running one, which quits when the launch passed --quit. A --quit launch that
// finds no running SafeRM Notify returns notRunningExitCode without running.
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

// activate handles another launch of SafeRM Notify, given that launch's command
// line, by quitting when the launch passed --quit.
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

// ServiceStartup prepares SafeRM Notify when the application starts:
//   - registers the response handler and the notification category for reviews
//   - requests permission to show notifications
//   - opens the listener through notify.Listen and starts receiving from it
//
// It returns an error only when the home directory cannot be determined. It logs
// any other failure and returns nil; a failure to register the category or to
// open the listener also ends the preparation there.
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

// respond carries out the response chosen on a review notification. Approve
// and Deny decide the action through decideNotification. Review, or a click on
// the notification itself, decides nothing. Whenever the user must see
// something, respond opens the GUI through desktop.Open and logs a failure to
// open it:
//   - for Review or a click, the GUI reveals the action
//   - for a decision that needs a question, the GUI asks it
//   - for a decision that failed, the GUI shows the diagnostic and the partial result
//
// A decision that completes opens nothing. SafeRM Notify shows no dialog of
// its own.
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

// decideNotification submits a notification's decision on an action through
// saferm.Run, and returns what chooseActivation returns for its outcome.
func decideNotification(actionID int64, decision string) (activation desktop.Activation, hasActivation bool) {
	result, err := saferm.Run(context.Background(), &saferm.Request{Command: saferm.Dispose, ID: strconv.FormatInt(actionID, 10), Decision: decision})

	return chooseActivation(actionID, decision, result, err)
}

// chooseActivation returns what the GUI must show after a decision on the
// action, if anything, given the result and the error that the decision
// returned:
//   - nothing, for a decision that was carried out
//   - the decision with the question that it needs, for an error that is only the wait for that question; nothing has changed then
//   - the diagnostic with the partial result, for every other error, also one that joins another cause to the wait for a question; the failure is logged, and the GUI must not repeat the decision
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
