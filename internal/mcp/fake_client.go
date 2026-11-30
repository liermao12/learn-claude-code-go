package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

type FakeClient struct {
	connected bool                   // 模拟是否完成 MCP 连接。
	tools     []RemoteToolDefinition // 模拟 tools/list 返回的工具。
	results   map[string]Result      // 按照工具名称模拟 tools/call 的结果。
}

var _ Client = (*FakeClient)(nil)

func NewFakeClient(tools []RemoteToolDefinition, results map[string]Result) *FakeClient {
	return &FakeClient{
		tools:   tools,
		results: results,
	}
}

func (c *FakeClient) Connect(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.connected = true
	return nil
}

func (c *FakeClient) ListTools(ctx context.Context) ([]RemoteToolDefinition, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if !c.connected {
		return nil, errors.New("mcp client is not connected")
	}
	return append([]RemoteToolDefinition(nil), c.tools...), nil
}

func (c *FakeClient) CallTool(ctx context.Context, name string, input json.RawMessage) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	if !c.connected {
		return Result{}, errors.New("mcp client is not connected")
	}

	result, ok := c.results[name]
	if !ok {
		return Result{}, fmt.Errorf("mcp tool %q not found", name)
	}

	return result, nil
}

func (c *FakeClient) Close() error {
	c.connected = false
	return nil
}
