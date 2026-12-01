// Package store owns the SQLite action history and atomic record transitions.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
	_ "modernc.org/sqlite" // Registers the SQLite driver used by database/sql.
)

// schema is the SQL that creates the history tables.
//
//go:embed schema.sql
var schema string

// databaseBusyTimeout is how long a statement waits for a database that another
// connection has locked.
const databaseBusyTimeout = 5 * time.Second

// claimStatement marks as in progress the action that is not in progress and
// whose record has not changed since it was read.
const claimStatement = `UPDATE actions SET in_progress=1,operation=?,decision=?,updated_at=?
 WHERE action_id=? AND updated_at=? AND in_progress=0`

// selectActions selects every Action field, in the order that scanAction reads
// them, from each action joined with its deleted or moved record.
const selectActions = `SELECT a.action_id,a.action_type,a.status,a.reason,a.requester,a.description,
 a.created_at,a.updated_at,a.resolved_at,a.review_rule,a.decision,a.failure,a.operation,a.in_progress,a.blocker_id,a.observed_source,
 COALESCE(d.source_path,m.source_path),COALESCE(d.trash_id,''),COALESCE(d.trash_path,''),COALESCE(m.destination_path,'')
 FROM actions a LEFT JOIN deleted d USING(action_id) LEFT JOIN moved m USING(action_id)`

// History reads and writes the action history through one database connection.
type History struct {
	// database is the open history database.
	database *sql.DB
	// path is the location of the database file.
	path string
}

// Open returns the action history at the supplied database path. It creates
// missing directories and tables and upgrades older tables in a transaction.
func Open(ctx context.Context, path string) (*History, error) {
	if err := os.MkdirAll(filepath.Dir(path), filesystem.PrivateDirectoryMode); err != nil {
		return nil, fmt.Errorf("%q: %w: %w", path, errs.ErrDatabaseOpen, err)
	}

	databasePath := filepath.ToSlash(path)
	if volume := filepath.VolumeName(path); len(volume) == 2 && volume[1] == ':' {
		// SQLite URI paths put a slash before a Windows drive letter.
		databasePath = "/" + databasePath
	}

	databaseURL := url.URL{Scheme: "file", Path: databasePath}
	query := url.Values{"_pragma": []string{"foreign_keys(1)", fmt.Sprintf("busy_timeout(%d)", databaseBusyTimeout.Milliseconds())}, "_txlock": []string{"immediate"}}
	databaseURL.RawQuery = query.Encode()

	database, err := sql.Open("sqlite", databaseURL.String())
	if err != nil {
		return nil, fmt.Errorf("%q: %w: %w", path, errs.ErrDatabaseOpen, err)
	}

	database.SetMaxOpenConns(1)

	history := &History{database: database, path: path}
	if err = history.upgrade(ctx); err != nil {
		return nil, fmt.Errorf("%q: %w: %w", path, errs.ErrDatabaseOpen, errors.Join(err, database.Close()))
	}

	return history, nil
}

// Close releases the database connection.
func (history *History) Close() error {
	if err := history.database.Close(); err != nil {
		return fmt.Errorf("%q: %w: %w", history.path, errs.ErrDatabaseClose, err)
	}

	return nil
}

// Create inserts the action together with its deleted or moved record, in one
// transaction. On success, it sets the action's ID, CreatedAt, and UpdatedAt.
func (history *History) Create(ctx context.Context, action *Action) (resultErr error) {
	transaction, err := history.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%q: %w: %w", action.Source, errs.ErrDatabaseWrite, err)
	}
	defer rollback(transaction, history.path, &resultErr)

	createdAction := *action
	if err := insertAction(ctx, transaction, &createdAction); err != nil {
		return err
	}

	if err = transaction.Commit(); err != nil {
		return fmt.Errorf("%q: %w: %w", action.Source, errs.ErrDatabaseWrite, err)
	}

	*action = createdAction

	return nil
}

// CreatePair saves a move and its occupying delete in one transaction. After
// commit, it updates both supplied actions with IDs and timestamps and sets the
// move’s blocker ID to the delete’s higher ID.
func (history *History) CreatePair(ctx context.Context, moved, deleted *Action) (resultErr error) {
	transaction, err := history.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%q: %w: %w", moved.Source, errs.ErrDatabaseWrite, err)
	}
	defer rollback(transaction, history.path, &resultErr)

	createdMove, createdDelete := *moved, *deleted
	if err := insertAction(ctx, transaction, &createdMove); err != nil {
		return err
	}

	if err := insertAction(ctx, transaction, &createdDelete); err != nil {
		return err
	}

	createdMove.BlockerID = createdDelete.ID
	if _, err = transaction.ExecContext(ctx, `UPDATE actions SET blocker_id=? WHERE action_id=?`, createdMove.BlockerID, createdMove.ID); err != nil {
		return fmt.Errorf("%q: %w: %w", moved.Source, errs.ErrDatabaseWrite, err)
	}

	if err = transaction.Commit(); err != nil {
		return fmt.Errorf("%q: %w: %w", moved.Source, errs.ErrDatabaseWrite, err)
	}

	*moved, *deleted = createdMove, createdDelete

	return nil
}

