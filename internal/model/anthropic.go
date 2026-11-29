package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/liermao12/learn-claude-code-go/internal/message"
	"github.com/liermao12/learn-claude-code-go/internal/tool"
)

type anthropicRequest struct {
	Model     string       `json:"model"`
	MaxTokens int          `json:"max_tokens"`
	System    string       `json:"system,omitempty"`
	Messages  []apiMessage `json:"messages"`
	Tools     []ToolSchema `json:"tools,omitempty"`
}

type apiMessage struct {
	Role    string            `json:"role"`
	Content []apiContentBlock `json:"content"`
}

type apiContentBlock struct {
	Type string `json:"type"`

	Text string `json:"text,omitempty"`

	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	Thinking  string `json:"thinking,omitempty"`
	Signature string `json:"signature,omitempty"`

	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   string `json:"content,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`
}

type anthropicResponse struct {
	ID         string            `json:"id"`
	Role       string            `json:"role"`
	Content    []apiContentBlock `json:"content"`
	StopReason string            `json:"stop_reason"`
}

type ToolSchema struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// toAnthropicMessages 将 Runtime 内部消息转换为 Anthropic Messages API 的请求格式。
// System 消息会从对话列表中提取出来，作为独立的 system 字段返回。
func toAnthropicMessages(messages []message.Message) (string, []apiMessage, error) {
	var systemParts []string
	apiMessages := make([]apiMessage, 0, len(messages))

	for _, msg := range messages {
		if msg.Role == message.RoleSystem {
			for _, block := range msg.Content {
				if block.Type != message.BlockText {
					return "", nil, fmt.Errorf(
						"system message %q contains unsupported block type %q",
						msg.ID,
						block.Type,
					)
				}
				if block.Text != "" {
					systemParts = append(systemParts, block.Text)
				}
			}
			continue
		}

		if msg.Role != message.RoleUser && msg.Role != message.RoleAssistant {
			return "", nil, fmt.Errorf(
				"message %q has unsupported role %q",
				msg.ID,
				msg.Role,
			)
		}

		content := make([]apiContentBlock, 0, len(msg.Content))
		for _, block := range msg.Content {
			switch block.Type {
			case message.BlockText:
				content = append(content, apiContentBlock{
					Type: "text",
					Text: block.Text,
				})

			case message.BlockToolUse:
				if msg.Role != message.RoleAssistant {
					return "", nil, fmt.Errorf(
						"message %q contains tool_use with role %q",
						msg.ID,
						msg.Role,
					)
				}
				if block.ToolUseID == "" || block.ToolName == "" {
					return "", nil, fmt.Errorf(
						"message %q contains tool_use without id or name",
						msg.ID,
					)
				}

				input := block.Input
				if len(input) == 0 {
					input = json.RawMessage(`{}`)
				}
				var inputObject map[string]json.RawMessage
				if err := json.Unmarshal(input, &inputObject); err != nil || inputObject == nil {
					return "", nil, fmt.Errorf(
						"message %q tool_use %q input must be a JSON object",
						msg.ID,
						block.ToolUseID,
					)
				}

				content = append(content, apiContentBlock{
					Type:  "tool_use",
					ID:    block.ToolUseID,
					Name:  block.ToolName,
					Input: input,
				})

			case message.BlockToolResult:
				if msg.Role != message.RoleUser {
					return "", nil, fmt.Errorf(
						"message %q contains tool_result with role %q",
						msg.ID,
						msg.Role,
					)
				}
				if block.ToolUseID == "" {
					return "", nil, fmt.Errorf(
						"message %q contains tool_result without tool_use_id",
						msg.ID,
					)
				}

				content = append(content, apiContentBlock{
					Type:      "tool_result",
					ToolUseID: block.ToolUseID,
					Content:   block.Output,
					IsError:   block.IsError,
				})

			case message.BlockThinking:
				if msg.Role != message.RoleAssistant {
					return "", nil, fmt.Errorf(
						"message %q contains thinking with role %q",
						msg.ID,
						msg.Role,
					)
				}

				content = append(content, apiContentBlock{
					Type:      "thinking",
					Thinking:  block.Thinking,
					Signature: block.Signature,
				})

			default:
				return "", nil, fmt.Errorf(
					"message %q contains unsupported block type %q",
					msg.ID,
					block.Type,
				)
			}
		}

		if len(content) == 0 {
			return "", nil, fmt.Errorf("message %q has no content", msg.ID)
		}

		apiMessages = append(apiMessages, apiMessage{
			Role:    string(msg.Role),
			Content: content,
		})
	}

	return strings.Join(systemParts, "\n\n"), apiMessages, nil
}

