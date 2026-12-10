package probe

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestSQLitePassesOnAFreshDirectory(t *testing.T) {
	r := SQLite(context.Background(), t.TempDir())
	if r.Status != Passed {
		t.Fatalf("SQLite() = %+v; want OK", r)
	}
}

func TestSQLiteLeavesNoFilesBehind(t *testing.T) {
	dir := t.TempDir()
	SQLite(context.Background(), dir)
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("SQLite left %v", left)
	}
}

func TestSQLitePassesAgainOnTheSameDirectory(t *testing.T) {
	dir := t.TempDir()
	SQLite(context.Background(), dir)
	if r := SQLite(context.Background(), dir); r.Status != Passed {
		t.Fatalf("second SQLite() = %+v; want OK", r)
	}
}

type keychain map[string][]byte

func (k keychain) Set(key string, v []byte) error { k[key] = append([]byte(nil), v...); return nil }

func (k keychain) Get(key string) ([]byte, error) {
	v, ok := k[key]
	if !ok {
		return nil, mygo.ErrSecretNotFound
	}
	return v, nil
}

func (k keychain) Delete(key string) error { delete(k, key); return nil }

type noKeychain struct{}

func (noKeychain) Set(string, []byte) error   { return errors.ErrUnsupported }
func (noKeychain) Get(string) ([]byte, error) { return nil, errors.ErrUnsupported }
func (noKeychain) Delete(string) error        { return errors.ErrUnsupported }

func TestSecretsPassesWhenTheStoreKeepsAndForgetsTheValue(t *testing.T) {
	k := keychain{}
	if r := Secrets(k); r.Status != Passed {
		t.Fatalf("Secrets() = %+v; want OK", r)
	}
	if len(k) != 0 {
		t.Errorf("probe left %v in the store", k)
	}
}

func TestSecretsUnsupportedSaysTheSwiftKeychainWrapperIsNeeded(t *testing.T) {
	r := Secrets(noKeychain{})
	if r.Status != Failed || !strings.Contains(r.Detail, "ErrUnsupported") || !strings.Contains(r.Detail, "Keychain wrapper") {
		t.Fatalf("Secrets() = %+v; want a failure naming ErrUnsupported and the Keychain wrapper", r)
	}
}

type clipboard struct {
	text     string
	keepText bool
}

func (c *clipboard) WriteText(s string) { c.text = s }
func (c *clipboard) ReadText() string   { return c.text }
func (c *clipboard) Clear() {
	if !c.keepText {
		c.text = ""
	}
}

func TestClipboardPassesWhenClearEmptiesIt(t *testing.T) {
	if r := Clipboard(&clipboard{}); r.Status != Passed {
		t.Fatalf("Clipboard() = %+v; want OK", r)
	}
}

func TestClipboardFailsWhenClearLeavesTheText(t *testing.T) {
	if r := Clipboard(&clipboard{keepText: true}); r.Status != Failed {
		t.Fatalf("Clipboard() = %+v; want a failure", r)
	}
}

type forgetfulKeychain struct{ keychain }

func (forgetfulKeychain) Get(string) ([]byte, error) { return nil, errors.New("locked") }

func TestSecretsRemovesTheValueWhenReadingFails(t *testing.T) {
	k := forgetfulKeychain{keychain{}}
	if r := Secrets(k); r.Status != Failed {
		t.Fatalf("Secrets() = %+v; want a failure", r)
	}
	if len(k.keychain) != 0 {
		t.Errorf("probe left %v in the store", k.keychain)
	}
}

type backupFlags struct {
	ignore   bool
	excluded map[string]bool
}

func (b *backupFlags) ExcludeFromBackup(path string) error {
	if !b.ignore {
		b.excluded[path] = true
	}
	return nil
}

func (b *backupFlags) IsExcludedFromBackup(path string) (bool, error) { return b.excluded[path], nil }

func TestBackupPassesWhenTheFlagReadsBackTrue(t *testing.T) {
	if r := Backup(&backupFlags{excluded: map[string]bool{}}, t.TempDir()); r.Status != Passed {
		t.Fatalf("Backup() = %+v; want Passed", r)
	}
}

func TestBackupFailsWhenTheFlagDoesNotStick(t *testing.T) {
	if r := Backup(&backupFlags{ignore: true, excluded: map[string]bool{}}, t.TempDir()); r.Status != Failed {
		t.Fatalf("Backup() = %+v; want Failed", r)
	}
}
