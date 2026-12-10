package sync

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type sealer interface {
	seal(plain []byte) ([]byte, error)
	open(sealed []byte) ([]byte, error)
}

type fileCredStore struct {
	dir    string
	sealer sealer
}

type credsFile struct {
	Env             string `json:"env"`
	Endpoint        string `json:"endpoint"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	KeyID           string `json:"key_id"`
	Key             []byte `json:"key"`
}

func (f *fileCredStore) path(env string) (string, error) {
	if err := validEnv(env); err != nil {
		return "", err
	}
	return filepath.Join(f.dir, env+".creds"), nil
}

func (f *fileCredStore) Load(env string) (Credentials, error) {
	path, err := f.path(env)
	if err != nil {
		return Credentials{}, err
	}
	sealed, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Credentials{}, ErrNotPaired
	}
	if err != nil {
		return Credentials{}, err
	}
	plain, err := f.sealer.open(sealed)
	if err != nil {
		return Credentials{}, fmt.Errorf("解開憑證檔 %s：%w", path, err)
	}
	var c credsFile
	if err := json.Unmarshal(plain, &c); err != nil {
		return Credentials{}, fmt.Errorf("憑證檔 %s 內容無效：%w", path, err)
	}
	creds := Credentials(c)
	if err := creds.Validate(); err != nil {
		return Credentials{}, fmt.Errorf("憑證檔 %s 內容無效：%w", path, err)
	}
	if creds.Env != env {
		return Credentials{}, fmt.Errorf("憑證檔 %s 存的是 %s 環境", path, creds.Env)
	}
	return creds, nil
}

func (f *fileCredStore) Save(creds Credentials) error {
	if err := creds.Validate(); err != nil {
		return err
	}
	path, err := f.path(creds.Env)
	if err != nil {
		return err
	}
	plain, err := json.Marshal(credsFile(creds))
	if err != nil {
		return err
	}
	sealed, err := f.sealer.seal(plain)
	if err != nil {
		return fmt.Errorf("加密憑證檔 %s：%w", path, err)
	}
	return writeFileAtomic(path, sealed)
}

func (f *fileCredStore) Delete(env string) error {
	path, err := f.path(env)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Sync(), tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}
