package mcp

import (
	"context"
	"encoding/json"
)

// Config 连接说明, 要连接哪个 MCP Server，以及连接时带什么请求头。
type Config struct {
	Name    string            `json:"name"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

// RemoteToolDefinition 远端工具说明
// MCP Server 通过 tools/list 告诉 Runtime
type RemoteToolDefinition struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

// Result 远端调用结果
type Result struct {
	Content string
	IsError bool
}

// Client 任何东西只要能连接、列出工具、调用工具和关闭连接，就可以作为 MCP Client
type Client interface {
	Connect(ctx context.Context) error
	ListTools(ctx context.Context) ([]RemoteToolDefinition, error)
	CallTool(ctx context.Context, name string, input json.RawMessage) (Result, error)
	Close() error
}