// List returns the actions in creation order. A nonempty type and a nonzero
// status each restrict the actions that it returns.
func (history *History) List(ctx context.Context, actionType string, status int) ([]Action, error) {
	actionRows, err := history.database.QueryContext(ctx, selectActions+` WHERE (?='' OR a.action_type=?) AND (?=0 OR a.status=?) ORDER BY a.action_id`, actionType, actionType, status, status)
	if err != nil {
		return nil, fmt.Errorf("%q, %q, %d: %w: %w", history.path, actionType, status, errs.ErrDatabaseRead, err)
	}

	return readActions(actionRows, history.path)
}

// PendingDependents returns the pending actions that reference the supplied
// blocker ID, in creation order.
func (history *History) PendingDependents(ctx context.Context, blockerID int64) ([]Action, error) {
	actionRows, err := history.database.QueryContext(ctx, selectActions+` WHERE a.blocker_id=? AND a.status=? ORDER BY a.action_id`, blockerID, Pending)
	if err != nil {
		return nil, fmt.Errorf("%d: %w: %w", blockerID, errs.ErrDatabaseRead, err)
	}

	return readActions(actionRows, history.path)
}

// Get returns the action with the supplied ID. It returns an error wrapping
// ErrActionMissing if the ID does not exist.
func (history *History) Get(ctx context.Context, id int64) (Action, error) {
	action, err := scanAction(history.database.QueryRowContext(ctx, selectActions+` WHERE a.action_id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Action{}, fmt.Errorf("%d: %w", id, errs.ErrActionMissing)
	}

	return action, err
}

// Claim marks the stored action as in progress with the supplied operation and
// decision. On success it updates the supplied action to match. If the record
// is absent, already claimed, or has changed since it was read, Claim returns
// an error wrapping ErrActionBusy.
func (history *History) Claim(ctx context.Context, action *Action, operation, decision string) error {
	updated := time.Now().UTC()

	result, err := history.database.ExecContext(ctx, claimStatement, operation, decision, formatTime(updated), action.ID, formatTime(action.UpdatedAt))
	if err != nil {
		return fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseWrite, err)
	}

	if err := changedAction(result, action.ID); err != nil {
		return err
	}

	action.InProgress, action.Operation, action.Decision, action.UpdatedAt = true, operation, decision, updated

	return nil
}

// ClaimUnchanged records the operation and decision in an exclusive transaction
// that checks the action against its recorded source observation. On success it
// updates the supplied action with its claim, decision, operation, and
// timestamp.
func (history *History) ClaimUnchanged(ctx context.Context, action *Action, operation, decision string) error {
	connection, err := history.database.Conn(ctx)
	if err != nil {
		return fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseWrite, err)
	}

	updated, claimErr := claimExclusively(ctx, connection, action, operation, decision)
	if closeErr := connection.Close(); closeErr != nil {
		claimErr = errors.Join(claimErr, fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseClose, closeErr))
	}

	if claimErr != nil {
		return claimErr
	}

	action.InProgress, action.Operation, action.Decision, action.UpdatedAt = true, operation, decision, updated

	return nil
}

// claimExclusively marks the stored action as in progress on the supplied
// connection, checks its source, and returns the claim time after committing.
// If the claim, check, or commit fails, it attempts to roll back even if the
// context was canceled.
func claimExclusively(ctx context.Context, connection *sql.Conn, action *Action, operation, decision string) (time.Time, error) {
	if _, err := connection.ExecContext(ctx, `BEGIN EXCLUSIVE`); err != nil {
		return time.Time{}, fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseWrite, err)
	}

	updated := time.Now().UTC()

	result, err := connection.ExecContext(ctx, claimStatement, operation, decision, formatTime(updated), action.ID, formatTime(action.UpdatedAt))
	if err != nil {
		err = fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseWrite, err)
	} else if err = changedAction(result, action.ID); err == nil {
		err = checkSource(action)
	}

	if err == nil {
		if _, err = connection.ExecContext(ctx, `COMMIT`); err != nil {
			err = fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseWrite, err)
		}
	}

	if err != nil {
		if _, rollbackErr := connection.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`); rollbackErr != nil {
			err = errors.Join(err, fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseWrite, rollbackErr))
		}

		return time.Time{}, err
	}

	return updated, nil
}

