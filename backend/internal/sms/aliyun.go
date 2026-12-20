package sms

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// aliyunSender speaks the Dysmsapi RPC protocol: a signed GET against
// https://dysmsapi.aliyuncs.com with Action=SendSms. The signature follows the
// Aliyun "RPC style" recipe (HMAC-SHA1 over a sorted, percent-encoded query).
type aliyunSender struct {
	gateway Gateway
	client  *http.Client
}

type aliyunResponse struct {
	Code    string `json:"Code"`
	Message string `json:"Message"`
}

const aliyunDefaultEndpoint = "https://dysmsapi.aliyuncs.com"

func (s *aliyunSender) Send(ctx context.Context, msg Message) error {
	if s.gateway.AccessKey == "" || s.gateway.SecretKey == "" {
		return ErrUnconfigured
	}
	templateID := msg.TemplateID
	if templateID == "" {
		templateID = s.gateway.TemplateID
	}
	if templateID == "" {
		return &ErrSendFailed{Provider: "aliyun", Detail: "no provider template id configured"}
	}
	signName := msg.SignName
	if signName == "" {
		signName = s.gateway.SignName
	}
	params, err := json.Marshal(msg.Params)
	if err != nil {
		return err
	}
	endpoint := s.gateway.Endpoint
	if endpoint == "" {
		endpoint = aliyunDefaultEndpoint
	}
	query := url.Values{}
	query.Set("Action", "SendSms")
	query.Set("Version", "2017-05-25")
	query.Set("Format", "JSON")
	query.Set("AccessKeyId", s.gateway.AccessKey)
	query.Set("SignatureMethod", "HMAC-SHA1")
	query.Set("SignatureVersion", "1.0")
	query.Set("SignatureNonce", fmt.Sprintf("%d", timeNowUnixNano()))
	query.Set("Timestamp", timeNowUTCFormat())
	query.Set("PhoneNumbers", msg.Phone)
	query.Set("SignName", signName)
	query.Set("TemplateCode", templateID)
	query.Set("TemplateParam", string(params))
	if s.gateway.Region != "" {
		query.Set("RegionId", s.gateway.Region)
	}
	signature, err := rpcSign("GET", s.gateway.SecretKey+"&", query)
	if err != nil {
		return err
	}
	query.Set("Signature", signature)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	return decodeAliyunResponse(s.client.Do(req))
}

// rpcSign computes the Aliyun RPC-style signature: sort parameters, build a
// canonical query string with RFC3986 percent-encoding, sign
// "GET&%2F&<encoded query>" with HMAC-SHA1.
func rpcSign(method, key string, query url.Values) (string, error) {
	names := make([]string, 0, len(query))
	for name := range query {
		names = append(names, name)
	}
	sort.Strings(names)
	var canonical strings.Builder
	for i, name := range names {
		if i > 0 {
			canonical.WriteString("&")
		}
		canonical.WriteString(percentEncode(name))
		canonical.WriteString("=")
		canonical.WriteString(percentEncode(query.Get(name)))
	}
	stringToSign := method + "&" + percentEncode("/") + "&" + percentEncode(canonical.String())
	mac := hmac.New(sha1.New, []byte(key))
	mac.Write([]byte(stringToSign))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// percentEncode applies the RFC3986 rules Aliyun expects: unreserved characters
// stay literal, everything else becomes uppercase hex, and "+"-space is
// rendered as "%20".
func percentEncode(value string) string {
	encoded := url.QueryEscape(value)
	return strings.ReplaceAll(encoded, "+", "%20")
}

func decodeAliyunResponse(resp *http.Response, err error) error {
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return err
	}
	var payload aliyunResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return &ErrSendFailed{Provider: "aliyun", Detail: fmt.Sprintf("HTTP %d: unexpected body", resp.StatusCode)}
	}
	if payload.Code != "OK" {
		return &ErrSendFailed{Provider: "aliyun", Detail: payload.Code + ": " + payload.Message}
	}
	return nil
}
