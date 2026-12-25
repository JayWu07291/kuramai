package view_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
)

func TestReadStampZeroAndSameStore(t *testing.T) {
	var zero view.ReadStamp
	if !zero.IsZero() {
		t.Fatal("零值 ReadStamp 的 IsZero 要是 true")
	}
	s1 := view.ReadStamp{StoreID: 1, Generation: 1, Version: 0}
	if s1.IsZero() {
		t.Fatal("已開啟帳本的 ReadStamp 的 IsZero 要是 false")
	}
	if zero.SameStore(zero) {
		t.Fatal("零值 ReadStamp 不得視為同一個帳本實例")
	}
	if s1.SameStore(zero) || zero.SameStore(s1) {
		t.Fatal("零值與有效 ReadStamp 不得視為同一個帳本實例")
	}
	s1Next := view.ReadStamp{StoreID: 1, Generation: 2, Version: 0}
	if !s1.SameStore(s1Next) {
		t.Fatal("相同 StoreID 的 ReadStamp 要視為同一個帳本實例")
	}
	s2 := view.ReadStamp{StoreID: 2, Generation: 1, Version: 0}
	if s1.SameStore(s2) {
		t.Fatal("不同 StoreID 的 ReadStamp 不得視為同一個帳本實例")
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
			a:      view.ReadStamp{StoreID: 1, Generation: 1, Version: 5},
			b:      view.ReadStamp{StoreID: 1, Generation: 1, Version: 5},
			want:   0,
			wantOK: true,
		},
		{
			name:   "newer version same generation",
			a:      view.ReadStamp{StoreID: 1, Generation: 1, Version: 6},
			b:      view.ReadStamp{StoreID: 1, Generation: 1, Version: 5},
			want:   1,
			wantOK: true,
		},
		{
			name:   "older version same generation",
			a:      view.ReadStamp{StoreID: 1, Generation: 1, Version: 4},
			b:      view.ReadStamp{StoreID: 1, Generation: 1, Version: 5},
			want:   -1,
			wantOK: true,
		},
		{
			name:   "same version higher generation",
			a:      view.ReadStamp{StoreID: 1, Generation: 2, Version: 5},
			b:      view.ReadStamp{StoreID: 1, Generation: 1, Version: 5},
			want:   1,
			wantOK: true,
		},
		{
			name:   "version rollback higher generation still wins",
			a:      view.ReadStamp{StoreID: 1, Generation: 2, Version: 2},
			b:      view.ReadStamp{StoreID: 1, Generation: 1, Version: 9},
			want:   1,
			wantOK: true,
		},
		{
			name:   "lower generation loses to higher generation even with higher version",
			a:      view.ReadStamp{StoreID: 1, Generation: 1, Version: 9},
			b:      view.ReadStamp{StoreID: 1, Generation: 2, Version: 2},
			want:   -1,
			wantOK: true,
		},
		{
			name:   "different store instances are incomparable",
			a:      view.ReadStamp{StoreID: 1, Generation: 9, Version: 99},
			b:      view.ReadStamp{StoreID: 2, Generation: 1, Version: 1},
			want:   0,
			wantOK: false,
		},
		{
			name:   "unassigned store id is incomparable",
			a:      view.ReadStamp{StoreID: 0, Generation: 2, Version: 5},
			b:      view.ReadStamp{StoreID: 0, Generation: 1, Version: 5},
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
