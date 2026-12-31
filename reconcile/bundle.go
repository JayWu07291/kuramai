package reconcile

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/crypto/scrypt"

	"github.com/JayWu07291/kuramai/internal/atomicfile"
)

const (
	bundleMagic     = "kuramai-reconcile-bundle\n"
	bundleSaltSize  = 16
	bundleNonceSize = 12
	bundleScryptN   = 1 << 17
	bundleScryptR   = 8
	bundleScryptP   = 1
	maxBundleBytes  = 256 << 20
)

type bundleHeader struct {
	Version int    `json:"version"`
	Env     Env    `json:"env"`
	Salt    []byte `json:"salt"`
	Nonce   []byte `json:"nonce"`
}

type bundleContent struct {
	Files map[string][]byte `json:"files"`
}

func bundleAEAD(passphrase string, salt []byte) (cipher.AEAD, error) {
	if passphrase == "" {
		return nil, errors.New("備份密碼不得為空")
	}
	key, err := scrypt.Key([]byte(passphrase), salt, bundleScryptN, bundleScryptR, bundleScryptP, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func bundledFile(name string) bool {
	if name == nicknamesFile || name == profilesFile {
		return true
	}
	dir, file, _ := strings.Cut(name, "/")
	key, ok := strings.CutSuffix(file, ".json")
	return ok && (dir == historyDir || dir == sessionsDir) && reFileKey.MatchString(key)
}

func (s *Store) files() (bundled, others []string, err error) {
	if _, err := checkEntry(s.root, fs.ModeDir); err != nil {
		return nil, nil, err
	}
	err = filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == s.dir {
			return nil
		}
		if err != nil {
			return err
		}
		if d.Type() != 0 && d.Type() != fs.ModeDir {
			return ErrUnsafePath
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(s.dir, path)
		if err != nil {
			return err
		}
		if name := filepath.ToSlash(rel); bundledFile(name) {
			bundled = append(bundled, name)
		} else {
			others = append(others, name)
		}
		return nil
	})
	return bundled, others, err
}

func (s *Store) checkBundled(name string, raw []byte) error {
	var err error
	switch dir, _, _ := strings.Cut(name, "/"); {
	case !bundledFile(name):
		return errors.New("對帳備份檔裡有不認得的檔案")
	case name == nicknamesFile:
		_, err = s.decodeNicknames(raw)
	case name == profilesFile:
		_, err = s.decodeProfiles(raw)
	case dir == historyDir:
		_, err = s.decodeHistory(name, raw)
	default:
		_, err = s.decodeSession(name, raw)
	}
	return err
}

func (s *Store) ExportBundle(passphrase string) ([]byte, error) {
	content := bundleContent{Files: map[string][]byte{}}
	err := s.exclusively(func() error {
		names, _, err := s.files()
		if err != nil {
			return err
		}
		for _, name := range names {
			raw, err := s.read(name)
			if err != nil {
				return err
			}
			if err := s.checkBundled(name, raw); err != nil {
				return err
			}
			content.Files[name] = raw
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(content)
	if err != nil {
		return nil, err
	}
	header := bundleHeader{Version: schemaVersion, Env: s.env, Salt: make([]byte, bundleSaltSize), Nonce: make([]byte, bundleNonceSize)}
	if _, err := rand.Read(header.Salt); err != nil {
		return nil, err
	}
	if _, err := rand.Read(header.Nonce); err != nil {
		return nil, err
	}
	aead, err := bundleAEAD(passphrase, header.Salt)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(header)
	if err != nil {
		return nil, err
	}
	out := slices.Concat([]byte(bundleMagic), raw, []byte("\n"))
	return aead.Seal(out, header.Nonce, plain, out), nil
}

type ImportOptions struct {
	Replace bool
}

func (s *Store) ImportBundle(data []byte, passphrase string, opts ImportOptions) error {
	content, err := s.openBundle(data, passphrase)
	if err != nil {
		return err
	}
	return s.exclusively(func() error {
		existing, others, err := s.files()
		if err != nil {
			return err
		}
		if len(existing) > 0 && !opts.Replace {
			return ErrStoreNotEmpty
		}
		for _, name := range others {
			if content.Files[name], err = s.read(name); err != nil {
				return err
			}
		}
		if err := s.stage(content.Files); err != nil {
			return errors.Join(err, os.RemoveAll(s.staging()))
		}
		return s.swapIn()
	})
}

func (s *Store) stage(files map[string][]byte) error {
	if err := os.RemoveAll(s.staging()); err != nil {
		return err
	}
	if err := os.Mkdir(s.staging(), 0o700); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		path := filepath.Join(s.staging(), filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := atomicfile.Write(path, files[name]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) swapIn() error {
	err := os.Rename(s.dir, s.previous())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(err, os.RemoveAll(s.staging()))
	}
	if err := os.Rename(s.staging(), s.dir); err != nil {
		return errors.Join(err, s.finishRestore(), os.RemoveAll(s.staging()))
	}
	_ = os.RemoveAll(s.previous())
	return nil
}

func (s *Store) openBundle(data []byte, passphrase string) (bundleContent, error) {
	invalid := errors.New("這不是有效的對帳備份檔")
	if len(data) > maxBundleBytes {
		return bundleContent{}, fmt.Errorf("%w：對帳備份檔最多 %d MiB", ErrInputTooLarge, maxBundleBytes>>20)
	}
	rest, ok := bytes.CutPrefix(data, []byte(bundleMagic))
	raw, sealed, found := bytes.Cut(rest, []byte("\n"))
	var header bundleHeader
	if !ok || !found || decodeStrict(raw, &header) != nil || len(header.Salt) != bundleSaltSize || len(header.Nonce) != bundleNonceSize {
		return bundleContent{}, invalid
	}
	if header.Version != schemaVersion {
		return bundleContent{}, fmt.Errorf("對帳備份檔的版本要是 %d，收到 %d", schemaVersion, header.Version)
	}
	if header.Env != s.env {
		return bundleContent{}, fmt.Errorf("%w：備份檔不屬於 %s", ErrEnvMismatch, s.env)
	}
	aead, err := bundleAEAD(passphrase, header.Salt)
	if err != nil {
		return bundleContent{}, err
	}
	plain, err := aead.Open(nil, header.Nonce, sealed, data[:len(data)-len(sealed)])
	if err != nil {
		return bundleContent{}, ErrIncorrectPassword
	}
	var content bundleContent
	if err := decodeStrict(plain, &content); err != nil {
		return bundleContent{}, invalid
	}
	for _, name := range slices.Sorted(maps.Keys(content.Files)) {
		if err := s.checkBundled(name, content.Files[name]); err != nil {
			return bundleContent{}, fmt.Errorf("%w：%w", invalid, err)
		}
	}
	if content.Files == nil {
		content.Files = map[string][]byte{}
	}
	return content, nil
}
