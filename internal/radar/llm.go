package radar

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Asker asks a model a system prompt and a user message, and decodes the
// JSON object it answers into out.
type Asker func(ctx context.Context, system, user string, out any) error

// llmTimeout bounds one call: a batch of 25 stories takes a minute or so.
const llmTimeout = 2 * time.Minute

// NewAsker returns the Asker for m.
func NewAsker(m Model) Asker {
	return func(ctx context.Context, system, user string, out any) error {
		ctx, cancel := context.WithTimeout(ctx, llmTimeout)
		defer cancel()
		body, _ := json.Marshal(map[string]any{
			"model":       m.Model,
			"temperature": 0.2,
			"messages":    []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": user}},
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(m.Base, "/")+"/chat/completions", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+m.Key)
		req.Header.Set("User-Agent", "radar/1.0")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return fmt.Errorf("连不上模型接口：%w", err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("模型接口 %d：%s", res.StatusCode, cut(string(data), 200))
		}
		var reply struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(data, &reply); err != nil || len(reply.Choices) == 0 {
			return fmt.Errorf("模型接口返回的不是聊天结果：%s", cut(string(data), 200))
		}
		return ParseJSON(reply.Choices[0].Message.Content, out)
	}
}

// ParseJSON decodes the JSON object in a reply, which models may wrap in a
// code fence or a sentence.
func ParseJSON(s string, out any) error {
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j < i {
		return errors.New("模型没有返回 JSON：" + cut(s, 120))
	}
	if err := json.Unmarshal([]byte(s[i:j+1]), out); err != nil {
		return fmt.Errorf("模型返回的 JSON 有误：%w", err)
	}
	return nil
}
