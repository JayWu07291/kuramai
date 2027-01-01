package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/JayWu07291/kuramai/internal/dpapi"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

type plainCredStore struct{ dir string }

func defaultCredStore(dir string) (kuramaisync.CredStore, error) {
	return plainCredStore{dir: dir}, nil
}

func (p plainCredStore) path(env string) string { return filepath.Join(p.dir, env+".creds") }

func (p plainCredStore) Load(env string) (kuramaisync.Credentials, error) {
	raw, err := os.ReadFile(p.path(env))
	if errors.Is(err, os.ErrNotExist) {
		return kuramaisync.Credentials{}, kuramaisync.ErrNotPaired
	}
	if err != nil {
		return kuramaisync.Credentials{}, err
	}
	var creds kuramaisync.Credentials
	err = json.Unmarshal(raw, &creds)
	return creds, err
}

func (p plainCredStore) Save(creds kuramaisync.Credentials) error {
	raw, err := json.Marshal(creds)
	if err != nil {
		return err
	}
	return os.WriteFile(p.path(creds.Env), raw, 0o600)
}

func (p plainCredStore) Delete(env string) error { return os.Remove(p.path(env)) }

type plainSealer struct{ entropy string }

func defaultLocalSealer() (dpapi.Sealer, error) { return plainSealer{"kuramai-reconcile-v1"}, nil }

func (p plainSealer) tag(plain []byte) []byte {
	mac := hmac.New(sha256.New, []byte(p.entropy))
	mac.Write(plain)
	return mac.Sum(nil)
}

func (p plainSealer) Seal(plain []byte) ([]byte, error) {
	return append(p.tag(plain), plain...), nil
}

func (p plainSealer) Open(sealed []byte) ([]byte, error) {
	if len(sealed) < sha256.Size || !hmac.Equal(sealed[:sha256.Size], p.tag(sealed[sha256.Size:])) {
		return nil, errors.New("密封資料損毀，或 entropy 不同")
	}
	return bytes.Clone(sealed[sha256.Size:]), nil
}
