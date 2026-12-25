package view_test

import (
	"encoding/json"
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
)

func TestReadStampZeroAndSameStore(t *testing.T) {
	var zero view.ReadStamp
	if !zero.IsZero() {
		t.Fatal("零值 ReadStamp 的 IsZero 要是 true")
	}
	if !view.NewReadStamp(0, 0, 0).IsZero() {
		t.Fatal("欄位全為 0 的 ReadStamp 的 IsZero 要是 true")
	}
	s1 := view.NewReadStamp(1, 1, 0)
	if s1.IsZero() {
		t.Fatal("已開啟帳本的 ReadStamp 的 IsZero 要是 false")
	}
	if zero.SameStore(zero) {
		t.Fatal("零值 ReadStamp 不得視為同一個帳本實例")
	}
	if s1.SameStore(zero) || zero.SameStore(s1) {
		t.Fatal("零值與有效 ReadStamp 不得視為同一個帳本實例")
	}
	s1Next := view.NewReadStamp(1, 2, 0)
	if !s1.SameStore(s1Next) {
		t.Fatal("相同 StoreID 的 ReadStamp 要視為同一個帳本實例")
	}
	s2 := view.NewReadStamp(2, 1, 0)
	if s1.SameStore(s2) {
		t.Fatal("不同 StoreID 的 ReadStamp 不得視為同一個帳本實例")
	}
}

func TestReadStampRejectsForeignProcessOrUnconstructedStamps(t *testing.T) {
	inProc := view.NewReadStamp(42, 2, 5)
	literal := view.ReadStamp{StoreID: 42, Generation: 2, Version: 5}

	raw, err := json.Marshal(inProc)
	if err != nil {
		t.Fatal(err)
	}
	var decoded view.ReadStamp
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.StoreID != inProc.StoreID || decoded.Generation != inProc.Generation || decoded.Version != inProc.Version {
		t.Fatalf("JSON 往返後欄位不符：got=%+v want=%+v", decoded, inProc)
	}
	if decoded.IsZero() || literal.IsZero() {
		t.Fatalf("非零欄位標記的 IsZero 應為 false：decoded=%+v literal=%+v", decoded, literal)
	}

	pairs := []struct {
		name string
		a    view.ReadStamp
		b    view.ReadStamp
	}{
		{name: "in-process vs json decoded", a: inProc, b: decoded},
		{name: "json decoded vs in-process", a: decoded, b: inProc},
		{name: "json decoded vs json decoded", a: decoded, b: decoded},
		{name: "in-process vs literal", a: inProc, b: literal},
		{name: "literal vs in-process", a: literal, b: inProc},
		{name: "literal vs literal", a: literal, b: literal},
	}
	for _, tc := range pairs {
		t.Run(tc.name, func(t *testing.T) {
			if tc.a.SameStore(tc.b) {
				t.Fatalf("缺少本程序記號的標記不得視為同帳本：a=%+v b=%+v", tc.a, tc.b)
			}
			if c, ok := tc.a.Compare(tc.b); ok || c != 0 {
				t.Fatalf("缺少本程序記號的標記不得比較：Compare=(%d, %v)，要 (0, false)", c, ok)
			}
		})
	}
}

func TestReadStampCompareOrdersGenerationBeforeVersionWithinSameStore(t *testing.T) {
	cases := []struct {
		name   string
		a      view.ReadStamp
		b      view.ReadStamp
		want   int
		wantOK bool
	}{
		{
			name:   "equal",
			a:      view.NewReadStamp(1, 1, 5),
			b:      view.NewReadStamp(1, 1, 5),
			want:   0,
			wantOK: true,
		},
		{
			name:   "newer version same generation",
			a:      view.NewReadStamp(1, 1, 6),
			b:      view.NewReadStamp(1, 1, 5),
			want:   1,
			wantOK: true,
		},
		{
			name:   "older version same generation",
			a:      view.NewReadStamp(1, 1, 4),
			b:      view.NewReadStamp(1, 1, 5),
			want:   -1,
			wantOK: true,
		},
		{
			name:   "same version higher generation",
			a:      view.NewReadStamp(1, 2, 5),
			b:      view.NewReadStamp(1, 1, 5),
			want:   1,
			wantOK: true,
		},
		{
			name:   "version rollback higher generation still wins",
			a:      view.NewReadStamp(1, 2, 2),
			b:      view.NewReadStamp(1, 1, 9),
			want:   1,
			wantOK: true,
		},
		{
			name:   "lower generation loses to higher generation even with higher version",
			a:      view.NewReadStamp(1, 1, 9),
			b:      view.NewReadStamp(1, 2, 2),
			want:   -1,
			wantOK: true,
		},
		{
			name:   "different store instances are incomparable",
			a:      view.NewReadStamp(1, 9, 99),
			b:      view.NewReadStamp(2, 1, 1),
			want:   0,
			wantOK: false,
		},
		{
			name:   "unassigned store id is incomparable",
			a:      view.NewReadStamp(0, 2, 5),
			b:      view.NewReadStamp(0, 1, 5),
			want:   0,
			wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := tc.a.Compare(tc.b)
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("%+v.Compare(%+v) = (%d, %v)，要 (%d, %v)", tc.a, tc.b, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}
