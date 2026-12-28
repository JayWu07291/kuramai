package sync

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type plainCredStore struct{ dir string }

func NewDPAPICredStore(dir string) (CredStore, error) { return plainCredStore{dir: dir}, nil }

func (p plainCredStore) path(env string) string { return filepath.Join(p.dir, env+".creds") }

func (p plainCredStore) Load(env string) (Credentials, error) {
	raw, err := os.ReadFile(p.path(env))
	if errors.Is(err, os.ErrNotExist) {
		return Credentials{}, ErrNotPaired
	}
	if err != nil {
		return Credentials{}, err
	}
	var creds Credentials
	err = json.Unmarshal(raw, &creds)
	return creds, err
}

func (p plainCredStore) Save(creds Credentials) error {
	raw, err := json.Marshal(creds)
	if err != nil {
		return err
	}
	return writePrivateFile(p.path(creds.Env), raw)
}

func (p plainCredStore) Delete(env string) error { return os.Remove(p.path(env)) }
