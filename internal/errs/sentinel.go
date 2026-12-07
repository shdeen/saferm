// Package errs defines failures identifiable through errors.Is.
package errs

import (
	"errors"

	"github.com/shdeen/saferm/internal/appstrings"
)

// Errors for request input and configuration.
//   - ErrInputMissing: a required input is absent or blank.
//   - ErrInputInvalid: a supplied value or combination of values is invalid.
//   - ErrCommandUnknown: the CLI does not recognize the command.
//   - ErrConfigRead: the configuration file could not be read.
//   - ErrConfigDecode: the configuration document could not be decoded.
//   - ErrConfigWrite: the configuration file could not be written.
//   - ErrConfigMissing: a required setting is absent.
//   - ErrConfigInvalid: a setting has an unusable value.
//   - ErrRuleMalformed: a review pattern is malformed.
//   - ErrHomeRead: the current user’s home directory could not be determined.
var (
	ErrInputMissing   = errors.New(appstrings.Text("error.inputMissing"))
	ErrInputInvalid   = errors.New(appstrings.Text("error.inputInvalid"))
	ErrCommandUnknown = errors.New(appstrings.Text("error.commandUnknown"))
	ErrConfigRead     = errors.New(appstrings.Text("error.configRead"))
	ErrConfigDecode   = errors.New(appstrings.Text("error.configDecode"))
	ErrConfigWrite    = errors.New(appstrings.Text("error.configWrite"))
	ErrConfigMissing  = errors.New(appstrings.Text("error.configMissing"))
	ErrConfigInvalid  = errors.New(appstrings.Text("error.configInvalid"))
	ErrRuleMalformed  = errors.New(appstrings.Text("error.ruleMalformed"))
	ErrHomeRead       = errors.New(appstrings.Text("error.homeRead"))
)

// Errors for path resolution and filesystem operations.
//   - ErrPathResolve: the path could not be resolved.
//   - ErrFileInspect: the item or its information could not be read.
//   - ErrFileTransfer: the item could not be transferred.
//   - ErrFileRemove: the item could not be removed.
//   - ErrFileExists: the destination is occupied.
//   - ErrFileMissing: a required item is absent.
//   - ErrFileOverlap: the source and destination overlap or identify the same item.
//   - ErrFileUnsupported: the item type cannot be copied across filesystems.
//   - ErrFileChanged: the item no longer matches its recorded observation.
var (
	ErrPathResolve     = errors.New(appstrings.Text("error.pathResolve"))
	ErrFileInspect     = errors.New(appstrings.Text("error.fileInspect"))
	ErrFileTransfer    = errors.New(appstrings.Text("error.fileTransfer"))
	ErrFileRemove      = errors.New(appstrings.Text("error.fileRemove"))
	ErrFileExists      = errors.New(appstrings.Text("error.fileExists"))
	ErrFileMissing     = errors.New(appstrings.Text("error.fileMissing"))
	ErrFileOverlap     = errors.New(appstrings.Text("error.fileOverlap"))
	ErrFileUnsupported = errors.New(appstrings.Text("error.fileUnsupported"))
	ErrFileChanged     = errors.New(appstrings.Text("error.fileChanged"))
)