func fromAnthropicResponse(response anthropicResponse) (message.Message, error) {
	if response.ID == "" {
		return message.Message{}, fmt.Errorf("anthropic response has no message id")
	}
	if response.Role != "assistant" {
		return message.Message{}, fmt.Errorf(
			"anthropic response %q has unsupported role %q",
			response.ID,
			response.Role,
		)
	}
	if len(response.Content) == 0 {
		return message.Message{}, fmt.Errorf(
			"anthropic response %q has no content",
			response.ID,
		)
	}

	content := make(
		[]message.ContentBlock,
		0,
		len(response.Content),
	)

	for index, block := range response.Content {
		switch block.Type {
		case "text":
			content = append(content, message.ContentBlock{
				Type: message.BlockText,
				Text: block.Text,
			})

		case "tool_use":
			if block.ID == "" || block.Name == "" {
				return message.Message{}, fmt.Errorf(
					"anthropic response %q content block %d has tool_use without id or name",
					response.ID,
					index,
				)
			}

			input := block.Input
			if len(input) == 0 {
				input = json.RawMessage(`{}`)
			}
			var inputObject map[string]json.RawMessage
			if err := json.Unmarshal(input, &inputObject); err != nil || inputObject == nil {
				return message.Message{}, fmt.Errorf(
					"anthropic response %q tool_use %q input must be a JSON object",
					response.ID,
					block.ID,
				)
			}

			content = append(content, message.ContentBlock{
				Type:      message.BlockToolUse,
				ToolUseID: block.ID,
				ToolName:  block.Name,
				Input:     input,
			})
		case "thinking":
			content = append(content, message.ContentBlock{
				Type:      message.BlockThinking,
				Thinking:  block.Thinking,
				Signature: block.Signature,
			})

		default:
			return message.Message{}, fmt.Errorf(
				"anthropic response %q contains unsupported block type %q at index %d",
				response.ID,
				block.Type,
				index,
			)
		}
	}

	return message.Message{
		ID:        response.ID,
		Role:      message.RoleAssistant,
		Content:   content,
		CreatedAt: time.Now(),
	}, nil
}

type AnthropicModel struct {
	APIVersion   string       // Anthropic API 版本，由启动配置提供
	Client       *http.Client //执行 HTTP 请求，并由外部配置超时和连接池；
	BaseURL      string       //例如 Anthropic 官方或兼容网关地址；
	APIKey       string       //鉴权凭据；
	EndUser      string
	Model        string //模型名称；
	MaxTokens    int    //最大输出 Token；
	SystemPrompt string //Adapter 固定附加的系统提示词；
	Tools        []tool.Definition
}

// toAnthropicTools 将 Runtime 中立的工具定义转换为 Anthropic 协议 DTO。
func toAnthropicTools(definitions []tool.Definition) []ToolSchema {
	if len(definitions) == 0 {
		return nil
	}

	tools := make([]ToolSchema, 0, len(definitions))
	for _, definition := range definitions {
		tools = append(tools, ToolSchema{
			Name:        definition.Name,
			Description: definition.Description,
			InputSchema: definition.InputSchema,
		})
	}

	return tools
}

func (m *AnthropicModel) Call(ctx context.Context, messages []message.Message) (message.Message, error) {
	if strings.TrimSpace(m.BaseURL) == "" {
		return message.Message{}, fmt.Errorf("anthropic base URL is empty")
	}
	if strings.TrimSpace(m.APIKey) == "" {
		return message.Message{}, fmt.Errorf("anthropic API key is empty")
	}
	if strings.TrimSpace(m.Model) == "" {
		return message.Message{}, fmt.Errorf("anthropic model is empty")
	}
	if m.MaxTokens <= 0 {
		return message.Message{}, fmt.Errorf("anthropic max tokens must be greater than zero")
	}

	system, apiMessages, err := toAnthropicMessages(messages)
	if err != nil {
		return message.Message{}, fmt.Errorf(
			"convert messages to anthropic format: %w",
			err,
		)
	}
	// Adapter 固定的系统提示词和消息中的 System 内容合并。
	systemParts := make([]string, 0, 2)
	if strings.TrimSpace(m.SystemPrompt) != "" {
		systemParts = append(systemParts, strings.TrimSpace(m.SystemPrompt))
	}
	if strings.TrimSpace(system) != "" {
		systemParts = append(systemParts, strings.TrimSpace(system))
	}

	payload := anthropicRequest{
		Model:     m.Model,
		MaxTokens: m.MaxTokens,
		System:    strings.Join(systemParts, "\n\n"),
		Messages:  apiMessages,
		Tools:     toAnthropicTools(m.Tools),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return message.Message{}, fmt.Errorf("encode anthropic request: %w", err)
	}
	url := strings.TrimRight(m.BaseURL, "/") + "/v1/messages"
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		url,
		bytes.NewReader(body),
	)
	if err != nil {
		return message.Message{}, fmt.Errorf("create anthropic request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("x-api-key", m.APIKey)
	request.Header.Set("anthropic-version", m.APIVersion)

	if strings.TrimSpace(m.EndUser) != "" {
		request.Header.Set("X-End-User", m.EndUser)
	}

	client := m.Client
	if client == nil {
		client = http.DefaultClient
	}

	response, err := client.Do(request)
	if err != nil {
		return message.Message{}, fmt.Errorf("call anthropic API: %w", err)
	}
	defer response.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 10<<20))
	if err != nil {
		return message.Message{}, fmt.Errorf("read anthropic response: %w", err)
	}

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return message.Message{}, fmt.Errorf(
			"anthropic API returned HTTP %d: %s",
			response.StatusCode,
			strings.TrimSpace(string(responseBody)),
		)
	}

	var apiResponse anthropicResponse
	if err := json.Unmarshal(responseBody, &apiResponse); err != nil {
		return message.Message{}, fmt.Errorf(
			"decode anthropic response: %w",
			err,
		)
	}

	return fromAnthropicResponse(apiResponse)
}
