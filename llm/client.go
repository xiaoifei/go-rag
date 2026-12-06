package llm

import (
	"context"
	"strings"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/option"

	"xiaoifei.top/go-rag/config"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"Content"`
}

type Client struct {
	cfg config.Config
	sdk openai.Client
}

func New(cfg config.Config) *Client {
	opts := []option.RequestOption{}
	if cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(cfg.BaseURL))
	}
	if cfg.APIKey != "" {
		opts = append(opts, option.WithAPIKey(cfg.APIKey))
	}

	// httpClient := &http.Client{
	// 	Transport: debugTransport{
	// 		base: http.DefaultTransport,
	// 	},
	// }
	// opts = append(opts, option.WithHTTPClient(httpClient))

	return &Client{
		cfg: cfg,
		sdk: openai.NewClient(opts...),
	}
}

type StreamHandlerFunc func(content string)

func (c *Client) Stream(ctx context.Context, messages []Message, handle StreamHandlerFunc) (Message, error) {
	stream := c.sdk.Chat.Completions.NewStreaming(
		ctx,
		openai.ChatCompletionNewParams{
			Model:    openai.ChatModel(c.cfg.Model),
			Messages: convertMessages(messages),
		},
	)
	defer stream.Close()

	var content strings.Builder
	role := "assistant"

	for stream.Next() {
		chunk := stream.Current()

		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		if delta.Role != "" {
			role = chunk.Choices[0].Delta.Role
		}

		if delta.Content != "" {
			content.WriteString(delta.Content)
			if handle != nil {
				handle(delta.Content)
			}
		}
	}

	if err := stream.Err(); err != nil {
		return Message{}, err
	}

	return Message{
		Role:    role,
		Content: content.String(),
	}, nil
}

func convertMessages(messages []Message) []openai.ChatCompletionMessageParamUnion {
	out := make([]openai.ChatCompletionMessageParamUnion, 0, len(messages))

	for _, m := range messages {
		switch m.Role {
		case "system":
			out = append(out, openai.SystemMessage(m.Content))
		case "user":
			out = append(out, openai.UserMessage(m.Content))
		case "assistant":
			out = append(out, openai.AssistantMessage(m.Content))
		}
	}

	return out
}

// type debugTransport struct {
// 	base http.RoundTripper
// }

// func (t debugTransport) RoundTrip(req *http.Request) (*http.Response, error) {
// 	resp, err := t.base.RoundTrip(req)
// 	if err != nil {
// 		return nil, err
// 	}

// 	body, err := io.ReadAll(resp.Body)
// 	if err != nil {
// 		return nil, err
// 	}

// 	resp.Body = io.NopCloser(bytes.NewReader(body))

// 	fmt.Printf("HTTP Status: %s\n", resp.Status)
// 	fmt.Printf("Response Body: %s\n", body)

// 	return resp, nil
// }
