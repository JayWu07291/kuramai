package main

import (
	"encoding/json"
	"errors"
	"fmt"

	ksync "github.com/JayWu07291/kuramai/sync"
	"github.com/egoist/mygo"
)

type secretStore interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte, options ...mygo.SecretOptions) error
	Delete(key string) error
}

type keychainCreds struct{ secrets secretStore }

var _ ksync.CredStore = keychainCreds{}

func credKey(env string) string { return "kuramai-sync-" + env }

func (k keychainCreds) Load(env string) (ksync.Credentials, error) {
	raw, err := k.secrets.Get(credKey(env))
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return ksync.Credentials{}, ksync.ErrNotPaired
	}
	if err != nil {
		return ksync.Credentials{}, err
	}
	var c ksync.Credentials
	if err := json.Unmarshal(raw, &c); err != nil {
		return ksync.Credentials{}, fmt.Errorf("%s 環境存在 Keychain 的同步憑證無效：%w", env, err)
	}
	return c, nil
}

func (k keychainCreds) Save(c ksync.Credentials) error {
	if err := c.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return k.secrets.Set(credKey(c.Env), raw)
}

func (k keychainCreds) Delete(env string) error {
	err := k.secrets.Delete(credKey(env))
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil
	}
	return err
}
