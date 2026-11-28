package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/liermao12/learn-claude-code-go/internal/event"
	"github.com/liermao12/learn-claude-code-go/internal/message"
)

type Model interface {
	//Call  模型调用，返回模型生成的 assistant 消息
	Call(ctx context.Context, messages []message.Message) (message.Message, error)
}

type ToolExecutor interface {
	// Execute 工具调用，返回工具调用结果
	Execute(ctx context.Context, toolUse message.ContentBlock) (message.ContentBlock, error)
}

type EventHandler interface {
	// Handle 记录每一次调用事件
	Handle(evt event.Event)
}

type Runner struct {
	Model        Model
	ToolExecutor ToolExecutor
	EventHandler EventHandler
	MaxTurns     int
}

func (r *Runner) Run(ctx context.Context, runID string, messages []message.Message) (message.Message, error) {
	var sequence uint64
	// 记录开始发生事件
	emit := func(evt event.Event) {
		sequence++
		evt.Sequence = sequence
		evt.RunID = runID
		evt.At = time.Now()
		if r.EventHandler != nil {
			r.EventHandler.Handle(evt)
		}
	}

	emit(event.Event{
		Type: event.EventRunStarted,
	})

	for turn := 0; turn < r.MaxTurns; turn++ {
		// 1. 发出模型请求事件
		emit(event.Event{
			Type: event.EventModelRequested,
		})

		// 2. 调用模型
		assistantMessage, err := r.Model.Call(ctx, messages)

		// 3. 处理模型调用失败
		if err != nil {
			// 记录模型调用失败的事件
			emit(event.Event{
				Type: event.EventRunFailed,
			})
			return message.Message{}, fmt.Errorf(
				"model call failed on turn %d: %w",
				turn+1,
				err,
			)
		}

		// 4. 保存模型响应并发送事件
		messages = append(messages, assistantMessage)

		emit(event.Event{
			Type:      event.EventModelResponded,
			MessageID: assistantMessage.ID,
		})

		// 收集本轮模型响应中的全部工具调用，供 Runtime 去逐个执行。
		var toolUses []message.ContentBlock

		for _, block := range assistantMessage.Content {
			if block.Type == message.BlockToolUse {
				toolUses = append(toolUses, block)
			}
		}

		// 没有工具调用表示模型已经给出最终答案，结束本次 Agent Loop。
		// 这是“模型自主终止”的最简规则。生产级 Runtime 通常还会增加检查
		if len(toolUses) == 0 {
			emit(event.Event{
				Type:      event.EventRunCompleted,
				MessageID: assistantMessage.ID,
			})
			return assistantMessage, nil
		}

		// Runtime 去逐个执行工具
		var toolResults []message.ContentBlock
		for _, toolUse := range toolUses {
			// 先记录工具开始执行的事件
			emit(event.Event{
				Type:       event.EventToolStarted,
				ToolCallID: toolUse.ToolUseID,
			})
			toolResult, err := r.ToolExecutor.Execute(ctx, toolUse)
			if err != nil {
				// 记录工具调用失败的事件
				emit(event.Event{
					Type:       event.EventToolFailed,
					ToolCallID: toolUse.ToolUseID,
				})

				emit(event.Event{
					Type: event.EventRunFailed,
				})

				return message.Message{}, fmt.Errorf(
					"tool %q failed on turn %d: %w",
					toolUse.ToolName,
					turn+1,
					err,
				)
			}
			toolResult.Type = message.BlockToolResult
			toolResult.ToolUseID = toolUse.ToolUseID

			toolResults = append(toolResults, toolResult)

			// 记录工具调用成功的事件
			emit(event.Event{
				Type:       event.EventToolCompleted,
				ToolCallID: toolUse.ToolUseID,
			})
		}

		messages = append(messages, message.Message{
			ID:        fmt.Sprintf("%s-tool-results-%d", runID, turn+1),
			Role:      message.RoleUser,
			Content:   toolResults,
			CreatedAt: time.Now(),
		})
	}

	// 记录轮次不够的失败事件
	emit(event.Event{
		Type: event.EventRunFailed,
	})

	return message.Message{}, fmt.Errorf("agent exceeded max turns: %d",
		r.MaxTurns)
}
