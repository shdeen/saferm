// Package notify sends pending action IDs to SafeRM Notify over a loopback
// connection.
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
)

// Connection settings for pending action notifications.
//   - endpointFile: the name of the file containing the listener’s address and token.
//   - connectionTimeout: the time allowed to connect, read a message, or write a message.
//   - maximumMessageBytes: the maximum number of bytes read for one message.
const (
	endpointFile        = "notifications.json"
	connectionTimeout   = 250 * time.Millisecond
	maximumMessageBytes = 1024
)

// endpoint is the published location of a Listener.
type endpoint struct {
	// Address is the listener's loopback host and port.
	Address string `json:"address"`
	// Token is the secret that a message must repeat for the listener to accept it.
	Token string `json:"token"`
}

// message asks SafeRM Notify to notify the user about one action.
type message struct {
	// ID is the ID of the action that awaits review.
	ID int64 `json:"id"`
	// Token is the token from the listener's endpoint.
	Token string `json:"token"`
}

// Listener receives pending action IDs from local clients that supply its
// published token.
type Listener struct {
	// socket accepts the connections that deliver messages.
	socket net.Listener
	// endpoint is the address and token that the listener published.
	endpoint endpoint
	// path is the location of the endpoint file.
	path string
}

// Listen returns a listener for pending action IDs on a local IPv4 port. It
// publishes the address and a new token in the notification endpoint file under
// the supplied home directory.
func Listen(ctx context.Context, home string) (*Listener, error) {
	configuration := net.ListenConfig{}

	socket, err := configuration.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errs.ErrNotificationReceive, err)
	}

	listener := &Listener{socket: socket, endpoint: endpoint{Address: socket.Addr().String(), Token: uuid.NewString()}, path: filepath.Join(home, config.Directory, endpointFile)}

	document, err := json.Marshal(listener.endpoint)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(listener.path), filesystem.PrivateDirectoryMode)
	}

	if err == nil {
		err = os.WriteFile(listener.path, document, filesystem.PrivateFileMode)
	}

	if err != nil {
		return nil, fmt.Errorf("%q: %w: %w", listener.path, errs.ErrNotificationReceive, errors.Join(err, socket.Close()))
	}

	return listener, nil
}

// Receive accepts one connection and returns the action ID from its first
// message. It returns ErrInputInvalid for a mismatched token or nonpositive ID,
// and wraps ErrNotificationReceive on a connection or decoding failure.
func (listener *Listener) Receive() (int64, error) {
	connection, err := listener.socket.Accept()
	if err != nil {
		return 0, fmt.Errorf("%w: %w", errs.ErrNotificationReceive, err)
	}
	defer connection.Close() //nolint:errcheck // Closing a received message's connection cannot change its validity.

	if err = connection.SetDeadline(time.Now().Add(connectionTimeout)); err != nil {
		return 0, fmt.Errorf("%w: %w", errs.ErrNotificationReceive, err)
	}

	var request message
	if err = json.NewDecoder(io.LimitReader(connection, maximumMessageBytes)).Decode(&request); err != nil {
		return 0, fmt.Errorf("%w: %w", errs.ErrNotificationReceive, err)
	}

	if request.Token != listener.endpoint.Token || request.ID <= 0 {
		return 0, errs.ErrInputInvalid
	}

	return request.ID, nil
}

// Close closes the listener and removes its endpoint file.
func (listener *Listener) Close() error {
	closeErr := listener.socket.Close()

	removeErr := os.Remove(listener.path)
	if errors.Is(removeErr, os.ErrNotExist) {
		removeErr = nil
	}

	if err := errors.Join(closeErr, removeErr); err != nil {
		return fmt.Errorf("%q: %w: %w", listener.path, errs.ErrNotificationReceive, err)
	}

	return nil
}

// Send reads the endpoint under the supplied home directory and sends the
// pending action ID to its listener. It returns nil if the endpoint file is
// missing or the connection attempt fails. After decoding the endpoint, it
// returns ErrInputInvalid if it cannot split the address into host and port,
// the host differs from 127.0.0.1, the token is empty, or the ID is
// nonpositive.
func Send(ctx context.Context, home string, actionID int64) error {
	document, err := os.ReadFile(filepath.Join(home, config.Directory, endpointFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	var destination endpoint
	if err == nil {
		err = json.Unmarshal(document, &destination)
	}

	if err != nil {
		return fmt.Errorf("%w: %w", errs.ErrNotificationSend, err)
	}

	host, _, err := net.SplitHostPort(destination.Address)
	if err != nil || host != "127.0.0.1" || destination.Token == "" || actionID <= 0 {
		return errs.ErrInputInvalid
	}

	dialer := net.Dialer{Timeout: connectionTimeout}

	connection, err := dialer.DialContext(ctx, "tcp4", destination.Address)
	if err != nil {
		return nil // A disabled or exited SafeRM Notify leaves no running listener.
	}
	defer connection.Close() //nolint:errcheck // Delivery errors are reported by Encode; closing does not acknowledge delivery.

	if err = connection.SetWriteDeadline(time.Now().Add(connectionTimeout)); err == nil {
		err = json.NewEncoder(connection).Encode(message{ID: actionID, Token: destination.Token})
	}

	if err != nil {
		return fmt.Errorf("%d: %w: %w", actionID, errs.ErrNotificationSend, err)
	}

	return nil
}
