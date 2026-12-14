package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"paracetamol/internal/gateway"
)

const (
	modelsPath      = "/v1/models"
	chatPath        = "/v1/chat/completions"
	statusPath      = "/paracetamol/v1/status"
	reportPath      = "/paracetamol/v1/requests/"
	requestIDHeader = "X-Paracetamol-Request-ID"
	reportSchema    = "paracetamol.request-report.v1"
	// responseLimit bounds a single upstream body so a broken engine cannot
	// exhaust memory while the screen is running.
	responseLimit = 16 << 20
)

type toolCall struct {
	ID        string
	Name      string
	Arguments string
}

type chatReply struct {
	invalidContent bool
	Finish         string
	Content        string
	Message        json.RawMessage
	ToolCalls      []toolCall
	RequestID      string
	Headers        http.Header
	Raw            []byte
}

type streamReply struct {
	Content   string
	Finish    string
	Done      bool
	Problems  []string
	RequestID string
	Headers   http.Header
	Raw       []byte
}

type gatewayStatus = gateway.Status

type requestReport = gateway.RequestReport

// client talks to one already-running gateway. It deliberately has no retry
// and no overall timeout of its own: each case carries its own deadline.
type client struct {
	endpoint      string
	key           string
	http          *http.Client
	instance      string
	inventory     string
	reportRaw     []byte
	reportHeaders http.Header
}

func newClient(raw, key string) (*client, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("gateway URL is invalid: %w", err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("gateway URL must be absolute, for example http://127.0.0.1:7455/v1")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return nil, fmt.Errorf("gateway URL must not carry credentials, a query, or a fragment")
	}
	// The gateway root is needed for the request-report endpoint, so require the
	// OpenAI base path instead of guessing where /v1 sits.
	if strings.TrimSuffix(parsed.Path, "/") != "/v1" {
		return nil, fmt.Errorf("gateway URL must end in /v1, for example http://127.0.0.1:7455/v1")
	}
	parsed.Path = ""
	return &client{endpoint: strings.TrimSuffix(parsed.String(), "/"), key: key, http: &http.Client{}},
		nil
}

func (c *client) request(ctx context.Context, method, path string, body []byte, accept string) ([]byte, http.Header, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, reader)
	if err != nil {
		return nil, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", accept)
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	response, err := c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, responseLimit))
	if err != nil {
		return data, response.Header, fmt.Errorf("cannot read gateway response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return data, response.Header, fmt.Errorf("gateway returned HTTP %d: %s", response.StatusCode, clip(string(data), 300))
	}
	return data, response.Header, nil
}

func (c *client) models(ctx context.Context) ([]string, error) {
	data, _, err := c.request(ctx, http.MethodGet, modelsPath, nil, "application/json")
	if err != nil {
		return nil, err
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("gateway model list is not JSON: %w", err)
	}
	ids := make([]string, 0, len(payload.Data))
	for _, model := range payload.Data {
		ids = append(ids, model.ID)
	}
	return ids, nil
}

func (c *client) status(ctx context.Context) (gatewayStatus, error) {
	data, headers, err := c.request(ctx, http.MethodGet, statusPath, nil, "application/json")
	if err != nil {
		return gatewayStatus{}, err
	}
	var status gatewayStatus
	if err := json.Unmarshal(data, &status); err != nil {
		return gatewayStatus{}, fmt.Errorf("gateway status is not JSON: %w", err)
	}
	if status.Schema != gateway.StatusSchema || !gateway.ValidInstanceID(status.InstanceID) || !hexIdentity(status.InventoryFingerprint, 64) || len(headers.Values(gateway.InstanceHeader)) != 1 || headers.Get(gateway.InstanceHeader) != status.InstanceID {
		return gatewayStatus{}, fmt.Errorf("gateway status identity, schema, inventory or instance header is invalid")
	}
	if c.instance != "" && (c.instance != status.InstanceID || c.inventory != status.InventoryFingerprint) {
		return gatewayStatus{}, fmt.Errorf("gateway instance or inventory changed during the screen")
	}
	c.instance, c.inventory = status.InstanceID, status.InventoryFingerprint
	if len(status.Models) == 0 {
		return gatewayStatus{}, fmt.Errorf("gateway status reports no models")
	}
	return status, nil
}

