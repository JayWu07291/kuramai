package reconcile

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/internal/atomicfile"
	"github.com/JayWu07291/kuramai/internal/dpapi"
)

const (
	nicknamesFile = "nicknames.json"
	profilesFile  = "profiles.json"
	passwordsFile = "passwords.sealed"
	historyDir    = "history"
	sessionsDir   = "sessions"
)

var reFileKey = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Store struct {
	root string
	dir  string
	env  Env
}

type nicknamesJSON struct {
	SchemaVersion int `json:"schema_version"`
	Env           Env `json:"env"`
	NicknameConfig
}

type profilesJSON struct {
	SchemaVersion int       `json:"schema_version"`
	Env           Env       `json:"env"`
	Profiles      []Profile `json:"profiles"`
}

func OpenStore(dataDir string, env Env) (*Store, error) {
	if dataDir == "" {
		return nil, errors.New("資料目錄不得為空")
	}
	if err := env.Validate(); err != nil {
		return nil, err
	}
	root := filepath.Join(dataDir, "reconcile")
	s := &Store{root: root, dir: filepath.Join(root, string(env)), env: env}
	if _, err := os.Lstat(s.previous()); err == nil {
		return s, s.exclusively(func() error { return nil })
	}
	return s, nil
}

func fileKey(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func accountFile(dir, accountID string) string {
	return dir + "/" + fileKey(accountID) + ".json"
}

func (s *Store) staging() string { return filepath.Join(s.root, "."+string(s.env)+".restoring") }

func (s *Store) previous() string { return filepath.Join(s.root, "."+string(s.env)+".previous") }

func checkEntry(path string, want fs.FileMode) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.Mode().Type() != want {
		return false, ErrUnsafePath
	}
	return true, nil
}

func (s *Store) path(name string) (string, error) {
	at := s.dir
	for _, dir := range []string{s.root, s.dir} {
		if _, err := checkEntry(dir, fs.ModeDir); err != nil {
			return "", err
		}
	}
	parts := strings.Split(name, "/")
	for i, part := range parts {
		at = filepath.Join(at, part)
		want := fs.ModeDir
		if i == len(parts)-1 {
			want = 0
		}
		if _, err := checkEntry(at, want); err != nil {
			return "", err
		}
	}
	return at, nil
}

func (s *Store) exclusively(change func() error) error {
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return err
	}
	if _, err := checkEntry(s.root, fs.ModeDir); err != nil {
		return err
	}
	name := s.dir + ".lock"
	if _, err := checkEntry(name, 0); err != nil {
		return err
	}
	unlock, err := lockFile(name)
	if err != nil {
		return fmt.Errorf("鎖定本機對帳資料失敗：%w", err)
	}
	defer unlock()
	if err := s.finishRestore(); err != nil {
		return err
	}
	return change()
}

type LockedStore struct {
	store *Store
}

func (s *Store) WithLock(fn func(LockedStore) error) error {
	return s.exclusively(func() error { return fn(LockedStore{s}) })
}

func (l LockedStore) Nicknames() (NicknameConfig, error) { return l.store.nicknames() }

func (l LockedStore) Session(accountID string) (Session, error) { return l.store.session(accountID) }

func locked[T any](s *Store, read func() (T, error)) (T, error) {
	var out T
	exists, err := checkEntry(s.root, fs.ModeDir)
	if err != nil {
		return out, err
	}
	if !exists {
		return read()
	}
	err = s.exclusively(func() error {
		var err error
		out, err = read()
		return err
	})
	return out, err
}

func (s *Store) Nicknames() (NicknameConfig, error) { return locked(s, s.nicknames) }

func (s *Store) Profiles() ([]Profile, error) { return locked(s, s.profiles) }

func (s *Store) Profile(id string) (Profile, error) {
	return locked(s, func() (Profile, error) { return s.profile(id) })
}

func (s *Store) History(accountID string) (History, error) {
	return locked(s, func() (History, error) { return s.history(accountID) })
}

func (s *Store) Session(accountID string) (Session, error) {
	return locked(s, func() (Session, error) { return s.session(accountID) })
}

