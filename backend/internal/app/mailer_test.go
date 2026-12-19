package app

import (
	"strings"
	"testing"
)

func TestMailLogContentMasksInviteToken(t *testing.T) {
	body := "您好，probe b 邀请您加入「test7」。\n\n" +
		"请打开以下链接接受邀请（仅可使用一次）：\n" +
		"http://localhost:5279/auth/invite/ada7fbf4e541044ba53bb49ec1b4a6711809b0d60a68fc4f19ba3a1ddd0fd15d\n\n" +
		"链接有效期至：2026-12-18 14:34"

	preview := mailLogContent(body)

	if strings.Contains(preview, "ada7fbf4e541044ba53bb49ec1b4a6711809b0d60a68fc4f19ba3a1ddd0fd15d") {
		t.Fatalf("invite token leaked into mail log preview: %s", preview)
	}
	if !strings.Contains(preview, "/auth/invite/****") {
		t.Fatalf("masked invite link missing: %s", preview)
	}
	if !strings.Contains(preview, "test7") || !strings.Contains(preview, "probe b") {
		t.Fatalf("audit context lost: %s", preview)
	}
	if strings.Contains(preview, "\n") {
		t.Fatalf("preview is not one line: %q", preview)
	}
}

func TestMailLogContentDropsHTMLAttributeTokensAndKeepsOtherText(t *testing.T) {
	body := `<p>邀请加入 test7</p><a href="http://localhost:5279/auth/invite/secret-token-123">接受邀请</a>`

	preview := mailLogContent(body)

	if strings.Contains(preview, "secret-token-123") {
		t.Fatalf("token leaked: %s", preview)
	}
	if !strings.Contains(preview, "邀请加入 test7") || !strings.Contains(preview, "接受邀请") {
		t.Fatalf("unexpected preview: %s", preview)
	}
}
