//go:build windows

package sync

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDPAPICredsRoundTripWithoutPlaintextOnDisk(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "kuramai")
	store, err := NewDPAPICredStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	creds := testCreds(t, "test")
	if err := store.Save(creds); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "test.creds"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range [][]byte{[]byte(creds.SecretAccessKey), []byte(creds.KeyID), creds.Key} {
		if bytes.Contains(raw, secret) {
			t.Errorf("test.creds 含有明文 %q", secret)
		}
	}
	got, err := store.Load("test")
	if err != nil || !reflect.DeepEqual(got, creds) {
		t.Fatalf("讀回 %+v（%v）", got, err)
	}
	if _, err := store.Load("prod"); !errors.Is(err, ErrNotPaired) {
		t.Errorf("沒有 prod.creds 得到 %v，要 ErrNotPaired", err)
	}
	if err := store.Delete("test"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load("test"); !errors.Is(err, ErrNotPaired) {
		t.Errorf("刪除後得到 %v，要 ErrNotPaired", err)
	}
}

func TestCorruptDPAPICredsFailInsteadOfFallingBackToPlaintext(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := NewDPAPICredStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	creds := testCreds(t, "test")
	if err := store.Save(creds); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "test.creds")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)/2] ^= 0xff
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load("test"); err == nil || errors.Is(err, ErrNotPaired) {
		t.Errorf("損毀的密文得到 %v，要解密錯誤", err)
	}
	plain := []byte(`{"env":"test","endpoint":"https://example.invalid","bucket":"b","access_key_id":"a","secret_access_key":"s"}`)
	if err := os.WriteFile(path, plain, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load("test"); err == nil {
		t.Error("明文 JSON 憑證檔被接受")
	}
}
