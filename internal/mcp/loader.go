package mcp

import (
	"context"
	"fmt"
	"github.com/liermao12/learn-claude-code-go/internal/tool"
	"strings"
)

// LoadTools
// ctx：控制连接和工具发现的取消、超时。
// serverName：生成 mcp__server__tool 全限定名称。
// client：连接 MCP 并执行 tools/list。
// registry：接收转换完成的 RemoteTool。
func LoadTools(ctx context.Context,
	serverName string,
	client Client,
	registry *tool.Registry) error {
	if strings.TrimSpace(serverName) == "" {
		return fmt.Errorf("mcp server name is empty")
	}

	if client == nil {
		return fmt.Errorf("mcp client is nil")
	}

	if registry == nil {
		return fmt.Errorf("tool registry is nil")
	}

	serverName = strings.TrimSpace(serverName)
	if err := client.Connect(ctx); err != nil {
		return fmt.Errorf(
			"connect to mcp server %q: %w",
			serverName,
			err,
		)
	}

	remoteTools, err := client.ListTools(ctx)

	if err != nil {
		return fmt.Errorf(
			"list tools from mcp server %q: %w",
			serverName,
			err,
		)
	}

	for _, remote := range remoteTools {
		remoteTool := NewRemoteTool(serverName, remote, client)

		if err := registry.Register(remoteTool); err != nil {
			return fmt.Errorf(
				"register mcp tool %q from server %q: %w",
				remote.Name,
				serverName,
				err,
			)
		}
	}

	return nil
}
