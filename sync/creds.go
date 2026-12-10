package sync

import (
	"errors"
	"fmt"
	"slices"
	gosync "sync"
)

type Credentials struct {
	Env             string
	Endpoint        string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	KeyID           string
	Key             []byte
}

type CredStore interface {
	Load(env string) (Credentials, error)
	Save(creds Credentials) error
	Delete(env string) error
}

func validEnv(env string) error {
	if env != "prod" && env != "test" {
		return fmt.Errorf("環境要是 prod 或 test，收到 %q", env)
	}
	return nil
}

func (c Credentials) Validate() error {
	var errs []error
	if err := validEnv(c.Env); err != nil {
		errs = append(errs, err)
	}
	for name, v := range map[string]string{"endpoint": c.Endpoint, "bucket": c.Bucket, "access_key_id": c.AccessKeyID, "secret_access_key": c.SecretAccessKey} {
		if v == "" {
			errs = append(errs, fmt.Errorf("缺少 %s", name))
		}
	}
	if _, err := decodeKeyID(c.KeyID); err != nil {
		errs = append(errs, err)
	}
	if len(c.Key) != keySize {
		errs = append(errs, fmt.Errorf("快照金鑰要 %d bytes，收到 %d bytes", keySize, len(c.Key)))
	}
	return errors.Join(errs...)
}

type MemoryCredStore struct {
	mu    gosync.Mutex
	creds map[string]Credentials
}

func NewMemoryCredStore() *MemoryCredStore {
	return &MemoryCredStore{creds: map[string]Credentials{}}
}

func (m *MemoryCredStore) Load(env string) (Credentials, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.creds[env]
	if !ok {
		return Credentials{}, ErrNotPaired
	}
	c.Key = slices.Clone(c.Key)
	return c, nil
}

func (m *MemoryCredStore) Save(creds Credentials) error {
	if err := creds.Validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	creds.Key = slices.Clone(creds.Key)
	m.creds[creds.Env] = creds
	return nil
}

func (m *MemoryCredStore) Delete(env string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.creds, env)
	return nil
}
