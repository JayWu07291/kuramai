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
