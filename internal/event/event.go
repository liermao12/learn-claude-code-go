package event

import (
	"encoding/json"
	"time"
)

type EventType string

const (
	EventRunStarted     EventType = "run.started"
	EventModelRequested EventType = "model.requested"
	EventModelResponded EventType = "model.responded"
	EventToolStarted    EventType = "tool.started"
	EventToolCompleted  EventType = "tool.completed"
	EventToolFailed     EventType = "tool.failed"
	EventRunCompleted   EventType = "run.completed"
	EventRunFailed      EventType = "run.failed"
)

type Event struct {
	Sequence   uint64          `json:"sequence"`
	Type       EventType       `json:"type"`
	RunID      string          `json:"run_id"`
	At         time.Time       `json:"at"`
	MessageID  string          `json:"message_id,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
}