// Errors for action history and operations on recorded actions.
//   - ErrDatabaseOpen: the history database could not be opened.
//   - ErrDatabaseRead: an action history query or decoding operation failed.
//   - ErrDatabaseWrite: a write to the history database failed.
//   - ErrDatabaseClose: the database or a connection could not be closed.
//   - ErrDatabaseResult: a successful filesystem operation could not be recorded.
//   - ErrActionMissing: the requested action does not exist.
//   - ErrActionResolved: the action’s type or status prevents the requested operation.
//   - ErrActionBusy: the action is in progress or no longer matches the expected record.
//   - ErrActionAmbiguous: the recorded paths do not establish a safe outcome.
//   - ErrActionPending: the action cannot be restored until it has been decided.
//   - ErrRestorePending: an occupying delete needs approval before restoration.
//   - ErrBlockerDenied: the occupying delete for a dependent move was denied.
//   - ErrBlockerFailed: the occupying delete for a dependent move failed.
var (
	ErrDatabaseOpen    = errors.New(appstrings.Text("error.databaseOpen"))
	ErrDatabaseRead    = errors.New(appstrings.Text("error.databaseRead"))
	ErrDatabaseWrite   = errors.New(appstrings.Text("error.databaseWrite"))
	ErrDatabaseClose   = errors.New(appstrings.Text("error.databaseClose"))
	ErrDatabaseResult  = errors.New(appstrings.Text("error.databaseResult"))
	ErrActionMissing   = errors.New(appstrings.Text("error.actionMissing"))
	ErrActionResolved  = errors.New(appstrings.Text("error.actionResolved"))
	ErrActionBusy      = errors.New(appstrings.Text("error.actionBusy"))
	ErrActionAmbiguous = errors.New(appstrings.Text("error.actionAmbiguous"))
	ErrActionPending   = errors.New(appstrings.Text("error.actionPending"))
	ErrRestorePending  = errors.New(appstrings.Text("error.restorePending"))
	ErrBlockerDenied   = errors.New(appstrings.Text("error.blockerDenied"))
	ErrBlockerFailed   = errors.New(appstrings.Text("error.blockerFailed"))
)

// Errors for command completion, output, and desktop services.
//   - ErrConfirmation: the request needs confirmation.
//   - ErrCommandUnfinished: the command did not finish and its result already reports the reason.
//   - ErrOutputWrite: command output could not be written.
//   - ErrTemplateRender: a template could not be rendered.
//   - ErrInputRead: a confirmation response could not be read.
//   - ErrOperationCanceled: the operation was canceled.
//   - ErrBatchPartial: at least one operation in a batch failed.
//   - ErrNotificationSend: a pending action notification could not be sent.
//   - ErrNotificationReceive: the notification listener could not receive or manage its endpoint.
//   - ErrNotifierSetup: SafeRM Notify setup failed.
//   - ErrNotifierStop: SafeRM Notify could not be stopped.
//   - ErrApplicationLaunch: the desktop application could not be opened.
//   - ErrDocumentationOpen: the documentation could not be opened.
//   - ErrWebViewRead: a WebView2 Runtime registration could not be read.
//   - ErrWebViewDownload: the WebView2 Runtime download address could not be opened in the browser.
//   - ErrMessageShow: a native message could not be shown.
var (
	ErrConfirmation        = errors.New(appstrings.Text("error.confirmation"))
	ErrCommandUnfinished   = errors.New(appstrings.Text("error.commandUnfinished"))
	ErrOutputWrite         = errors.New(appstrings.Text("error.outputWrite"))
	ErrTemplateRender      = errors.New(appstrings.Text("error.templateRender"))
	ErrInputRead           = errors.New(appstrings.Text("error.inputRead"))
	ErrOperationCanceled   = errors.New(appstrings.Text("error.operationCanceled"))
	ErrBatchPartial        = errors.New(appstrings.Text("error.batchPartial"))
	ErrNotificationSend    = errors.New(appstrings.Text("error.notificationSend"))
	ErrNotificationReceive = errors.New(appstrings.Text("error.notificationReceive"))
	ErrNotifierSetup       = errors.New(appstrings.Text("error.notifierSetup"))
	ErrNotifierStop        = errors.New(appstrings.Text("error.notifierStop"))
	ErrApplicationLaunch   = errors.New(appstrings.Text("error.applicationLaunch"))
	ErrDocumentationOpen   = errors.New(appstrings.Text("error.documentationOpen"))
	ErrWebViewRead         = errors.New(appstrings.Text("error.webViewRead"))
	ErrWebViewDownload     = errors.New(appstrings.Text("error.webViewDownload"))
	ErrMessageShow         = errors.New(appstrings.Text("error.messageShow"))
)
