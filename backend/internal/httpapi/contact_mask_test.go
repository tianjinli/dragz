package httpapi

import "testing"

func TestMaskVerifyCodeInText(t *testing.T) {
	body := "请输入以下验证码来验证你的邮箱。\n\n验证码\n645200\n\n该验证码 10 分钟内有效。"
	got := maskVerifyCodeInText(body, "645200")
	want := "请输入以下验证码来验证你的邮箱。\n\n验证码\n******\n\n该验证码 10 分钟内有效。"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if maskVerifyCodeInText(body, "") != body {
		t.Fatal("empty code must leave the body unchanged")
	}
}
