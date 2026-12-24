package main

import (
	"errors"
	"io/fs"
	"reflect"
	"testing"
)

func texts(t *testing.T, body string) []string {
	t.Helper()
	vs, err := violations("a_test.go", []byte("package main\n\nfunc TestX(t *testing.T) {\n"+body+"\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, v := range vs {
		out = append(out, v.Text)
	}
	return out
}

func wantTexts(t *testing.T, body string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if got := texts(t, body); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func wantFileTexts(t *testing.T, src string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	vs, err := violations("a_test.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, v := range vs {
		got = append(got, v.Text)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAnIfConditionReadingTheStateIsAViolation(t *testing.T) {
	wantTexts(t, `if !a.state.CategoriesOpen { t.Fatal("沒有打開") }`, "!a.state.CategoriesOpen")
}

func TestAFailureMessageShowingTheStateIsAViolation(t *testing.T) {
	wantTexts(t, `if bad { t.Errorf("表單 %+v", a.state.AccountForm) }`, `t.Errorf("表單 %+v", a.state.AccountForm)`)
}

func TestTheFailureMessageOfAViolatingIfIsNotCountedAgain(t *testing.T) {
	wantTexts(t, `if a.state.X != 1 { t.Errorf("%d", a.state.X) }`, "a.state.X != 1")
}

func TestOnlyTheAppsStateAndTheTestsFailuresCount(t *testing.T) {
	wantTexts(t, "if b.state.X { r.Errorf(\"%v\", a.state.X) }")
}

func TestAValueTakenFromTheStateInTheIfIsAViolation(t *testing.T) {
	wantTexts(t, `if f := a.state.OpeningForm; f == nil { t.Fatal("沒有表單") }`, "if f := a.state.OpeningForm; f == nil")
}

func TestAValueTakenFromTheStateEarlierIsAViolation(t *testing.T) {
	wantTexts(t, "f := a.state.CashCount\ng := f.Change\nif g.State != 1 { t.Fatal(\"x\") }", "g.State != 1")
}

func TestANewVariableWithTheSameNameIsFine(t *testing.T) {
	wantTexts(t, "_, ok := a.state.EntrySave()\n_ = ok\nif r, ok := tt.Find(\"失敗\"); !ok || r.H == 0 { t.Errorf(\"%v\", r) }")
}

func TestSettingUpTheStartStateIsFine(t *testing.T) {
	wantTexts(t, "a.state.Open(1)\na.state.Accounts.Loaded = true\na.state.OpeningForm.Press(\"3\")")
}

func TestCheckingWhatTheViewDrawsIsFine(t *testing.T) {
	wantTexts(t, `if got := tt.Find("儲存"); got == nil { t.Fatalf("沒有 %s", "儲存") }`)
}

func TestAFieldNamedLikeAStateValueIsFine(t *testing.T) {
	wantTexts(t, "f := a.state.Entry\n_ = f\nif x.f != 1 || (S{f: 1}).ok { t.Fatal(\"x\") }")
}

func TestEachViolationHasItsLine(t *testing.T) {
	vs, err := violations("a_test.go", []byte("package main\n\nfunc f() {\n\tif a.state.X {\n\t}\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 1 || vs[0].Line != 4 {
		t.Errorf("got %+v", vs)
	}
}

func scanned(t *testing.T, files map[string]string) map[string][]violation {
	t.Helper()
	paths := []string{}
	for p := range files {
		paths = append(paths, p)
	}
	found, err := scan(paths, func(p string) ([]byte, error) {
		src, ok := files[p]
		if !ok {
			return nil, fs.ErrNotExist
		}
		return []byte("package main\n\nfunc f() {\n" + src + "\n}\n"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

var before = map[string]string{
	"a_test.go": "if a.state.X { }\nif a.state.Y { }",
	"b_test.go": "if a.state.Z { }",
}

func TestBaselineViolationsPassWhereverTheyMove(t *testing.T) {
	added, removed := compare(baselineFrom(scanned(t, before)), scanned(t, map[string]string{
		"a_test.go": "x := 1\n_ = x\nif a.state.Y { }\n\nif a.state.X { }",
		"b_test.go": "if a.state.Z { }",
	}))
	if len(added) != 0 || len(removed) != 0 {
		t.Errorf("added %v, removed %v", added, removed)
	}
}

func TestANewViolationFailsEvenWhenAnOldOneGoes(t *testing.T) {
	added, _ := compare(baselineFrom(scanned(t, before)), scanned(t, map[string]string{
		"a_test.go": "if a.state.X { }\nif a.state.New { }",
		"b_test.go": "if a.state.Z { }",
		"c_test.go": "if a.state.Z { }",
	}))
	if len(added["a_test.go"]) != 1 || added["a_test.go"][0].Text != "a.state.New" || len(added["c_test.go"]) != 1 {
		t.Errorf("added %v", added)
	}
}

func TestFewerViolationsAskToLowerTheBaseline(t *testing.T) {
	_, removed := compare(baselineFrom(scanned(t, before)), scanned(t, map[string]string{"a_test.go": "if a.state.X { }"}))
	if !reflect.DeepEqual(removed, map[string]int{"a_test.go": 1, "b_test.go": 1}) {
		t.Errorf("removed %v", removed)
	}
}

func TestUpdatingOnlyRemovesFromTheBaseline(t *testing.T) {
	next := lowered(baselineFrom(scanned(t, before)), scanned(t, map[string]string{
		"a_test.go": "if a.state.X { }\nif a.state.New { }",
		"c_test.go": "if a.state.Z { }",
	}))
	if want := baselineFrom(scanned(t, map[string]string{"a_test.go": "if a.state.X { }"})); !reflect.DeepEqual(next, want) {
		t.Errorf("got %v, want %v", next, want)
	}
}

func TestTheSameViolationTwiceIsCountedTwice(t *testing.T) {
	twice := baselineFrom(scanned(t, map[string]string{"a_test.go": "if a.state.X { }\nif a.state.X { }"}))
	added, _ := compare(twice, scanned(t, map[string]string{"a_test.go": "if a.state.X { }\nif a.state.X { }\nif a.state.X { }"}))
	if len(added["a_test.go"]) != 1 {
		t.Errorf("added %v", added)
	}
}

func TestAMissingFileStopsTheScan(t *testing.T) {
	_, err := scan([]string{"gone_test.go"}, func(string) ([]byte, error) { return nil, fs.ErrNotExist })
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got %v", err)
	}
}

func TestTheBaselineHasOneLinePerFile(t *testing.T) {
	if got := formatBaseline(baseline{"b_test.go": {"z"}, "a_test.go": {"x", "y"}}); got != "{\n  \"a_test.go\": [\"x\",\"y\"],\n  \"b_test.go\": [\"z\"]\n}\n" {
		t.Errorf("got %q", got)
	}
	if got := formatBaseline(baseline{}); got != "{}\n" {
		t.Errorf("got %q", got)
	}
}

func TestLocalScreenNewInIfConditionIsAViolation(t *testing.T) {
	wantTexts(t, "st := screen.New(true, today, prefs, themes)\nif st.HomeState.Home.Peek().Month != \"2026-11\" { t.Fatal(\"錯月\") }", `st.HomeState.Home.Peek().Month != "2026-11"`)
}

func TestAppliedLocalScreenNewPointerIsAViolation(t *testing.T) {
	wantTexts(t, "st := screen.New(true, today, prefs, themes)\nr.apply(&st)\nif st.HomeState.Home.Peek().Month != \"2026-11\" { t.Fatal(\"錯月\") }", `st.HomeState.Home.Peek().Month != "2026-11"`)
	wantTexts(t, "st := screen.New(true, today, prefs, themes)\np := &st\nr.apply(p)\nt.Fatalf(\"got %v\", p.HomeState.Home.Peek())", `t.Fatalf("got %v", p.HomeState.Home.Peek())`)
}

func TestInlineScreenNewIsAViolation(t *testing.T) {
	wantTexts(t, "if screen.New(true, today, prefs, themes).Tab.Peek() != 0 { t.Fatal(\"錯分頁\") }", "screen.New(true, today, prefs, themes).Tab.Peek() != 0")
}

func TestAliasedScreenImportNewIsAViolation(t *testing.T) {
	wantFileTexts(t, `package main

import (
	"testing"

	sc "github.com/JayWu07291/kuramai/screen"
)

func TestX(t *testing.T) {
	st := sc.New(true, today, prefs, themes)
	if st.HomeState.Home.Peek().Month != "2026-11" {
		t.Fatal("錯月")
	}
}
`, `st.HomeState.Home.Peek().Month != "2026-11"`)
}

func TestScreenAppParameterIsAViolation(t *testing.T) {
	wantFileTexts(t, `package main

import "testing"

func helperPtr(t *testing.T, st *screen.App) {
	t.Errorf("got %v", st.EntryState.Entry.Peek())
}

func helperVal(t *testing.T, st screen.App) {
	if st.Tab.Peek() != 0 {
		t.Fatal("錯分頁")
	}
}
`, `t.Errorf("got %v", st.EntryState.Entry.Peek())`, `st.Tab.Peek() != 0`)
}

func TestVarDeclaredScreenAppIsAViolation(t *testing.T) {
	wantTexts(t, "var st screen.App\nr.apply(&st)\nif st.HomeState.Home.Peek().Month != \"\" { t.Fatal(\"x\") }", `st.HomeState.Home.Peek().Month != ""`)
	wantTexts(t, "var st *screen.App\nt.Fatalf(\"%v\", st.HomeState.Home.Peek())", `t.Fatalf("%v", st.HomeState.Home.Peek())`)
}

func TestPackageVarScreenAppIsAViolation(t *testing.T) {
	wantFileTexts(t, `package main

import "testing"

var sharedState screen.App

func TestX(t *testing.T) {
	if sharedState.Tab.Peek() != 0 {
		t.Fatal("x")
	}
}
`, `sharedState.Tab.Peek() != 0`)
}

func TestStructFieldTypedScreenAppIsAViolation(t *testing.T) {
	wantFileTexts(t, `package main

import "testing"

type harness struct {
	st *screen.App
}

func TestX(t *testing.T) {
	var h harness
	if h.st.HomeState.Home.Peek().Month != "" {
		t.Fatal("x")
	}
}
`, `h.st.HomeState.Home.Peek().Month != ""`)
}

func TestScreenAppLiteralAndNewAreViolations(t *testing.T) {
	wantTexts(t, "st := &screen.App{}\nif st.Tab.Peek() != 0 { t.Fatal(\"x\") }", `st.Tab.Peek() != 0`)
	wantTexts(t, "st := new(screen.App)\nif st.Tab.Peek() != 0 { t.Fatal(\"x\") }", `st.Tab.Peek() != 0`)
}

func TestHelperReturningScreenAppIsAViolation(t *testing.T) {
	wantFileTexts(t, `package main

import "testing"

func makeState() screen.App {
	return screen.New(true, today, prefs, themes)
}

func TestX(t *testing.T) {
	st := makeState()
	if st.Tab.Peek() != 0 {
		t.Fatal("x")
	}
}
`, `st.Tab.Peek() != 0`)
}

func TestClosureParameterScreenAppIsAViolation(t *testing.T) {
	wantTexts(t, "check := func(st *screen.App) {\n\tif st.Tab.Peek() != 0 { t.Fatal(\"x\") }\n}\n_ = check", `st.Tab.Peek() != 0`)
}

func TestRangeOverStateValueIsAViolation(t *testing.T) {
	wantTexts(t, "st := screen.New(true, today, prefs, themes)\nfor _, d := range st.HomeState.Home.Peek().Days {\n\tif d.Date != \"\" { t.Fatal(\"x\") }\n}", `d.Date != ""`)
}

func TestAppTypedParameterStateIsAViolation(t *testing.T) {
	wantFileTexts(t, `package main

import "testing"

func helper(t *testing.T, b *app) {
	if b.state.Tab.Peek() != 0 {
		t.Fatal("x")
	}
	if b.back != nil {
		t.Fatal("ok")
	}
}
`, `b.state.Tab.Peek() != 0`)
}

func TestHelperReturningAppStateIsAViolation(t *testing.T) {
	wantFileTexts(t, `package main

import "testing"

func makeApp(t *testing.T) (*app, *appTester) {
	return &app{state: screen.New(true, today, prefs, themes)}, nil
}

func TestX(t *testing.T) {
	b, tt := makeApp(t)
	if b.state.Tab.Peek() != 0 {
		t.Fatal("x")
	}
	if b.back != nil || tt.Frame() == nil {
		t.Fatal("ok")
	}
}
`, `b.state.Tab.Peek() != 0`)
}

func TestTesterAppStateIsAViolation(t *testing.T) {
	wantTexts(t, "if tt.app.state.HomeState.Month.Peek() != \"2026-11\" { t.Fatal(\"x\") }", `tt.app.state.HomeState.Month.Peek() != "2026-11"`)
}

func TestAppLiteralInitialisingStateDoesNotTaintOtherAppFields(t *testing.T) {
	wantTexts(t, "cur := &app{state: screen.New(true, today, prefs, themes), back: b}\nif cur.back != nil { t.Fatal(\"ok\") }\nif cur.state.Tab.Peek() != 0 { t.Fatal(\"bad\") }", `cur.state.Tab.Peek() != 0`)
}

func TestMultiReturnHelperOnlyTaintsStateResult(t *testing.T) {
	wantFileTexts(t, `package main

import "testing"

func makeState() (screen.App, error) {
	return screen.New(true, today, prefs, themes), nil
}

func TestX(t *testing.T) {
	st, err := makeState()
	if err != nil {
		t.Fatal(err)
	}
	if st.Tab.Peek() != 0 {
		t.Fatal("bad")
	}
}
`, `st.Tab.Peek() != 0`)
}

func TestNonStateScreenValuesAndAppFieldsAreFine(t *testing.T) {
	wantTexts(t, `prefs := screen.Preferences{DefaultCurrency: "TWD"}
a := offlineApp(t, prefs)
_ = a.back
_ = a.bg
if a.back == nil || a.bg == nil || prefs.DefaultCurrency != "TWD" {
	t.Fatalf("%v %v", a.back, tt.Frame())
}
wantTexts(t, tt, "儲存")`)
}

func wantMultiFileTexts(t *testing.T, files []sourceFile, want map[string][]string) {
	t.Helper()
	found, err := violationsInFiles(files)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for f, vs := range found {
		for _, v := range vs {
			got[f] = append(got[f], v.Text)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCrossFileHelperReturningScreenAppIsAViolation(t *testing.T) {
	wantMultiFileTexts(t, []sourceFile{
		{
			path: "fixtures_test.go",
			src: []byte(`package main

import sc "github.com/JayWu07291/kuramai/screen"

func makeState() sc.App {
	return sc.New(true, today, prefs, themes)
}
`),
		},
		{
			path: "other_test.go",
			src: []byte(`package main

import "testing"

func TestX(t *testing.T) {
	st := makeState()
	if st.Tab.Peek() != 0 {
		t.Fatal("x")
	}
}
`),
		},
	}, map[string][]string{
		"other_test.go": {"st.Tab.Peek() != 0"},
	})
}

func TestPackageVarDeclaredBeforeTypedVarIsAViolation(t *testing.T) {
	wantFileTexts(t, `package main

import "testing"

var alias2 = alias1
var alias1 = shared
var shared screen.App

func TestX(t *testing.T) {
	if alias2.Tab.Peek() != 0 {
		t.Fatal("x")
	}
}
`, `alias2.Tab.Peek() != 0`)
}

func TestTypeAliasesForScreenAppAreViolations(t *testing.T) {
	wantFileTexts(t, `package main

import "testing"

type State = screen.App
type StatePtr = *screen.App
type AppPtr = *app
type CyclicA = CyclicB
type CyclicB = CyclicA

type stateBox struct {
	st StatePtr
}

func makeAliasedState() State {
	return screen.New(true, today, prefs, themes)
}

func useAlias(t *testing.T, s State, ap AppPtr, c CyclicA) {
	_ = c
	if s.Tab.Peek() != 0 {
		t.Fatal("param")
	}
	if ap.back != nil {
		t.Fatal("ok")
	}
	if ap.state.Tab.Peek() != 0 {
		t.Fatal("app alias")
	}
}

func TestX(t *testing.T, raw any) {
	var p StatePtr
	if p.Tab.Peek() != 0 {
		t.Fatal("var")
	}
	var box stateBox
	if box.st.Tab.Peek() != 0 {
		t.Fatal("field")
	}
	st := raw.(State)
	if st.Tab.Peek() != 0 {
		t.Fatal("assert")
	}
	ret := makeAliasedState()
	if ret.Tab.Peek() != 0 {
		t.Fatal("return")
	}
}
`, `s.Tab.Peek() != 0`, `ap.state.Tab.Peek() != 0`, `p.Tab.Peek() != 0`, `box.st.Tab.Peek() != 0`, `st.Tab.Peek() != 0`, `ret.Tab.Peek() != 0`)
}

func TestMultiReturnHelpersTakingStateArgumentsOnlyTaintKnownPositions(t *testing.T) {
	wantFileTexts(t, `package main

import "testing"

func makeState(orig *screen.App) (screen.App, error) {
	return *orig, nil
}

func makeApp(st screen.App) (*app, *appTester) {
	return &app{state: st}, nil
}

func TestX(t *testing.T, orig *screen.App) {
	st, err := makeState(orig)
	if err != nil {
		t.Fatal(err)
	}
	if st.Tab.Peek() != 0 {
		t.Fatal("bad state")
	}
	a, tt := makeApp(st)
	if tt.Frame() == nil || a.back != nil {
		t.Fatal("ok")
	}
	if a.state.Tab.Peek() != 0 {
		t.Fatal("bad app state")
	}
	b, tt2 := makeApp(st)
	if tt2.Frame() == nil || b.back != nil {
		t.Fatal("ok2")
	}
	if b.state.Tab.Peek() != 0 {
		t.Fatal("bad app2 state")
	}
}
`, `st.Tab.Peek() != 0`, `a.state.Tab.Peek() != 0`, `b.state.Tab.Peek() != 0`)
}

func TestStateNamedAIsNotMisclassifiedAsApp(t *testing.T) {
	wantTexts(t, `a := screen.New(true, today, prefs, themes)
st := a
if st.Tab.Peek() != 0 {
	t.Fatal("copy")
}`, `st.Tab.Peek() != 0`)
	wantTexts(t, `a := screen.New(true, today, prefs, themes)
p := &a
t.Fatal(p.Tab.Peek())`, `t.Fatal(p.Tab.Peek())`)
}

func TestLocalFuncValuesAndIIFEReturningStateOrApp(t *testing.T) {
	wantFileTexts(t, `package main

import "testing"

func useMaker(t *testing.T, makeParam func() screen.App) {
	makeState := func() screen.App {
		return screen.App{}
	}
	st := makeState()
	t.Fatal(st)

	st2 := func() screen.App {
		return screen.App{}
	}()
	if st2.Tab.Peek() != 0 {
		t.Fatal("iife")
	}

	var varMaker func() screen.App
	st3 := varMaker()
	if st3.Tab.Peek() != 0 {
		t.Fatal("var")
	}

	st4 := makeParam()
	if st4.Tab.Peek() != 0 {
		t.Fatal("param")
	}

	makeApp := func(s screen.App) *app {
		return &app{state: s}
	}
	if makeApp(st).back != nil {
		t.Fatal("ok")
	}
	if makeApp(st).state.Tab.Peek() != 0 {
		t.Fatal("local app")
	}
}
`, `t.Fatal(st)`, `st2.Tab.Peek() != 0`, `st3.Tab.Peek() != 0`, `st4.Tab.Peek() != 0`, `makeApp(st).state.Tab.Peek() != 0`)
}

func TestAppHelperCallSelectorDoesNotFalsePositiveOnNonStateField(t *testing.T) {
	wantFileTexts(t, `package main

import "testing"

func makeApp(st screen.App) *app {
	return &app{state: st}
}

func TestX(t *testing.T) {
	st := screen.New(true, today, prefs, themes)
	if makeApp(st).back != nil {
		t.Fatal("ok")
	}
	if makeApp(st).state.Tab.Peek() != 0 {
		t.Fatal("bad")
	}
}
`, `makeApp(st).state.Tab.Peek() != 0`)
}

func TestSamePackageNameInDifferentDirsDoesNotCrossContaminate(t *testing.T) {
	wantMultiFileTexts(t, []sourceFile{
		{
			path: "dirA/helper_test.go",
			src: []byte(`package main

func build() screen.App {
	return screen.New(true, today, prefs, themes)
}
`),
		},
		{
			path: "dirB/helper_test.go",
			src: []byte(`package main

func build() int {
	return 1
}
`),
		},
		{
			path: "dirB/use_test.go",
			src: []byte(`package main

import "testing"

func TestB(t *testing.T) {
	v := build()
	if v != 1 {
		t.Fatal("ok")
	}
}
`),
		},
		{
			path: "dirA/use_test.go",
			src: []byte(`package main

import "testing"

func TestA(t *testing.T) {
	v := build()
	if v.Tab.Peek() != 0 {
		t.Fatal("bad")
	}
}
`),
		},
	}, map[string][]string{
		"dirA/use_test.go": {"v.Tab.Peek() != 0"},
	})
}
