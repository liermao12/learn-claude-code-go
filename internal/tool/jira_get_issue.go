package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type JiraGetIssueTool struct{}

func (t *JiraGetIssueTool) Call(
	ctx context.Context,
	input json.RawMessage,
) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	// 保证直接调用 Tool 时也不会绕过校验。
	if err := t.Validate(input); err != nil {
		return "", err
	}

	var params jiraGetIssueInput
	if err := json.Unmarshal(input, &params); err != nil {
		return "", fmt.Errorf("decode jira.get_issue input: %w", err)
	}

	issueKey := strings.TrimSpace(params.IssueKey)

	return fmt.Sprintf(
		"工单 %s：商家批量发货时页面提示失败，"+
			"但抽查订单已经发货成功并生成了运单号。",
		issueKey,
	), nil
}

func (*JiraGetIssueTool) Definition() Definition {
	return Definition{
		Name:        "jira.get_issue",
		Description: "根据工单号读取工单内容",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"issue_key": {
					"type": "string",
					"description": "工单号"
				}
			},
			"required": ["issue_key"],
			"additionalProperties": false
		}`),
	}
}

type jiraGetIssueInput struct {
	IssueKey string `json:"issue_key"`
}

var _ Tool = (*JiraGetIssueTool)(nil)

func (*JiraGetIssueTool) Validate(input json.RawMessage) error {
	var params jiraGetIssueInput

	if err := json.Unmarshal(input, &params); err != nil {
		return fmt.Errorf("decode jira.get_issue input: %w", err)
	}

	params.IssueKey = strings.TrimSpace(params.IssueKey)
	if params.IssueKey == "" {
		return fmt.Errorf("issue_key is required")
	}

	return nil
}
