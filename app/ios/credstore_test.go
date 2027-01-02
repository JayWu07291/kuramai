package main

import (
	"crypto/rand"
	"errors"
	"testing"

	ksync "github.com/JayWu07291/kuramai/sync"
	"github.com/egoist/mygo"
)

type keychain map[string][]byte

func (k keychain) Get(key string) ([]byte, error) {
	v, ok := k[key]
	if !ok {
		return nil, mygo.ErrSecretNotFound
	}
	return v, nil
}

func (k keychain) Set(key string, value []byte, _ ...mygo.SecretOptions) error {
	k[key] = value
	return nil
}

func (k keychain) Delete(key string) error {
	if _, ok := k[key]; !ok {
		return mygo.ErrSecretNotFound
	}
	delete(k, key)
	return nil
}

func testCreds(t *testing.T, env string) ksync.Credentials {
	t.Helper()
	id, key, err := ksync.NewSnapshotKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return ksync.Credentials{Env: env, Endpoint: "https://r2.example", Bucket: "b", AccessKeyID: "ak", SecretAccessKey: "sk", KeyID: id, Key: key}
}

func TestTheKeychainKeepsEachEnvironmentsCredentials(t *testing.T) {
	store := keychainCreds{secrets: keychain{}}
	if _, err := store.Load("test"); !errors.Is(err, ksync.ErrNotPaired) {
		t.Fatalf("沒有憑證時 Load 回 %v，要 ErrNotPaired", err)
	}
	c := testCreds(t, "test")
	if err := store.Save(c); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load("test")
	if err != nil || got.SecretAccessKey != "sk" || string(got.Key) != string(c.Key) || got.KeyID != c.KeyID {
		t.Fatalf("讀回 %+v（%v）", got, err)
	}
	if _, err := store.Load("prod"); !errors.Is(err, ksync.ErrNotPaired) {
		t.Errorf("prod 讀到 test 的憑證：%v", err)
	}
	if err := store.Delete("test"); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete("test"); err != nil {
		t.Errorf("刪除不存在的憑證回 %v", err)
	}
	if _, err := store.Load("test"); !errors.Is(err, ksync.ErrNotPaired) {
		t.Errorf("刪除後 Load 回 %v", err)
	}
}

func TestTheKeychainRefusesIncompleteCredentials(t *testing.T) {
	k := keychain{}
	c := testCreds(t, "test")
	c.SecretAccessKey = ""
	if err := (keychainCreds{secrets: k}).Save(c); err == nil || len(k) > 0 {
		t.Errorf("缺 secret 的憑證被存進 Keychain：%v", err)
	}
}
