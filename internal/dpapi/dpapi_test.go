package dpapi

import (
	"bytes"
	"errors"
	"runtime"
	"testing"
)

func TestSealerRoundTripsOnlyWithTheSameEntropy(t *testing.T) {
	sealer, err := New("kuramai-dpapi-test-a")
	if runtime.GOOS != "windows" {
		if sealer != nil || !errors.Is(err, errors.ErrUnsupported) {
			t.Fatalf("New() = %v（%v），要 errors.ErrUnsupported", sealer, err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte("範例密碼")
	sealed, err := sealer.Seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, plain) {
		t.Error("密封後仍看得到明文")
	}
	if got, err := sealer.Open(sealed); err != nil || !bytes.Equal(got, plain) {
		t.Errorf("Open() = %q（%v），要 %q", got, err, plain)
	}
	other, err := New("kuramai-dpapi-test-b")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(sealed); err == nil {
		t.Error("不同的 entropy 也能解開")
	}
}

func TestSealerRejectsEmptyEntropy(t *testing.T) {
	if _, err := New(""); err == nil {
		t.Error("空的 entropy 沒有錯誤")
	}
}
