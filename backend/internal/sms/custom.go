package sms

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// customSender posts a plain JSON envelope to the configured endpoint. This is
// the generic gateway contract: any vendor (or in-house relay) that accepts
// this one object can be wired in without touching platform code.
//
//	POST <endpoint>
//	{
//	  "phone":      "13800138000",
//	  "signName":   "签名",
//	  "templateId": "服务商模板 ID（可空）",
//	  "content":    "渲染后的完整短信文本",
//	  "params":     {"code": "123456", "expire_minutes": "10"}
//	}
//
// Any 2xx response counts as accepted. A body of {"success": false, ...} or a
// non-2xx status is reported as a send failure with the provider message.
type customSender struct {
	gateway Gateway
	client  *http.Client
}

type customPayload struct {
	Phone      string            `json:"phone"`
	SignName   string            `json:"signName,omitempty"`
	TemplateID string            `json:"templateId,omitempty"`
	Content    string            `json:"content"`
	Params     map[string]string `json:"params,omitempty"`
}

type customResponse struct {
	Success bool   `json:"success"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

const customDefaultTimeout = 10 * time.Second

func (s *customSender) Send(ctx context.Context, msg Message) error {
	endpoint := strings.TrimSpace(s.gateway.Endpoint)
	if endpoint == "" {
		return &ErrSendFailed{Provider: "custom", Detail: "gateway endpoint is empty"}
	}
	signName := msg.SignName
	if signName == "" {
		signName = s.gateway.SignName
	}
	templateID := msg.TemplateID
	if templateID == "" {
		templateID = s.gateway.TemplateID
	}
	body, err := json.Marshal(customPayload{
		Phone: msg.Phone, SignName: signName, TemplateID: templateID,
		Content: msg.Content, Params: msg.Params,
	})
	if err != nil {
		return err
	}
	timeout, cancel := context.WithTimeout(ctx, customDefaultTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(timeout, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return err
	}
	var payload customResponse
	if json.Unmarshal(raw, &payload) == nil && !payload.Success {
		detail := payload.Message
		if detail == "" {
			detail = payload.Code
		}
		return &ErrSendFailed{Provider: "custom", Detail: detail}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &ErrSendFailed{Provider: "custom", Detail: fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))}
	}
	return nil
}
