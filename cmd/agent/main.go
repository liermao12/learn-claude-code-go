package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/liermao12/learn-claude-code-go/internal/agent"
	"github.com/liermao12/learn-claude-code-go/internal/event"
	"github.com/liermao12/learn-claude-code-go/internal/message"
	"time"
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
				Text: "我需要先读取 OJML 工单内容。",
			},
			{
				Type:      message.BlockToolUse,
				ToolUseID: "call-jira-001",
				ToolName:  "jira.get_issue",
				Input: json.RawMessage(
					`{\"issue_key\":\"OJML-26614\"}`,
				),
			},
		},
	}, nil
}

type FakeToolExecutor struct{}

func (*FakeToolExecutor) Execute(ctx context.Context, toolUse message.ContentBlock) (message.ContentBlock, error) {

	return message.ContentBlock{
		Output: "工单 OJML-26614：商家批量发货时页面提示失败，" +
			"但抽查订单已经发货成功并生成了运单号。",
		IsError: false,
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
	runner := agent.Runner{
		Model:        &FakeModel{},
		ToolExecutor: &FakeToolExecutor{},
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
				Text: "诊断 OJML-26614",
			},
		},
	}

	msgs := []message.Message{msg1, msg2}

	result, err := runner.Run(context.Background(), "1", msgs)
	if err != nil {
		fmt.Println("运行失败：", err)
		return
	}
	fmt.Println("最终答案：", result.Content[0].Text)
}