// checkSource returns nil if no source observation was saved or if the current
// item matches it. It returns the inspection error if the item cannot be
// inspected, or an error wrapping ErrFileChanged if it differs.
func checkSource(action *Action) error {
	if action.ObservedSource == nil {
		return nil
	}

	currentSource, err := filesystem.ObserveItem(action.Source)
	if err != nil {
		return err
	}

	if !action.ObservedSource.Matches(&currentSource) {
		return fmt.Errorf("%d %q: %w", action.ID, action.Source, errs.ErrFileChanged)
	}

	return nil
}

// Finish records the supplied status and diagnostic, clears the claim, and
// updates the supplied action. A previously stored action must still hold the
// same claim. For a new action, Finish sets its outcome before attempting to
// insert it.
func (history *History) Finish(ctx context.Context, action *Action, status int, failure error) error {
	resolvedAction := *action
	resolvedAction.Resolve(status, failure)

	if action.ID == 0 {
		*action = resolvedAction

		return history.Create(ctx, action)
	}

	result, err := history.database.ExecContext(ctx, `UPDATE actions SET status=?,failure=?,in_progress=0,updated_at=?,resolved_at=?
 WHERE action_id=? AND updated_at=? AND in_progress=1`, status, resolvedAction.Failure, formatTime(resolvedAction.UpdatedAt), formatTime(resolvedAction.ResolvedAt), action.ID, formatTime(action.UpdatedAt))
	if err != nil {
		return fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseWrite, err)
	}

	if err := changedAction(result, action.ID); err != nil {
		return err
	}

	*action = resolvedAction

	return nil
}

// closeRows closes the action query and appends any close failure to the
// caller’s result error.
func closeRows(actionRows *sql.Rows, databasePath string, resultErr *error) {
	if err := actionRows.Close(); err != nil {
		*resultErr = errors.Join(*resultErr, fmt.Errorf("%q: %w: %w", databasePath, errs.ErrDatabaseRead, err))
	}
}

// Delete removes the stored action and its delete or move details in one
// transaction. It returns an error wrapping ErrActionBusy if the record is
// absent, in progress, or has changed since it was read.
func (history *History) Delete(ctx context.Context, action *Action) (resultErr error) {
	transaction, err := history.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseWrite, err)
	}
	defer rollback(transaction, history.path, &resultErr)

	result, err := transaction.ExecContext(ctx, `DELETE FROM actions WHERE action_id=? AND updated_at=? AND in_progress=0`, action.ID, formatTime(action.UpdatedAt))
	if err != nil {
		return fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseWrite, err)
	}

	if err := changedAction(result, action.ID); err != nil {
		return err
	}

	if err = transaction.Commit(); err != nil {
		return fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseWrite, err)
	}

	return nil
}

// rollback rolls back an open transaction and appends any rollback failure to
// the caller’s result error.
func rollback(transaction *sql.Tx, databasePath string, resultErr *error) {
	if err := transaction.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		*resultErr = errors.Join(*resultErr, fmt.Errorf("%q: %w: %w", databasePath, errs.ErrDatabaseWrite, err))
	}
}

