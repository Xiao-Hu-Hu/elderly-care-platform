package aichat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type DeepSeekConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	Timeout time.Duration
}

type DeepSeekClient struct {
	baseURL string
	apiKey  string
	model   string
	client  *http.Client
}

func NewDeepSeekClient(cfg DeepSeekConfig) *DeepSeekClient {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &DeepSeekClient{
		baseURL: strings.TrimSpace(cfg.BaseURL),
		apiKey:  strings.TrimSpace(cfg.APIKey),
		model:   strings.TrimSpace(cfg.Model),
		client:  &http.Client{Timeout: timeout},
	}
}

func (c *DeepSeekClient) GenerateReply(ctx context.Context, systemPrompt string, history []Message, userMessage string) (string, error) {
	var builder strings.Builder
	reply, err := c.StreamReply(ctx, systemPrompt, history, userMessage, func(delta string) error {
		builder.WriteString(delta)
		return nil
	})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(reply) != "" {
		return reply, nil
	}
	return builder.String(), nil
}

func (c *DeepSeekClient) StreamReply(ctx context.Context, systemPrompt string, history []Message, userMessage string, onDelta func(string) error) (string, error) {
	if c.baseURL == "" || c.model == "" || c.apiKey == "" {
		msg := "AI 助手尚未配置 DeepSeek 模型参数。请补充模型名、密钥和接口地址后重试。"
		if onDelta != nil {
			if err := onDelta(msg); err != nil {
				return "", err
			}
		}
		return msg, nil
	}

	endpoint := strings.TrimRight(c.baseURL, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}

	payload := deepseekChatRequest{
		Model: c.model,
		Messages: append([]deepseekMessage{
			{Role: "system", Content: systemPrompt},
		}, buildDeepSeekMessages(history, userMessage)...),
		Temperature: 0.3,
		Stream:      true,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("序列化 DeepSeek 请求失败: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("创建 DeepSeek 请求失败: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("调用 DeepSeek 失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		var result deepseekChatResponse
		if err := json.NewDecoder(resp.Body).Decode(&result); err == nil && result.Error.Message != "" {
			return "", fmt.Errorf("DeepSeek 返回错误: %s", result.Error.Message)
		}
		return "", fmt.Errorf("DeepSeek 返回状态异常: %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 1024), 1024*1024)

	var builder strings.Builder
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}

		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "[DONE]" {
			break
		}

		var chunk deepseekChatStreamResponse
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) == 0 {
			continue
		}

		delta := chunk.Choices[0].Delta.Content
		if delta == "" {
			continue
		}
		builder.WriteString(delta)
		if onDelta != nil {
			if err := onDelta(delta); err != nil {
				return "", err
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("读取 DeepSeek 流式响应失败: %w", err)
	}

	reply := strings.TrimSpace(builder.String())
	if reply == "" {
		return "", fmt.Errorf("DeepSeek 未返回有效回复")
	}
	return reply, nil
}

type deepseekChatRequest struct {
	Model       string            `json:"model"`
	Messages    []deepseekMessage `json:"messages"`
	Temperature float64           `json:"temperature,omitempty"`
	Stream      bool              `json:"stream,omitempty"`
}

type deepseekMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type deepseekChatResponse struct {
	Choices []struct {
		Message deepseekMessage `json:"message"`
	} `json:"choices"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

type deepseekChatStreamResponse struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
}

func buildDeepSeekMessages(history []Message, userMessage string) []deepseekMessage {
	messages := make([]deepseekMessage, 0, len(history)+1)
	for _, message := range history {
		messages = append(messages, deepseekMessage{
			Role:    message.Role,
			Content: message.Content,
		})
	}
	messages = append(messages, deepseekMessage{
		Role:    "user",
		Content: userMessage,
	})
	return messages
}
