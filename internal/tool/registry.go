package tool

import (
	"context"
	"errors"
	"fmt"
	"github.com/liermao12/learn-claude-code-go/internal/message"
	"sort"
	"strings"
)

type Registry struct {
	tools map[string]Tool
}

func NewRegistry() *Registry {
	return &Registry{
		tools: make(map[string]Tool),
	}
}

func (r *Registry) Register(t Tool) error {
	if r == nil {
		return fmt.Errorf("tool registry is nil")
	}

	if t == nil {
		return fmt.Errorf("tool is nil")
	}

	definition := t.Definition()
	name := strings.TrimSpace(definition.Name)
	if name == "" {
		return fmt.Errorf("tool name is empty")
	}

	if r.tools == nil {
		r.tools = make(map[string]Tool)
	}

	if _, ok := r.tools[name]; ok {
		return fmt.Errorf("tool %q already registered", name)
	}
	r.tools[name] = t
	return nil
}

func (r *Registry) Find(name string) (Tool, bool) {
	if r == nil {
		return nil, false
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return nil, false
	}

	t, ok := r.tools[name]
	return t, ok
}

// Definitions 所有工具的定义提供给模型：
func (r *Registry) Definitions() []Definition {
	if r == nil || len(r.tools) == 0 {
		return nil
	}

	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	sort.Strings(names)

	definitions := make([]Definition, 0, len(names))
	for _, name := range names {
		definition := r.tools[name].Definition()
		definition.Name = name
		definitions = append(definitions, definition)
	}
	return definitions
}

func (r *Registry) Execute(ctx context.Context, toolUse message.ContentBlock) (message.ContentBlock, error) {
	if toolUse.Type != message.BlockToolUse {
		return message.ContentBlock{}, fmt.Errorf("expected tool_use block")
	}
	if toolUse.ToolUseID == "" {
		return message.ContentBlock{}, fmt.Errorf("tool_use_id is empty")
	}
	tool, has := r.Find(toolUse.ToolName)
	if !has {
		return message.ContentBlock{
			Type:      message.BlockToolResult,
			ToolUseID: toolUse.ToolUseID,
			Output:    fmt.Sprintf("tool %q not found", toolUse.ToolName),
			IsError:   true,
		}, nil
	}
	err := tool.Validate(toolUse.Input)
	if err != nil {
		return message.ContentBlock{
			Type:      message.BlockToolResult,
			ToolUseID: toolUse.ToolUseID,
			Output: fmt.Sprintf(
				"tool %q input is invalid: %v",
				toolUse.ToolName,
				err,
			),
			IsError: true,
		}, nil
	}
	result, err := tool.Call(ctx, toolUse.Input)
	if err != nil {
		if errors.Is(err, context.Canceled) ||
			errors.Is(err, context.DeadlineExceeded) {
			return message.ContentBlock{}, err
		}

		return message.ContentBlock{
			Type:      message.BlockToolResult,
			ToolUseID: toolUse.ToolUseID,
			Output:    fmt.Sprintf("tool %q failed: %v", toolUse.ToolName, err),
			IsError:   true,
		}, nil
	}

	return message.ContentBlock{
		Type:      message.BlockToolResult,
		ToolUseID: toolUse.ToolUseID,
		Output:    result,
		IsError:   false,
	}, nil
}
