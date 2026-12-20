package sms

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// tencentSender speaks the Tencent Cloud API 3.0 protocol for
// sms.tencentcloudapi.com, action SendSms, signed with TC3-HMAC-SHA256.
type tencentSender struct {
	gateway Gateway
	client  *http.Client
}

type tencentResponse struct {
	Response struct {
		Error *struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		} `json:"Error"`
		RequestId string `json:"RequestId"`
	} `json:"Response"`
}

const (
	tencentDefaultEndpoint = "https://sms.tencentcloudapi.com"
	tencentDefaultRegion   = "ap-guangzhou"
	tencentService         = "sms"
	tencentAPIVersion      = "2021-01-11"
)

func (s *tencentSender) Send(ctx context.Context, msg Message) error {
	if s.gateway.AccessKey == "" || s.gateway.SecretKey == "" {
		return ErrUnconfigured
	}
	if s.gateway.AppID == "" {
		return &ErrSendFailed{Provider: "tencent", Detail: "missing SmsSdkAppId (app_id)"}
	}
	templateID := msg.TemplateID
	if templateID == "" {
		templateID = s.gateway.TemplateID
	}
	if templateID == "" {
		return &ErrSendFailed{Provider: "tencent", Detail: "no provider template id configured"}
	}
	signName := msg.SignName
	if signName == "" {
		signName = s.gateway.SignName
	}
	// Tencent expects E.164 phone numbers; a bare mainland number gains +86.
	phone := normalizeTencentPhone(msg.Phone)

	var paramSet []string
	if len(msg.ParamOrder) > 0 {
		// Positional template: ${1}, ${2}, … follow the caller's declared order.
		paramSet = make([]string, 0, len(msg.ParamOrder))
		for _, name := range msg.ParamOrder {
			paramSet = append(paramSet, msg.Params[name])
		}
	} else {
		paramSet = orderedParams(msg.Params)
	}
	payload := map[string]any{
		"PhoneNumberSet":   []string{phone},
		"SmsSdkAppId":      s.gateway.AppID,
		"SignName":         signName,
		"TemplateId":       templateID,
		"TemplateParamSet": paramSet,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	endpoint := s.gateway.Endpoint
	if endpoint == "" {
		endpoint = tencentDefaultEndpoint
	}
	region := s.gateway.Region
	if region == "" {
		region = tencentDefaultRegion
	}

	now := timeNowForSigning()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	host := req.URL.Host
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("X-TC-Action", "SendSms")
	req.Header.Set("X-TC-Version", tencentAPIVersion)
	req.Header.Set("X-TC-Region", region)
	req.Header.Set("X-TC-Timestamp", fmt.Sprintf("%d", now.Unix()))
	req.Header.Set("X-TC-Language", "zh-CN")
	req.Header.Set("Authorization", tc3Authorization(s.gateway.AccessKey, s.gateway.SecretKey, host, region, string(body), now))

	return decodeTencentResponse(s.client.Do(req))
}

// orderedParams flattens a ${n}-keyed map into a dense ordered slice in
// ascending n; plain maps are emitted sorted for determinism.
func orderedParams(params map[string]string) []string {
	if params == nil {
		return nil
	}
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, params[key])
	}
	return out
}

// normalizeTencentPhone accepts an 11-digit mainland number (prefixes +86) and
// passes through values that already carry a country code.
func normalizeTencentPhone(phone string) string {
	phone = strings.TrimSpace(phone)
	if strings.HasPrefix(phone, "+") {
		return phone
	}
	if len(phone) == 11 && strings.HasPrefix(phone, "1") {
		return "+86" + phone
	}
	return phone
}

// tc3Authorization builds the TC3-HMAC-SHA256 Authorization header per the
// Tencent Cloud signature spec: canonical request → string to sign → derived
// key chain (date → service → tc3_request).
func tc3Authorization(secretID, secretKey, host, region, body string, now time.Time) string {
	hashedBody := sha256Hex([]byte(body))
	date := now.UTC().Format("2006-01-02")

	canonicalRequest := strings.Join([]string{
		http.MethodPost,
		"/",
		"",
		"content-type:application/json; charset=utf-8\n" + "host:" + host + "\n",
		"content-type;host",
		hashedBody,
	}, "\n")
	scope := date + "/" + tencentService + "/tc3_request"
	stringToSign := strings.Join([]string{
		"TC3-HMAC-SHA256",
		fmt.Sprintf("%d", now.Unix()),
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte(date), []byte(secretKey))
	kService := hmacSHA256([]byte(tencentService), kDate)
	kSigning := hmacSHA256([]byte("tc3_request"), kService)
	signature := hex.EncodeToString(hmacSHA256([]byte(stringToSign), kSigning))

	return fmt.Sprintf(
		"TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=content-type;host, Signature=%s",
		secretID, scope, signature,
	)
}

func hmacSHA256(data, key []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func decodeTencentResponse(resp *http.Response, err error) error {
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return err
	}
	var payload tencentResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return &ErrSendFailed{Provider: "tencent", Detail: fmt.Sprintf("HTTP %d: unexpected body", resp.StatusCode)}
	}
	if payload.Response.Error != nil {
		return &ErrSendFailed{
			Provider: "tencent",
			Detail:   payload.Response.Error.Code + ": " + payload.Response.Error.Message,
		}
	}
	return nil
}
