package tool

import (
	"context"
	"encoding/json"
)

type Definition struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

type Tool interface {
	Definition() Definition
	Validate(input json.RawMessage) error
	Call(ctx context.Context, input json.RawMessage) (string, error)
}
