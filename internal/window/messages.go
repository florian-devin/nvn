package window

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Events written by the helper on file descriptor 3, one JSON object per
// line (specs/cli/embedded-window.md#protocol-between-nvn-and-the-helper).
const (
	EventUnavailable = "unavailable"
	EventReady       = "ready"
	EventFailed      = "failed"
	EventClosed      = "closed"
)

// ExitUnavailable is the helper's exit code after an "unavailable" event.
const ExitUnavailable = 10

// Renderer sandbox modes in the "ready" message (REQ-CLI-019). With
// SandboxOff, Reason says why.
const (
	SandboxNamespace = "namespace"
	SandboxOff       = "off"
)

// Message is one line of the helper's event stream.
type Message struct {
	Event    string `json:"event"`
	Reason   string `json:"reason,omitempty"`
	CEF      string `json:"cef,omitempty"`
	Chromium string `json:"chromium,omitempty"`
	Sandbox  string `json:"sandbox,omitempty"`
}

// Write writes one message as a line.
func (m Message) Write(w io.Writer) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// ParseMessage reads one line of the event stream. Unknown events are an
// error; unknown fields are ignored.
func ParseMessage(line []byte) (Message, error) {
	var m Message
	if err := json.Unmarshal(line, &m); err != nil {
		return Message{}, fmt.Errorf("window helper: invalid message: %v", err)
	}
	switch m.Event {
	case EventReady, EventClosed:
	case EventUnavailable, EventFailed:
		if m.Reason == "" {
			return Message{}, errors.New("window helper: " + m.Event + " without a reason")
		}
	default:
		return Message{}, fmt.Errorf("window helper: unknown event %q", m.Event)
	}
	return m, nil
}