// upgrade creates the history tables and adds any missing blocker and source
// observation columns in one transaction.
func (history *History) upgrade(ctx context.Context) (resultErr error) {
	transaction, err := history.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%q: %w: %w", history.path, errs.ErrDatabaseWrite, err)
	}
	defer rollback(transaction, history.path, &resultErr)

	if _, err = transaction.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("%q: %w: %w", history.path, errs.ErrDatabaseWrite, err)
	}

	for _, laterColumn := range []struct{ name, addition string }{
		{"blocker_id", `ALTER TABLE actions ADD COLUMN blocker_id INTEGER NOT NULL DEFAULT 0`},
		{"observed_source", `ALTER TABLE actions ADD COLUMN observed_source TEXT NOT NULL DEFAULT ''`},
	} {
		var columnCount int
		if err = transaction.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('actions') WHERE name=?`, laterColumn.name).Scan(&columnCount); err != nil {
			return fmt.Errorf("%q: %w: %w", history.path, errs.ErrDatabaseRead, err)
		}

		if columnCount == 0 {
			if _, err = transaction.ExecContext(ctx, laterColumn.addition); err != nil {
				return fmt.Errorf("%q: %w: %w", history.path, errs.ErrDatabaseWrite, err)
			}
		}
	}

	if err = transaction.Commit(); err != nil {
		return fmt.Errorf("%q: %w: %w", history.path, errs.ErrDatabaseWrite, err)
	}

	return nil
}

// insertAction inserts the supplied action and its delete or move details in
// the caller’s transaction. It sets the supplied action’s creation and update
// times, then assigns its ID after the history record is inserted.
func insertAction(ctx context.Context, transaction *sql.Tx, action *Action) error {
	action.CreatedAt = time.Now().UTC()
	action.UpdatedAt = action.CreatedAt

	resolvedAt := ""
	if !action.ResolvedAt.IsZero() {
		resolvedAt = formatTime(action.ResolvedAt)
	}

	observedSource := ""

	if action.ObservedSource != nil {
		encodedSource, err := json.Marshal(action.ObservedSource)
		if err != nil {
			return fmt.Errorf("%q: %w: %w", action.Source, errs.ErrDatabaseWrite, err)
		}

		observedSource = string(encodedSource)
	}

	result, err := transaction.ExecContext(ctx, `INSERT INTO actions(action_type,status,reason,requester,description,created_at,updated_at,review_rule,operation,in_progress,resolved_at,failure,decision,blocker_id,observed_source)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, action.Type, action.Status, action.Reason, action.Requester, action.Description, formatTime(action.CreatedAt), formatTime(action.UpdatedAt), action.ReviewRule, action.Operation, action.InProgress, resolvedAt, action.Failure, action.Decision, action.BlockerID, observedSource)
	if err != nil {
		return fmt.Errorf("%q: %w: %w", action.Source, errs.ErrDatabaseWrite, err)
	}

	action.ID, err = result.LastInsertId()
	if err != nil {
		return fmt.Errorf("%q: %w: %w", action.Source, errs.ErrDatabaseWrite, err)
	}

	if action.Type == DeleteType {
		_, err = transaction.ExecContext(ctx, `INSERT INTO deleted(action_id,source_path,trash_id,trash_path) VALUES(?,?,?,?)`, action.ID, action.Source, action.TrashID, action.TrashPath)
	} else {
		_, err = transaction.ExecContext(ctx, `INSERT INTO moved(action_id,source_path,destination_path) VALUES(?,?,?)`, action.ID, action.Source, action.Destination)
	}

	if err != nil {
		return fmt.Errorf("%q: %w: %w", action.Source, errs.ErrDatabaseWrite, err)
	}

	return nil
}

// readActions drains and closes a query before returning its action records.
func readActions(actionRows *sql.Rows, databasePath string) (actions []Action, resultErr error) {
	defer closeRows(actionRows, databasePath, &resultErr)

	actions = make([]Action, 0)

	for actionRows.Next() {
		action, err := scanAction(actionRows)
		if err != nil {
			return nil, err
		}

		actions = append(actions, action)
	}

	if err := actionRows.Err(); err != nil {
		return nil, fmt.Errorf("%q: %w: %w", databasePath, errs.ErrDatabaseRead, err)
	}

	return actions, nil
}

// changedAction checks how many records the statement changed. It returns
// ErrActionBusy for a count other than one and ErrDatabaseWrite if the count is
// unavailable.
func changedAction(result sql.Result, actionID int64) error {
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("%d: %w: %w", actionID, errs.ErrDatabaseWrite, err)
	}

	if count != 1 {
		return fmt.Errorf("%d: %w", actionID, errs.ErrActionBusy)
	}

	return nil
}

// sqlScanner reads the column values of one action record.
type sqlScanner interface {
	// Scan copies each column value into its corresponding destination.
	Scan(destinations ...any) error
}

// scanAction returns the action decoded from the current database record,
// including its timestamps and any stored source observation.
func scanAction(scanner sqlScanner) (Action, error) {
	var (
		action                                     Action
		created, updated, resolved, observedSource string
	)

	err := scanner.Scan(&action.ID, &action.Type, &action.Status, &action.Reason, &action.Requester, &action.Description,
		&created, &updated, &resolved, &action.ReviewRule, &action.Decision, &action.Failure, &action.Operation, &action.InProgress, &action.BlockerID, &observedSource,
		&action.Source, &action.TrashID, &action.TrashPath, &action.Destination)
	if err != nil {
		return Action{}, fmt.Errorf("%w: %w", errs.ErrDatabaseRead, err)
	}

	if observedSource != "" {
		action.ObservedSource = &filesystem.ObservedItem{}
		if err = json.Unmarshal([]byte(observedSource), action.ObservedSource); err != nil {
			return Action{}, fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseRead, err)
		}
	}

	for _, timestamp := range []struct {
		value  string
		target *time.Time
	}{{created, &action.CreatedAt}, {updated, &action.UpdatedAt}} {
		*timestamp.target, err = time.Parse(time.RFC3339Nano, timestamp.value)
		if err != nil {
			return Action{}, fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseRead, err)
		}
	}

	if resolved != "" {
		action.ResolvedAt, err = time.Parse(time.RFC3339Nano, resolved)
		if err != nil {
			return Action{}, fmt.Errorf("%d: %w: %w", action.ID, errs.ErrDatabaseRead, err)
		}
	}

	return action, nil
}

// formatTime formats a timestamp in UTC, in the form that the database stores.
func formatTime(timestamp time.Time) string { return timestamp.UTC().Format(time.RFC3339Nano) }
