package main

import "testing"

func TestJudgeReplyLanguage(t *testing.T) {
	en := "This is a long English response explaining how the pure Go toolchain replaces the previous Node scripts across the repository without any Chinese characters at all."
	zh := "已完成純 Go 工具鏈改寫，並驗證 `go run ./cmd/check` 與所有測試通過。細節見 https://example.com/very/long/english/url/path/that/should/be/ignored。"
	codeHeavy := "已完成改動。\n```go\nfunc LongEnglishFunctionNameWithLotsOfIdentifiers() string { return \"hello world from go standard library\" }\n```\n"

	if !judge(en, false).Block {
		t.Error("mostly English reply should block")
	}
	if judge(en, true).Block {
		t.Error("stop_hook_active should not block")
	}
	if judge(zh, false).Block {
		t.Error("Traditional Chinese reply should not block")
	}
	if judge(codeHeavy, false).Block {
		t.Error("code-heavy Traditional Chinese reply should not block")
	}
	if judge("short ok", false).Block {
		t.Error("short reply should not block")
	}
	if out := claudeHook(`{"stop_hook_active":false,"last_assistant_message":"` + en + `"}`); out == nil || out.Decision != "block" {
		t.Fatalf("claudeHook want block, got %+v", out)
	}
	if out := claudeHook(`bad-json`); out != nil {
		t.Fatalf("claudeHook bad json want nil, got %+v", out)
	}
}
