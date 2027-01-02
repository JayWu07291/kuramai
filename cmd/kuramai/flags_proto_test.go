package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/cliproto"
)

func TestAFlagValueThatLooksLikeTheJSONFlagKeepsTheOutputMode(t *testing.T) {
	t.Parallel()
	add := func(name string) []string {
		return []string{"subcategory", "add", "--env", "test", "--category", "food", "--name", name, "--icon", "utensils", "--swatch", "1"}
	}
	t.Run("值是 --json=false 時仍輸出 JSON", func(t *testing.T) {
		h := newHarness(t)
		code, out, errOut := h.run(append([]string{"--json"}, add("--json=false")...)...)
		env := mustEnvelope(t, code, out, errOut)
		var data cliproto.SubcategoryAddResult
		if err := json.Unmarshal(env.Data, &data); err != nil || code != 0 || data.Subcategory.Name != "--json=false" {
			t.Fatalf("= %d %s（%v）", code, out, err)
		}
		if got := h.subcategoriesNamed(t, "--json=false"); len(got) != 1 {
			t.Errorf("帳本裡的子類別 = %+v", got)
		}
	})
	t.Run("值是 --json 時仍輸出文字", func(t *testing.T) {
		h := newHarness(t)
		code, out, errOut := h.run(add("--json")...)
		if code != 0 || errOut != "" || !strings.HasPrefix(out, "已新增子類別 --json（") {
			t.Errorf("= %d %q %q", code, out, errOut)
		}
	})
	t.Run("解析失敗時不誤認旗標的值", func(t *testing.T) {
		h := newHarness(t)
		for _, args := range [][]string{
			append([]string{"--json"}, append(add("便當"), "--swatch", "x", "--name", "--json=false")...),
			append([]string{"--json"}, append(add("--json=false"), "--bad")...),
			append([]string{"--json"}, append(add("--json=false"), "多餘")...),
			{"--json", "nope", "--name", "--json=false"},
		} {
			code, out, errOut := h.run(args...)
			if env := mustEnvelope(t, code, out, errOut); code != 2 || env.Error.Code != cliproto.CodeUsage {
				t.Errorf("run(%v) = %d %s", args, code, out)
			}
		}
		for _, args := range [][]string{
			append(add("--json"), "--bad"),
			append(add("便當"), "--bad", "x", "--name", "--json"),
			append(add("便當"), "--", "--json"),
		} {
			if code, out, errOut := h.run(args...); code != 2 || out != "" || !strings.Contains(errOut, "✗") {
				t.Errorf("run(%v) = %d %q %q，要文字模式", args, code, out, errOut)
			}
		}
	})
	t.Run("真正的 --json=false 使用文字模式", func(t *testing.T) {
		h := newHarness(t)
		for _, args := range [][]string{
			append([]string{"--json"}, append(add("甲"), "--json=false")...),
			append(add("乙"), "--json=false"),
			append([]string{"--json=false"}, add("丙")...),
		} {
			if code, out, errOut := h.run(args...); code != 0 || errOut != "" || !strings.HasPrefix(out, "已新增子類別 ") {
				t.Errorf("run(%v) = %d %q %q", args, code, out, errOut)
			}
		}
	})
}

func TestFlagParseErrorsAreInTraditionalChinese(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"version", "--bad", "--json"}, "不認得的旗標：--bad"},
		{[]string{"version", "--json", "---bad"}, "旗標格式錯誤：---bad"},
		{[]string{"tx", "list", "--json", "--month"}, "旗標 --month 缺少值"},
		{[]string{"tx", "list", "--json", "--limit", "x"}, `旗標 --limit 的值 "x" 無效：格式不正確`},
		{[]string{"tx", "list", "--json", "--limit", "99999999999999999999"}, `旗標 --limit 的值 "99999999999999999999" 無效：超出範圍`},
		{[]string{"tx", "list", "--json", "--sync=maybe"}, `旗標 --sync 必須是布林值，收到 "maybe"`},
		{[]string{"tx", "list", "--json=maybe"}, `旗標 --json 必須是布林值，收到 "maybe"`},
		{[]string{"--json=maybe", "tx", "list"}, `--json 必須是布林值，收到 "maybe"`},
		{[]string{"tx", "list", "--json", "--env", "staging"}, `旗標 --env 的值 "staging" 無效：--env 必須是 prod 或 test，收到 "staging"`},
		{[]string{"subcategory", "add", "--json", "--expected-version", "-1"}, `旗標 --expected-version 的值 "-1" 無效：必須是 0 以上的整數`},
	} {
		code, out, errOut := h.run(tc.args...)
		env := mustEnvelope(t, code, out, errOut)
		if code != 2 || env.Error.Code != cliproto.CodeUsage || env.Error.Message != tc.want {
			t.Errorf("run(%v) = %d %q，要 %q", tc.args, code, env.Error.Message, tc.want)
		}
	}
	code, out, errOut := h.run("version", "--bad")
	if code != 2 || out != "" || !strings.Contains(errOut, "✗ 不認得的旗標：--bad") {
		t.Errorf("文字模式 = %d %q %q", code, out, errOut)
	}
}

func TestFlagDiagnosticsComeBeforeTheUsageInTextMode(t *testing.T) {
	t.Parallel()
	const usage = "Usage of kuramai sync:\n"
	h := newHarness(t)
	code, out, errOut := h.run("sync", "--env", "test", "--bad")
	if code != 2 || out != "" || !strings.HasPrefix(errOut, "flag provided but not defined: -bad\n"+usage) ||
		!strings.HasSuffix(errOut, "✗ 不認得的旗標：--bad\n") || strings.Count(errOut, usage) != 1 {
		t.Errorf("文字模式 = %d %q %q", code, out, errOut)
	}
	code, out, errOut = h.run("sync", "--env", "test", "--bad", "--json")
	if env := mustEnvelope(t, code, out, errOut); code != 2 || env.Error.Code != cliproto.CodeUsage || env.Error.Message != "不認得的旗標：--bad" {
		t.Errorf("JSON 模式 = %d %s", code, out)
	}
	for _, help := range []string{"-h", "--help"} {
		code, out, text := h.run("sync", "--env", "test", help)
		if code != 0 || out != "" || !strings.HasPrefix(text, usage) || strings.Count(text, usage) != 1 || strings.Contains(text, "✗") {
			t.Errorf("%s 文字模式 = %d %q %q", help, code, out, text)
		}
		code, out, errOut := h.run("sync", "--env", "test", "--json", help)
		env := mustEnvelope(t, code, out, errOut)
		var data cliproto.HelpResult
		if err := json.Unmarshal(env.Data, &data); err != nil || code != 0 || data.Help != text {
			t.Errorf("%s JSON 模式 = %d %s（%v）", help, code, out, err)
		}
	}
}
