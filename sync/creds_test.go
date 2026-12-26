package sync

import (
	"errors"
	"reflect"
	"testing"
)

func TestTheMemoryCredStoreKeepsEachEnvSeparately(t *testing.T) {
	t.Parallel()
	m := NewMemoryCredStore()
	if _, err := m.Load("test"); !errors.Is(err, ErrNotPaired) {
		t.Fatalf("空的憑證得到 %v，要 ErrNotPaired", err)
	}
	test, prod := testCreds(t, "test"), testCreds(t, "prod")
	for _, c := range []Credentials{test, prod} {
		if err := m.Save(c); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := m.Load("test"); err != nil || !reflect.DeepEqual(got, test) {
		t.Errorf("讀回 %+v（%v），要測試環境憑證", got, err)
	}
	if err := m.Delete("test"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Load("test"); !errors.Is(err, ErrNotPaired) {
		t.Errorf("刪除後得到 %v，要 ErrNotPaired", err)
	}
	if _, err := m.Load("prod"); err != nil {
		t.Errorf("刪除測試環境後正式環境憑證得到 %v", err)
	}
	bad := test
	bad.Key = bad.Key[:16]
	if err := m.Save(bad); err == nil {
		t.Error("16 bytes 金鑰沒有被拒絕")
	}
}
