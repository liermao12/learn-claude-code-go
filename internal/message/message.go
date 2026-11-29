package message

import (
	"encoding/json"
	"time"
)

type Message struct {
	ID        string         `json:"id"`   //消息稳定标识
	Role      Role           `json:"role"` // system、user、assistant
	Content   []ContentBlock `json:"content"`
	CreatedAt time.Time      `json:"created_at"`
}

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

type BlockType string

const (
	BlockText       BlockType = "text" //普通文本；
	BlockThinking   BlockType = "thinking"
	BlockToolUse    BlockType = "tool_use"    //模型提出的工具名、调用 ID 和 JSON 入参；
	BlockToolResult BlockType = "tool_result" //Runtime 返回的结果、错误标志和对应的 Tool Call ID。
)

type ContentBlock struct {
	Type BlockType `json:"type"`
	// text
	Text string `json:"text,omitempty"`

	// thinking
	Thinking  string `json:"thinking,omitempty"`
	Signature string `json:"signature,omitempty"`

	//tool_use
	ToolUseID string          `json:"tool_use_id,omitempty"`
	ToolName  string          `json:"tool_name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`

	// tool_result
	Output  string `json:"output,omitempty"`
	IsError bool   `json:"is_error,omitempty"`
}