func (c *client) chat(ctx context.Context, body map[string]any) (chatReply, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return chatReply{}, err
	}
	data, headers, err := c.request(ctx, http.MethodPost, chatPath, encoded, "application/json")
	reply := chatReply{RequestID: headers.Get(requestIDHeader), Headers: headers, Raw: data}
	if err != nil {
		return reply, err
	}
	var payload struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content   json.RawMessage `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return reply, fmt.Errorf("completion is not JSON: %w", err)
	}
	if payload.Error != nil {
		return reply, fmt.Errorf("gateway reported %s: %s", payload.Error.Type, payload.Error.Message)
	}
	if len(payload.Choices) != 1 {
		return reply, fmt.Errorf("completion returned %d choices, want 1", len(payload.Choices))
	}
	choice := payload.Choices[0]
	reply.Finish = choice.FinishReason
	if text, ok := decodeContent(choice.Message.Content); ok {
		reply.Content = text
	} else if len(choice.Message.Content) > 0 && string(choice.Message.Content) != "null" {
		reply.invalidContent = true
	}
	for _, call := range choice.Message.ToolCalls {
		reply.ToolCalls = append(reply.ToolCalls, toolCall{ID: call.ID, Name: call.Function.Name, Arguments: call.Function.Arguments})
	}
	message, err := json.Marshal(map[string]any{
		"role":       "assistant",
		"content":    choice.Message.Content,
		"tool_calls": choice.Message.ToolCalls,
	})
	if err == nil {
		reply.Message = message
	}
	return reply, nil
}

func decodeContent(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", false
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text, true
	}
	return "", false
}

func (c *client) stream(ctx context.Context, body map[string]any) (streamReply, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return streamReply{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+chatPath, bytes.NewReader(encoded))
	if err != nil {
		return streamReply{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	response, err := c.http.Do(req)
	if err != nil {
		return streamReply{}, err
	}
	defer response.Body.Close()
	reply := streamReply{RequestID: response.Header.Get(requestIDHeader), Headers: response.Header}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		data, _ := io.ReadAll(io.LimitReader(response.Body, responseLimit))
		reply.Raw = data
		return reply, fmt.Errorf("gateway returned HTTP %d: %s", response.StatusCode, clip(string(data), 300))
	}
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	var collected strings.Builder
	for scanner.Scan() {
		collected.WriteString(scanner.Text())
		collected.WriteByte('\n')
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		payload, ok := strings.CutPrefix(line, "data:")
		if !ok {
			reply.Problems = append(reply.Problems, "unexpected SSE line: "+clip(line, 120))
			continue
		}
		payload = strings.TrimSpace(payload)
		if payload == "[DONE]" {
			reply.Done = true
			continue
		}
		var chunk struct {
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Delta        struct {
					Content json.RawMessage `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			reply.Problems = append(reply.Problems, "SSE chunk is not JSON: "+clip(payload, 120))
			continue
		}
		if chunk.Error != nil {
			reply.Problems = append(reply.Problems, "gateway stream error: "+chunk.Error.Message)
			continue
		}
		for _, choice := range chunk.Choices {
			if choice.FinishReason != "" && choice.FinishReason != "null" {
				reply.Finish = choice.FinishReason
			}
			if text, ok := decodeContent(choice.Delta.Content); ok {
				reply.Content += text
			} else if len(choice.Delta.Content) > 0 && string(choice.Delta.Content) != "null" {
				reply.Problems = append(reply.Problems, "SSE content is neither text nor null")
			}
		}
	}
	reply.Raw = []byte(collected.String())
	if err := scanner.Err(); err != nil {
		return reply, fmt.Errorf("cannot read gateway stream: %w", err)
	}
	return reply, nil
}

func (c *client) report(ctx context.Context, id string) (requestReport, error) {
	if !validRequestID(id) {
		return requestReport{}, fmt.Errorf("gateway returned invalid %s header", requestIDHeader)
	}
	for {
		data, headers, err := c.request(ctx, http.MethodGet, reportPath+id, nil, "application/json")
		c.reportRaw, c.reportHeaders = data, headers
		if err != nil {
			return requestReport{}, err
		}
		var report requestReport
		if err := json.Unmarshal(data, &report); err != nil {
			return report, fmt.Errorf("request report is not JSON: %w", err)
		}
		if report.Schema != reportSchema {
			return report, fmt.Errorf("request report schema %q, want %q", report.Schema, reportSchema)
		}
		if c.instance != "" && (report.InstanceID != c.instance || report.InventoryFingerprint != c.inventory || len(headers.Values(gateway.InstanceHeader)) != 1 || headers.Get(gateway.InstanceHeader) != c.instance) {
			return report, fmt.Errorf("request report instance or inventory mismatch")
		}
		if report.State != "active" {
			return report, nil
		}
		// The proxy can flush its last response byte before its completed ledger
		// entry is published. Only metadata polling is repeated, never inference.
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return report, fmt.Errorf("completed request report unavailable: %w", ctx.Err())
		case <-timer.C:
		}
	}
}

func clip(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "…"
}

func hexIdentity(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func validRequestID(id string) bool {
	return len(id) == 50 && id[0] == 'r' && id[33] == '-' && gateway.ValidInstanceID(id[1:33]) && hexIdentity(id[34:], 16) && id[34:] != strings.Repeat("0", 16)
}