func (s *Store) finishRestore() error {
	interrupted, err := checkEntry(s.previous(), fs.ModeDir)
	if err != nil || !interrupted {
		return err
	}
	live, err := checkEntry(s.dir, fs.ModeDir)
	if err != nil {
		return err
	}
	if live {
		_ = os.RemoveAll(s.previous())
		return nil
	}
	return os.Rename(s.previous(), s.dir)
}

func (s *Store) read(name string) ([]byte, error) {
	path, err := s.path(name)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func (s *Store) write(name string, data []byte) error {
	path, err := s.path(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, data)
}

func (s *Store) remove(name string) error {
	path, err := s.path(name)
	if err != nil {
		return err
	}
	return os.Remove(path)
}

func (s *Store) writeJSON(name string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return s.write(name, append(raw, '\n'))
}

func (s *Store) decode(name string, raw []byte, into any) error {
	if err := decodeStrict(raw, into); err != nil {
		return fmt.Errorf("本機對帳檔案 %s 格式無效：%w", name, err)
	}
	return nil
}

func (s *Store) checkFile(name string, version int, env Env) error {
	if version != schemaVersion {
		return fmt.Errorf("本機對帳檔案 %s 的 schema_version 要是 %d，收到 %d", name, schemaVersion, version)
	}
	if env != s.env {
		return fmt.Errorf("%w：本機對帳檔案 %s 不屬於 %s", ErrEnvMismatch, name, s.env)
	}
	return nil
}

func (s *Store) decodeNicknames(raw []byte) (NicknameConfig, error) {
	var in nicknamesJSON
	if err := s.decode(nicknamesFile, raw, &in); err != nil {
		return NicknameConfig{}, err
	}
	return in.NicknameConfig, errors.Join(s.checkFile(nicknamesFile, in.SchemaVersion, in.Env), in.Validate())
}

func (s *Store) decodeProfiles(raw []byte) ([]Profile, error) {
	var in profilesJSON
	if err := s.decode(profilesFile, raw, &in); err != nil {
		return nil, err
	}
	if err := s.checkFile(profilesFile, in.SchemaVersion, in.Env); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for i, p := range in.Profiles {
		if err := p.Validate(); err != nil {
			return nil, fmt.Errorf("第 %d 個設定檔無效：%w", i+1, err)
		}
		if seen[p.ID] {
			return nil, fmt.Errorf("第 %d 個設定檔的 id 重複", i+1)
		}
		seen[p.ID] = true
	}
	return in.Profiles, nil
}

func (s *Store) decodeHistory(name string, raw []byte) (History, error) {
	var h History
	if err := s.decode(name, raw, &h); err != nil {
		return History{}, err
	}
	return h, errors.Join(s.checkFile(name, h.SchemaVersion, h.Env), sameAccount(name, historyDir, h.AccountID), h.validate())
}

func (s *Store) decodeSession(name string, raw []byte) (Session, error) {
	var out Session
	if err := s.decode(name, raw, &out); err != nil {
		return Session{}, err
	}
	return out, errors.Join(s.checkFile(name, out.SchemaVersion, out.Env), sameAccount(name, sessionsDir, out.AccountID), out.validate())
}

func sameAccount(name, dir, accountID string) error {
	if accountFile(dir, accountID) != name {
		return fmt.Errorf("本機對帳檔案 %s 屬於別的付款帳戶", name)
	}
	return nil
}

func (s *Store) nicknames() (NicknameConfig, error) {
	raw, err := s.read(nicknamesFile)
	if errors.Is(err, fs.ErrNotExist) {
		return NicknameConfig{}, nil
	}
	if err != nil {
		return NicknameConfig{}, err
	}
	return s.decodeNicknames(raw)
}

func (s *Store) changeNicknames(change func(NicknameConfig) (NicknameConfig, error)) error {
	return s.exclusively(func() error {
		previous, err := s.nicknames()
		if err != nil {
			return err
		}
		next, err := change(previous)
		if err != nil {
			return err
		}
		next = next.withStableIDs(previous)
		if err := next.Validate(); err != nil {
			return fmt.Errorf("%w：%w", ErrInvalidNickname, err)
		}
		return s.writeJSON(nicknamesFile, nicknamesJSON{SchemaVersion: schemaVersion, Env: s.env, NicknameConfig: next})
	})
}

func (s *Store) SaveNicknames(c NicknameConfig) error {
	return s.changeNicknames(func(NicknameConfig) (NicknameConfig, error) { return c, nil })
}

func (s *Store) UpsertNickname(rule NicknameRule) (NicknameRule, error) {
	if rule.ID == "" {
		rule.ID = newID()
	}
	rule.Nickname, rule.Patterns = strings.TrimSpace(rule.Nickname), slices.Clone(rule.Patterns)
	return rule, s.changeNicknames(func(c NicknameConfig) (NicknameConfig, error) {
		if at := slices.IndexFunc(c.Counterparties, func(old NicknameRule) bool { return old.ID == rule.ID }); at >= 0 {
			c.Counterparties[at] = rule
			return c, nil
		}
		c.Counterparties = append(c.Counterparties, rule)
		return c, nil
	})
}

func (s *Store) SetSelfNames(names []string) ([]string, error) {
	names = append([]string{}, names...)
	return names, s.changeNicknames(func(c NicknameConfig) (NicknameConfig, error) {
		c.SelfNames = names
		return c, nil
	})
}

func (s *Store) DeleteNickname(id string) error {
	return s.changeNicknames(func(c NicknameConfig) (NicknameConfig, error) {
		kept := slices.DeleteFunc(slices.Clone(c.Counterparties), func(r NicknameRule) bool { return r.ID == id })
		if len(kept) == len(c.Counterparties) {
			return c, ErrNicknameNotFound
		}
		c.Counterparties = kept
		return c, nil
	})
}

func (s *Store) profiles() ([]Profile, error) {
	raw, err := s.read(profilesFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.decodeProfiles(raw)
}

func (s *Store) profile(id string) (Profile, error) {
	profiles, err := s.profiles()
	if err != nil {
		return Profile{}, err
	}
	for _, p := range profiles {
		if p.ID == id {
			return p, nil
		}
	}
	return Profile{}, ErrProfileNotFound
}

func (s *Store) saveProfiles(profiles []Profile) error {
	return s.writeJSON(profilesFile, profilesJSON{SchemaVersion: schemaVersion, Env: s.env, Profiles: profiles})
}

func (s *Store) SaveProfile(p Profile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	return s.exclusively(func() error {
		profiles, err := s.profiles()
		if err != nil {
			return err
		}
		at := slices.IndexFunc(profiles, func(old Profile) bool { return old.ID == p.ID })
		if at < 0 || profiles[at].AccountID != p.AccountID {
			if err := s.dropPassword(p.ID); err != nil {
				return err
			}
		}
		if at < 0 {
			return s.saveProfiles(append(profiles, p))
		}
		profiles[at] = p
		return s.saveProfiles(profiles)
	})
}

func (s *Store) DeleteProfile(id string) error {
	return s.exclusively(func() error {
		profiles, err := s.profiles()
		if err != nil {
			return err
		}
		kept := slices.DeleteFunc(slices.Clone(profiles), func(p Profile) bool { return p.ID == id })
		if len(kept) == len(profiles) {
			return ErrProfileNotFound
		}
		if err := s.dropPassword(id); err != nil {
			return err
		}
		return s.saveProfiles(kept)
	})
}

func (s *Store) history(accountID string) (History, error) {
	name := accountFile(historyDir, accountID)
	raw, err := s.read(name)
	if errors.Is(err, fs.ErrNotExist) {
		return History{SchemaVersion: schemaVersion, Env: s.env, AccountID: accountID}, nil
	}
	if err != nil {
		return History{}, err
	}
	return s.decodeHistory(name, raw)
}

func (s *Store) session(accountID string) (Session, error) {
	name := accountFile(sessionsDir, accountID)
	raw, err := s.read(name)
	if errors.Is(err, fs.ErrNotExist) {
		return Session{}, ErrSessionNotFound
	}
	if err != nil {
		return Session{}, err
	}
	return s.decodeSession(name, raw)
}

func (s *Store) saveSession(next Session) (Session, error) {
	if err := next.validate(); err != nil {
		return Session{}, err
	}
	return next, s.writeJSON(accountFile(sessionsDir, next.AccountID), next)
}

func (s *Store) StartSession(in StartInput) (Session, error) {
	var out Session
	err := s.exclusively(func() error {
		names, err := s.nicknames()
		if err != nil {
			return err
		}
		statement, err := in.sanitized(names)
		if err != nil {
			return err
		}
		if _, err := s.session(statement.AccountID); err == nil {
			return ErrSessionExists
		} else if !errors.Is(err, ErrSessionNotFound) {
			return err
		}
		history, err := s.history(statement.AccountID)
		if err != nil {
			return err
		}
		next, err := newSession(s.env, in, statement, history)
		if err != nil {
			return err
		}
		out, err = s.saveSession(next)
		return err
	})
	return out, err
}

func (s *Store) update(accountID string, change func(Session, History) (Session, error)) (Session, error) {
	var out Session
	err := s.exclusively(func() error {
		current, err := s.session(accountID)
		if err != nil {
			return err
		}
		history, err := s.history(accountID)
		if err != nil {
			return err
		}
		next, err := change(current, history)
		if err != nil {
			return err
		}
		out, err = s.saveSession(next)
		return err
	})
	return out, err
}

func (s *Store) ResolveItem(l LedgerState, itemID string, in ResolutionInput) (Session, error) {
	return s.update(l.Account.ID, func(current Session, history History) (Session, error) {
		names, err := s.nicknames()
		if err != nil {
			return Session{}, err
		}
		return current.resolve(itemID, in, l, history, names)
	})
}

func (s *Store) RefreshSession(l LedgerState) (Session, error) {
	return s.update(l.Account.ID, func(current Session, history History) (Session, error) {
		return current.refresh(l, history)
	})
}

func (s *Store) CommitSession(written Session, now time.Time) error {
	return s.WithLock(func(l LockedStore) error { return l.CommitSession(written, now) })
}

func (l LockedStore) CommitSession(written Session, now time.Time) error {
	s := l.store
	current, err := s.session(written.AccountID)
	if err != nil {
		return err
	}
	if !current.sameRevision(written) {
		return ErrSessionConflict
	}
	if slices.ContainsFunc(current.Items, func(it SessionItem) bool { return it.Status == StatusPending }) {
		return ErrPendingItems
	}
	history, err := s.history(current.AccountID)
	if err != nil {
		return err
	}
	if err := s.writeJSON(accountFile(historyDir, current.AccountID), history.with(current, now)); err != nil {
		return err
	}
	return s.remove(accountFile(sessionsDir, current.AccountID))
}

func (s *Store) AbortSession(accountID string) error {
	name := accountFile(sessionsDir, accountID)
	return s.exclusively(func() error {
		raw, err := s.read(name)
		if errors.Is(err, fs.ErrNotExist) {
			return ErrSessionNotFound
		}
		if err != nil {
			return err
		}
		var owner struct {
			Env       Env    `json:"env"`
			AccountID string `json:"account_id"`
		}
		if json.Unmarshal(raw, &owner) == nil && (owner.AccountID != accountID || owner.Env != s.env) {
			return fmt.Errorf("本機對帳檔案 %s 屬於別的付款帳戶或環境，沒有刪除", name)
		}
		return s.remove(name)
	})
}

var errPasswordMismatch = errors.New("本機保存的密碼不屬於這個設定檔的付款帳戶，要重新保存密碼")

type PasswordStore struct {
	store  *Store
	sealer dpapi.Sealer
}

type passwordsJSON struct {
	SchemaVersion int               `json:"schema_version"`
	Env           Env               `json:"env"`
	Passwords     map[string][]byte `json:"passwords"`
}

type sealedPassword struct {
	Env       Env    `json:"env"`
	ProfileID string `json:"profile_id"`
	AccountID string `json:"account_id"`
	Password  string `json:"password"`
}

func (s *Store) passwords() (map[string][]byte, error) {
	raw, err := s.read(passwordsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string][]byte{}, nil
	}
	if err != nil {
		return nil, err
	}
	in := passwordsJSON{}
	if err := s.decode(passwordsFile, raw, &in); err != nil {
		return nil, err
	}
	if in.Passwords == nil {
		in.Passwords = map[string][]byte{}
	}
	return in.Passwords, s.checkFile(passwordsFile, in.SchemaVersion, in.Env)
}

func (s *Store) savePasswords(passwords map[string][]byte) error {
	return s.writeJSON(passwordsFile, passwordsJSON{SchemaVersion: schemaVersion, Env: s.env, Passwords: passwords})
}

func (s *Store) deletePassword(profileID string) error {
	passwords, err := s.passwords()
	if err != nil {
		return err
	}
	if _, ok := passwords[profileID]; !ok {
		return ErrPasswordNotFound
	}
	delete(passwords, profileID)
	return s.savePasswords(passwords)
}

func (s *Store) dropPassword(profileID string) error {
	if err := s.deletePassword(profileID); !errors.Is(err, ErrPasswordNotFound) {
		return err
	}
	return nil
}

func NewPasswordStore(s *Store, sealer dpapi.Sealer) (*PasswordStore, error) {
	if s == nil || sealer == nil {
		return nil, errors.New("密碼保存需要對帳資料目錄和密封方式")
	}
	return &PasswordStore{store: s, sealer: sealer}, nil
}

func (p *PasswordStore) Get(profileID string) (string, bool, error) {
	type stored struct {
		profile Profile
		sealed  []byte
	}
	found, err := locked(p.store, func() (stored, error) {
		profile, err := p.store.profile(profileID)
		if err != nil {
			return stored{}, err
		}
		passwords, err := p.store.passwords()
		return stored{profile, passwords[profileID]}, err
	})
	if err != nil || found.sealed == nil {
		return "", false, err
	}
	password, err := p.unseal(found.profile, found.sealed)
	return password, err == nil, err
}

func (p *PasswordStore) open(profileID string, sealed []byte) (sealedPassword, error) {
	raw, err := p.sealer.Open(sealed)
	if err != nil {
		return sealedPassword{}, fmt.Errorf("解開本機保存的密碼失敗：%w", err)
	}
	var in sealedPassword
	if decodeStrict(raw, &in) != nil || in.Env != p.store.env || in.ProfileID != profileID {
		return sealedPassword{}, errPasswordMismatch
	}
	return in, nil
}

func (p *PasswordStore) unseal(profile Profile, sealed []byte) (string, error) {
	in, err := p.open(profile.ID, sealed)
	if err != nil {
		return "", err
	}
	if in.AccountID != profile.AccountID {
		return "", errPasswordMismatch
	}
	return in.Password, nil
}

func (p *PasswordStore) Set(profileID, expectedAccountID, password string) error {
	if password == "" {
		return errors.New("密碼不得為空")
	}
	return p.store.exclusively(func() error {
		profile, err := p.store.profile(profileID)
		if err != nil {
			return err
		}
		if profile.AccountID != expectedAccountID {
			return fmt.Errorf("%w：設定檔 %q 的付款帳戶是 %q，不是 %q", ErrAccountMismatch, profileID, profile.AccountID, expectedAccountID)
		}
		passwords, err := p.store.passwords()
		if err != nil {
			return err
		}
		raw, err := json.Marshal(sealedPassword{Env: p.store.env, ProfileID: profileID, AccountID: profile.AccountID, Password: password})
		if err != nil {
			return err
		}
		if passwords[profileID], err = p.sealer.Seal(raw); err != nil {
			return fmt.Errorf("密封密碼失敗：%w", err)
		}
		return p.store.savePasswords(passwords)
	})
}

func (p *PasswordStore) Delete(profileID string) error {
	return p.store.exclusively(func() error { return p.store.deletePassword(profileID) })
}

type SavedPassword struct {
	ProfileID string
	AccountID string
	Usable    bool
}

func (p *PasswordStore) List() ([]SavedPassword, error) {
	return locked(p.store, func() ([]SavedPassword, error) {
		passwords, err := p.store.passwords()
		if err != nil {
			return nil, err
		}
		profiles, err := p.store.profiles()
		if err != nil {
			return nil, err
		}
		var out []SavedPassword
		for id, sealed := range passwords {
			saved := SavedPassword{ProfileID: id}
			if at := slices.IndexFunc(profiles, func(profile Profile) bool { return profile.ID == id }); at >= 0 {
				_, err := p.unseal(profiles[at], sealed)
				saved.AccountID, saved.Usable = profiles[at].AccountID, err == nil
			} else if orphan, err := p.open(id, sealed); err == nil {
				saved.AccountID = orphan.AccountID
			}
			out = append(out, saved)
		}
		slices.SortFunc(out, func(a, b SavedPassword) int { return strings.Compare(a.ProfileID, b.ProfileID) })
		return out, nil
	})
}
