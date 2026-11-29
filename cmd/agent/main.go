package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/liermao12/learn-claude-code-go/internal/agent"
	"github.com/liermao12/learn-claude-code-go/internal/event"
	"github.com/liermao12/learn-claude-code-go/internal/message"
	"github.com/liermao12/learn-claude-code-go/internal/model"
	"github.com/liermao12/learn-claude-code-go/internal/tool"
)

type FakeModel struct{}

func (*FakeModel) Call(ctx context.Context, messages []message.Message) (message.Message, error) {
	for _, msg := range messages {
		for _, block := range msg.Content {
			if block.Type == message.BlockToolResult {
				// 如果消息里面已经有工具调用结果了
				return message.Message{
					ID:        "assistant-turn-2",
					Role:      message.RoleAssistant,
					CreatedAt: time.Now(),
					Content: []message.ContentBlock{
						{
							Type: message.BlockText,
							Text: "根据工具结果完成诊断：" + block.Output,
						},
					},
				}, nil
			}
		}
	}
	// 模拟模型返回
	return message.Message{
		ID:        "assistant-turn-1",
		Role:      message.RoleAssistant,
		CreatedAt: time.Now(),
		Content: []message.ContentBlock{
			{
				Type: message.BlockText,
				Text: "我需要先读取工单内容。",
			},
			{
				Type:      message.BlockToolUse,
				ToolUseID: "call-jira-001",
				ToolName:  "jira.get_issue",
				Input: json.RawMessage(
					`{"issue_key":"TICKET-26614"}`,
				),
			},
		},
	}, nil
}

type PrintEventHandler struct{}

func (*PrintEventHandler) Handle(evt event.Event) {
	fmt.Printf(
		"%d %-20s message=%s tool=%s\n",
		evt.Sequence,
		evt.Type,
		evt.MessageID,
		evt.ToolCallID,
	)
}

func main() {
	fmt.Println("learn-claude-code-go: Agent Harness learning project")

	registry := tool.NewRegistry()
	err := registry.Register(&tool.JiraGetIssueTool{})
	if err != nil {
		panic(err)
	}

	anthropicModel := &model.AnthropicModel{
		Client:     &http.Client{Timeout: 120 * time.Second},
		BaseURL:    os.Getenv("MODEL_BASE_URL"),
		APIKey:     os.Getenv("MODEL_API_KEY"),
		EndUser:    os.Getenv("MODEL_USER"),
		APIVersion: "2023-06-01",
		Model:      "deepseek-v4-flash",
		MaxTokens:  4096,
		Tools:      registry.Definitions(),
	}

	runner := agent.Runner{
		Model:        anthropicModel,
		ToolExecutor: registry,
		EventHandler: &PrintEventHandler{},
		MaxTurns:     5,
	}

	msg1 := message.Message{
		ID:        "system-1",
		Role:      message.RoleSystem,
		CreatedAt: time.Now(),
		Content: []message.ContentBlock{
			{
				Type: message.BlockText,
				Text: "你是一个交易工单诊断专家",
			},
		},
	}

	msg2 := message.Message{
		ID:        "user-1",
		Role:      message.RoleUser,
		CreatedAt: time.Now(),
		Content: []message.ContentBlock{
			{
				Type: message.BlockText,
				Text: "诊断 TICKET-26614",
			},
		},
	}

	msgs := []message.Message{msg1, msg2}

	result, err := runner.Run(context.Background(), "1", msgs)
	if err != nil {
		fmt.Println("运行失败：", err)
		return
	}
	for _, block := range result.Content {
		if block.Type == message.BlockText {
			fmt.Println("最终答案：", block.Text)
		}
	}
}
