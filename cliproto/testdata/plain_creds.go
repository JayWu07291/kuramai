package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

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
