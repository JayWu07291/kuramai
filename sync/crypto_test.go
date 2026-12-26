package sync

import (
	"bytes"
	"crypto/rand"
	"errors"
	"testing"
)

func testKey(t *testing.T) (string, []byte) {
	t.Helper()
	id, key, err := NewSnapshotKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return id, key
}

func TestASealedSnapshotOpensBackToTheSameBytes(t *testing.T) {
	t.Parallel()
	id, key := testKey(t)
	raw := bytes.Repeat([]byte("SQLite format 3 page "), 500)
	blob, err := SealSnapshot(raw, id, key, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if string(blob[:4]) != "KRM1" || blob[4] != 1 {
		t.Errorf("檔頭是 %q %d，要 KRM1 和 1", blob[:4], blob[4])
	}
	got, gotID, err := OpenSnapshot(blob, map[string][]byte{id: key})
	if err != nil || gotID != id || !bytes.Equal(got, raw) {
		t.Fatalf("解封得到 %d bytes、key_id %s（%v），要 %d bytes 和 %s", len(got), gotID, err, len(raw), id)
	}
}

func TestPeekKeyIDReadsTheKeyIDWithoutAKey(t *testing.T) {
	t.Parallel()
	id, key := testKey(t)
	blob, err := SealSnapshot([]byte("db"), id, key, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := PeekKeyID(blob); err != nil || got != id {
		t.Errorf("PeekKeyID 得到 %s（%v），要 %s", got, err, id)
	}
	if _, err := PeekKeyID([]byte("short")); !errors.Is(err, ErrCorruptSnapshot) {
		t.Errorf("太短的快照得到 %v，要 ErrCorruptSnapshot", err)
	}
}

func TestTamperingWithAnyHeaderOrBodyByteFailsToOpen(t *testing.T) {
	t.Parallel()
	id, key := testKey(t)
	other, otherKey := testKey(t)
	blob, err := SealSnapshot([]byte("ledger bytes"), id, key, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{4, 13, 24, 25, len(blob) - 1} {
		bad := bytes.Clone(blob)
		bad[i] ^= 0x01
		if _, _, err := OpenSnapshot(bad, map[string][]byte{id: key}); !errors.Is(err, ErrCorruptSnapshot) {
			t.Errorf("改第 %d byte 得到 %v，要 ErrCorruptSnapshot", i, err)
		}
	}
	swapped := bytes.Clone(blob)
	otherID, _ := decodeKeyID(other)
	copy(swapped[5:13], otherID)
	if _, _, err := OpenSnapshot(swapped, map[string][]byte{id: key, other: otherKey}); !errors.Is(err, ErrCorruptSnapshot) {
		t.Errorf("換掉檔頭 key_id 得到 %v，要 ErrCorruptSnapshot", err)
	}
}

func TestOpeningWithoutTheMatchingKeyAsksForTheRecoveryKey(t *testing.T) {
	t.Parallel()
	id, key := testKey(t)
	current, currentKey := testKey(t)
	blob, err := SealSnapshot([]byte("old"), id, key, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = OpenSnapshot(blob, map[string][]byte{current: currentKey})
	var need ErrRecoveryKeyRequired
	if !errors.As(err, &need) || need.KeyID != id {
		t.Fatalf("缺舊金鑰得到 %v，要 ErrRecoveryKeyRequired{%s}", err, id)
	}
	if got, _, err := OpenSnapshot(blob, map[string][]byte{current: currentKey, id: key}); err != nil || string(got) != "old" {
		t.Errorf("帶舊金鑰得到 %q（%v），要 old", got, err)
	}
}
