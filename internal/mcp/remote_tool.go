package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/liermao12/learn-claude-code-go/internal/tool"
)

type RemoteTool struct {
	serverName string          //MCP Server 名称，例如 sage。
	remoteName string          //Server 中的原始工具名，例如 get_issue。
	definition tool.Definition //转换成现有 Tool System 后，提供给模型看的定义。
	client     Client          //真正执行 tools/call 的 MCP Client。
}

func NewRemoteTool(
	serverName string,
	remote RemoteToolDefinition,
	client Client,
) *RemoteTool {
	return &RemoteTool{
		serverName: serverName,
		remoteName: remote.Name,
		definition: tool.Definition{
			Name:        fmt.Sprintf("mcp__%s__%s", serverName, remote.Name),
			Description: remote.Description,
			InputSchema: remote.InputSchema,
		},
		client: client,
	}
}

func (t *RemoteTool) Definition() tool.Definition {
	return t.definition
}

func (t *RemoteTool) Validate(input json.RawMessage) error {
	if len(input) == 0 {
		return fmt.Errorf("mcp tool input is empty")
	}

	var object map[string]json.RawMessage
	if err := json.Unmarshal(input, &object); err != nil {
		return fmt.Errorf("mcp tool input must be a JSON object: %w", err)
	}

	if object == nil {
		return fmt.Errorf("mcp tool input must be a JSON object")
	}

	return nil
}

func (t *RemoteTool) Call(ctx context.Context, input json.RawMessage) (string, error) {
	if t.client == nil {
		return "", fmt.Errorf("mcp client is nil")
	}
	result, err := t.client.CallTool(ctx, t.remoteName, input)
	if err != nil {
		return "", fmt.Errorf(
			"call mcp tool %q on server %q: %w",
			t.remoteName,
			t.serverName,
			err,
		)
	}
	if result.IsError {
		return "", fmt.Errorf(
			"mcp tool %q failed: %s",
			t.remoteName,
			result.Content,
		)
	}
	return result.Content, nil
}

var _ tool.Tool = (*RemoteTool)(nil)
