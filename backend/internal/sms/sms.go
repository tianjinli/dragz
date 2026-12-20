// Package sms sends outbound SMS through the configured gateway.
//
// Sender is the narrow boundary every business flow goes through; the three
// provider implementations wrap the vendor HTTP APIs directly with nothing
// beyond the standard library, so the dependency graph and startup cost stay
// flat. Aliyun uses its RPC-style query signature (HMAC-SHA1), Tencent Cloud
// uses the TC3-HMAC-SHA256 signature, and a custom gateway receives a plain
// JSON POST whose contract is documented on customSender.
package sms

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// ErrUnconfigured reports that no enabled default gateway exists, or the
// selected gateway carries no credentials. Callers treat it as "feature
// refuses to send" rather than a server fault.
var ErrUnconfigured = errors.New("sms: gateway not configured")

// ErrSendFailed wraps a provider rejection. The text carries the provider's
// own code/message so operators can look it up in the vendor console.
type ErrSendFailed struct {
	Provider string
	Detail   string
}

func (e *ErrSendFailed) Error() string {
	return fmt.Sprintf("sms: %s rejected the send: %s", e.Provider, e.Detail)
}

// Gateway is the resolved view of one sys_sms_config row with plaintext
// credentials; the caller decrypts them right before building the sender.
type Gateway struct {
	Provider   string // aliyun / tencent / custom
	AccessKey  string
	SecretKey  string
	AppID      string // Tencent SmsSdkAppId; ignored elsewhere
	SignName   string
	TemplateID string // provider-side template id, empty on custom gateways
	Region     string
	// Endpoint overrides the vendor API host; an empty value selects the
	// vendor default. Tests point it at an httptest server.
	Endpoint string
}

// Message is one outbound SMS. Params carries the named template variables;
// ParamOrder projects them onto positional provider placeholders (Tencent ${1}).
type Message struct {
	Phone      string
	SignName   string
	TemplateID string
	Params     map[string]string
	ParamOrder []string
	// Content is the fully rendered message text used by custom gateways.
	Content string
}

// Sender sends one message through its gateway.
type Sender interface {
	Send(ctx context.Context, msg Message) error
}

// New builds the provider sender for g, falling back to the vendor default
// endpoint when g.Endpoint is empty.
func New(g Gateway) (Sender, error) {
	switch g.Provider {
	case "aliyun":
		return &aliyunSender{gateway: g, client: defaultClient()}, nil
	case "tencent":
		return &tencentSender{gateway: g, client: defaultClient()}, nil
	case "custom":
		return &customSender{gateway: g, client: defaultClient()}, nil
	default:
		return nil, fmt.Errorf("%w: unknown provider %q", ErrUnconfigured, g.Provider)
	}
}

// defaultClient keeps timeouts tight: SMS is a blocking step in verification
// flows, and a hung vendor must not hold a request open.
func defaultClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Second}
}
