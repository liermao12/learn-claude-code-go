package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// SDKClient 使用官方 Go MCP SDK 连接真实的 MCP Server。
type SDKClient struct {
	config  Config                //保存 MCP Server 的 URL、名称和请求头
	client  *sdkmcp.Client        //官方 SDK 提供的 MCP 客户端，负责协议能力。
	session *sdkmcp.ClientSession //`client` 与某个 MCP Server 建立连接后产生的会话；后续的 tools/list、`tools/call` 都通过它执行。
}

func NewSDKClient(config Config) *SDKClient {
	return &SDKClient{
		config: config,
	}
}

func (c *SDKClient) Connect(ctx context.Context) error {
	if c.config.URL == "" {
		return fmt.Errorf("MCP server URL is required")
	}

	c.client = sdkmcp.NewClient(
		&sdkmcp.Implementation{
			Name:    "learn-claude-code-go",
			Version: "0.1.0",
		},
		nil,
	)

	transport := &sdkmcp.StreamableClientTransport{
		Endpoint:             c.config.URL,
		HTTPClient:           newHeaderHTTPClient(c.config.Headers),
		DisableStandaloneSSE: true,
	}

	session, err := c.client.Connect(ctx, transport, nil)
	if err != nil {
		return fmt.Errorf("connect MCP server %q: %w", c.config.Name, err)
	}

	c.session = session
	return nil
}

func (c *SDKClient) ListTools(ctx context.Context) ([]RemoteToolDefinition, error) {
	if c.session == nil {
		return nil, fmt.Errorf("MCP client is not connected")
	}

	var definitions []RemoteToolDefinition

	//ListTools 只请求一页，需要自己处理 nextCursor
	//Tools：SDK 提供的迭代器，会自动翻页，直到取完所有工具
	for remoteTool, err := range c.session.Tools(ctx, nil) {
		if err != nil {
			return nil, fmt.Errorf(
				"list tools from MCP server %q: %w",
				c.config.Name,
				err,
			)
		}

		inputSchema, err := json.Marshal(remoteTool.InputSchema)
		if err != nil {
			return nil, fmt.Errorf(
				"marshal input schema for MCP tool %q: %w",
				remoteTool.Name,
				err,
			)
		}

		definitions = append(definitions, RemoteToolDefinition{
			Name:        remoteTool.Name,
			Description: remoteTool.Description,
			InputSchema: inputSchema,
		})
	}

	return definitions, nil
}

func (c *SDKClient) CallTool(
	ctx context.Context,
	name string,
	input json.RawMessage,
) (Result, error) {
	if c.session == nil {
		return Result{}, fmt.Errorf("MCP client is not connected")
	}
	if name == "" {
		return Result{}, fmt.Errorf("MCP tool name is required")
	}

	arguments := map[string]any{}
	if len(input) > 0 {
		if err := json.Unmarshal(input, &arguments); err != nil {
			return Result{}, fmt.Errorf(
				"decode arguments for MCP tool %q: %w",
				name,
				err,
			)
		}
	}

	response, err := c.session.CallTool(
		ctx,
		&sdkmcp.CallToolParams{
			Name:      name,
			Arguments: arguments,
		},
	)
	if err != nil {
		return Result{}, fmt.Errorf(
			"call MCP tool %q on server %q: %w",
			name,
			c.config.Name,
			err,
		)
	}
	if response == nil {
		return Result{}, fmt.Errorf(
			"MCP tool %q returned an empty response",
			name,
		)
	}

	payload := struct {
		Content           []sdkmcp.Content `json:"content"`
		StructuredContent any              `json:"structured_content,omitempty"`
	}{
		Content:           response.Content,
		StructuredContent: response.StructuredContent,
	}

	content, err := json.Marshal(payload)
	if err != nil {
		return Result{}, fmt.Errorf(
			"encode result from MCP tool %q: %w",
			name,
			err,
		)
	}

	return Result{
		Content: string(content),
		IsError: response.IsError,
	}, nil
}

func (c *SDKClient) Close() error {
	if c.session == nil {
		return nil
	}

	err := c.session.Close()
	c.session = nil
	c.client = nil

	if err != nil {
		return fmt.Errorf(
			"close MCP server %q: %w",
			c.config.Name,
			err,
		)
	}
	return nil
}

var _ Client = (*SDKClient)(nil)
