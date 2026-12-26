package sync

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
)

type failingCreds struct{ err error }

func (f failingCreds) Load(string) (Credentials, error) { return Credentials{}, f.err }
func (f failingCreds) Save(Credentials) error           { return f.err }
func (f failingCreds) Delete(string) error              { return f.err }

func TestAMissingStateFileStartsTheFirstSync(t *testing.T) {
	t.Parallel()
	d := newWorld(t).device("phone")
	if st, err := d.coord.State(); err != nil || st.Status != StatusNone || st.SyncedSeq != 0 {
		t.Errorf("沒有狀態檔時得到 %+v（%v），要從頭同步", st, err)
	}
}

func TestACorruptStateFileIsKeptAndStopsEverySyncOperation(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.paired("phone")
	d.store.commit()
	const broken = `{"synced_seq": 4, "synced_le`
	if err := os.WriteFile(d.state, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(w.srv.Requests())
	_, stateErr := d.coord.State()
	_, pullErr := d.coord.Pull(bg)
	_, pushErr := d.coord.Push(bg)
	_, pairErr := d.coord.Pair(bg, w.cfg)
	for name, err := range map[string]error{"讀取狀態": stateErr, "拉取": pullErr, "上傳": pushErr, "配對": pairErr} {
		if !errors.Is(err, ErrStateUnknown) {
			t.Errorf("狀態檔損壞時%s回 %v，要 ErrStateUnknown", name, err)
		}
	}
	d.coord.CleanupIfDue(bg)
	if n := len(w.srv.Requests()); n != before {
		t.Errorf("狀態不明時還是連了雲端 %d 次", n-before)
	}
	if raw, err := os.ReadFile(d.state); err != nil || string(raw) != broken {
		t.Errorf("損壞的狀態檔變成 %q（%v），要原樣保留", raw, err)
	}
}

func TestUnreadableCredentialsAreNotReportedAsUnpaired(t *testing.T) {
	t.Parallel()
	locked := errors.New("keychain locked")
	d := newWorld(t).device("phone")
	for _, c := range []struct {
		load    error
		unknown bool
	}{{ErrNotPaired, false}, {locked, true}} {
		coord := NewCoordinator(CoordinatorConfig{Env: "test", Store: d.store, Creds: failingCreds{c.load}, StateFile: d.state, MaxUserVersion: 1})
		_, err := coord.Pull(bg)
		if !errors.Is(err, c.load) || errors.Is(err, ErrStateUnknown) != c.unknown {
			t.Errorf("憑證讀取回 %v 時，拉取回 %v", c.load, err)
		}
	}
}

type afterPut struct {
	S3Client
	then func()
}

func (c afterPut) PutObjectIfNoneMatch(ctx context.Context, key string, body []byte) error {
	err := c.S3Client.PutObjectIfNoneMatch(ctx, key, body)
	c.then()
	return err
}

func pairedWithPutHook(t *testing.T) (*world, *device, *func()) {
	t.Helper()
	w := newWorld(t)
	d := w.device("phone")
	hook := func() {}
	d.coord = NewCoordinator(CoordinatorConfig{Env: "test", Store: d.store, Creds: d.creds, StateFile: d.state, MaxUserVersion: 1,
		S3Factory: func(cfg S3Config) S3Client {
			return afterPut{S3Client: NewS3Client(cfg), then: func() { hook() }}
		}})
	if _, err := d.coord.Pair(bg, w.cfg); err != nil {
		t.Fatal(err)
	}
	return w, d, &hook
}

func writeRaw(t *testing.T, path, raw string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
}

func stateJSON(t *testing.T, st SyncState) string {
	t.Helper()
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestAStateFileCorruptedDuringAnUploadIsKeptUntilItRecovers(t *testing.T) {
	t.Parallel()
	w, d, hook := pairedWithPutHook(t)
	d.store.commit()
	mustPush(t, d)
	healthy, err := os.ReadFile(d.state)
	if err != nil {
		t.Fatal(err)
	}
	const broken = `{"synced_seq": 1, "synced_le`
	d.store.commit()
	*hook = func() { writeRaw(t, d.state, broken) }
	res, err := d.coord.Push(bg)
	if !res.Uploaded || res.Seq != 2 || !errors.Is(err, ErrStateUnknown) {
		t.Fatalf("上傳期間狀態檔損壞得到 %+v（%v），要回報已上傳且狀態不明", res, err)
	}
	if raw, err := os.ReadFile(d.state); err != nil || string(raw) != broken {
		t.Errorf("損壞的狀態檔變成 %q（%v），要原樣保留", raw, err)
	}
	if _, err := d.coord.State(); !errors.Is(err, ErrStateUnknown) {
		t.Errorf("狀態檔還損壞時讀取狀態回 %v，要 ErrStateUnknown", err)
	}

	*hook = func() {}
	writeRaw(t, d.state, string(healthy))
	before := len(w.srv.Requests())
	if res, err := d.coord.Push(bg); err != nil || res.Uploaded || res.Seq != 2 {
		t.Errorf("還原上傳前的狀態檔後再上傳得到 %+v（%v），要接上已上傳的 2 號快照", res, err)
	}
	if n := len(w.srv.Requests()); n != before {
		t.Errorf("同一份帳本又送了 %d 次請求", n-before)
	}
}

func TestAnUnsavedCursorNeverReplacesANewerStateFile(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		seq          uint64
		version      int64
		keepsUnsaved bool
	}{
		{"上傳前的狀態", 1, 1, true},
		{"同一串裡更舊的狀態", 0, 0, true},
		{"序號較新", 5, 9, false},
		{"序號相同但帳本版號較新", 2, 9, false},
		{"序號較舊但帳本版號較新", 1, 9, false},
		{"序號較新但帳本版號較舊", 5, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, d, hook := pairedWithPutHook(t)
			d.store.commit()
			mustPush(t, d)
			d.store.commit()
			*hook = func() { writeRaw(t, d.state, "{") }
			if _, err := d.coord.Push(bg); !errors.Is(err, ErrStateUnknown) {
				t.Fatalf("上傳期間狀態檔損壞回 %v，要 ErrStateUnknown", err)
			}
			writeRaw(t, d.state, stateJSON(t, SyncState{SyncedSeq: tc.seq, SyncedLedgerVersion: tc.version, Status: StatusNone}))
			wantSeq, wantVersion := tc.seq, tc.version
			if tc.keepsUnsaved {
				wantSeq, wantVersion = 2, 2
			}
			for _, coord := range []*Coordinator{d.coord, NewCoordinator(d.coord.cfg)} {
				if st, err := coord.State(); err != nil || st.SyncedSeq != wantSeq || st.SyncedLedgerVersion != wantVersion {
					t.Errorf("恢復後狀態是 %+v（%v），要序號 %d、帳本版號 %d", st, err, wantSeq, wantVersion)
				}
			}
		})
	}
}

func TestANewerStateWrittenDuringAnUploadIsNotOverwritten(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		seq     uint64
		version int64
	}{
		{"序號較新", 5, 9},
		{"序號相同但帳本版號較新", 2, 9},
		{"序號較新但帳本版號較舊", 5, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, d, hook := pairedWithPutHook(t)
			d.store.commit()
			mustPush(t, d)
			d.store.commit()
			newer := stateJSON(t, SyncState{SyncedSeq: tc.seq, SyncedLedgerVersion: tc.version, Status: StatusNone})
			*hook = func() { writeRaw(t, d.state, newer) }
			res, err := d.coord.Push(bg)
			if !res.Uploaded || !errors.Is(err, ErrStateUnknown) {
				t.Errorf("上傳期間狀態檔換成較新的游標得到 %+v（%v），要回報已上傳且狀態不明", res, err)
			}
			if raw, err := os.ReadFile(d.state); err != nil || string(raw) != newer {
				t.Errorf("較新的狀態檔變成 %q（%v），要原樣保留", raw, err)
			}
			if st := state(t, d); st.SyncedSeq != tc.seq || st.SyncedLedgerVersion != tc.version {
				t.Errorf("之後讀到的狀態是 %+v，要序號 %d、帳本版號 %d", st, tc.seq, tc.version)
			}
		})
	}
}

func TestADivergenceRecordedAtTheSameCursorIsKept(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		duringUpload func(diverged string) string
	}{
		{"狀態檔損壞後換成分歧", func(string) string { return "{" }},
		{"上傳期間換成分歧", func(diverged string) string { return diverged }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, d, hook := pairedWithPutHook(t)
			d.store.commit()
			mustPush(t, d)
			diverged := stateJSON(t, SyncState{SyncedSeq: 1, SyncedLedgerVersion: 1, Status: StatusDiverged,
				Divergence: &DivergenceInfo{LocalSeq: 1, RemoteSeq: 7}})
			d.store.commit()
			*hook = func() { writeRaw(t, d.state, tc.duringUpload(diverged)) }
			if res, err := d.coord.Push(bg); !res.Uploaded || !errors.Is(err, ErrStateUnknown) {
				t.Fatalf("上傳得到 %+v（%v），要回報已上傳且狀態不明", res, err)
			}
			*hook = func() {}
			writeRaw(t, d.state, diverged)
			for range 2 {
				if st, err := d.coord.State(); err != nil || st.Status != StatusDiverged || st.SyncedSeq != 1 || st.Divergence == nil || st.Divergence.RemoteSeq != 7 {
					t.Errorf("讀到的狀態是 %+v（%v），要保留 7 號快照的版本分歧", st, err)
				}
			}
			if raw, err := os.ReadFile(d.state); err != nil || string(raw) != diverged {
				t.Errorf("分歧的狀態檔變成 %q（%v），要原樣保留", raw, err)
			}
			if _, err := d.coord.Push(bg); !errors.Is(err, ErrDiverged) {
				t.Errorf("有版本分歧時上傳回 %v，要 ErrDiverged", err)
			}
		})
	}
}

func TestAnUploadWhoseStateWasNotSavedIsNotSentAgain(t *testing.T) {
	t.Parallel()
	w, d, hook := pairedWithPutHook(t)
	d.store.commit()
	*hook = func() {
		if err := os.Mkdir(d.state, 0o700); err != nil {
			t.Error(err)
		}
	}
	res, err := d.coord.Push(bg)
	if !res.Uploaded || !errors.Is(err, ErrStateUnknown) {
		t.Fatalf("上傳後存不了狀態得到 %+v（%v），要回報已上傳且狀態不明", res, err)
	}
	*hook = func() {}
	before := len(w.srv.Requests())
	if _, err := d.coord.Push(bg); !errors.Is(err, ErrStateUnknown) {
		t.Errorf("狀態還存不了時再上傳回 %v，要 ErrStateUnknown", err)
	}
	if err := os.Remove(d.state); err != nil {
		t.Fatal(err)
	}
	if res, err := d.coord.Push(bg); err != nil || res.Uploaded {
		t.Errorf("狀態恢復後再上傳得到 %+v（%v），同一份帳本不該再送一次", res, err)
	}
	if n := len(w.srv.Requests()); n != before {
		t.Errorf("同一份帳本又送了 %d 次請求", n-before)
	}
	d.store.commit()
	if res, err := d.coord.Push(bg); err != nil || res.Seq != 2 {
		t.Errorf("之後的修改上傳得到 %+v（%v），要接著上傳 2 號快照", res, err)
	}
}

func TestUnpairingForgetsAStateThatWasNeverSaved(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.paired("phone")
	d.store.commit()
	if err := os.Mkdir(d.state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := d.coord.saveState(SyncState{SyncedSeq: 9, Status: StatusNone}); err == nil {
		t.Fatal("狀態檔位置被占用還是存成了")
	}
	if err := d.coord.Unpair(); err != nil {
		t.Fatal(err)
	}
	if st, err := d.coord.State(); err != nil || st.SyncedSeq != 0 {
		t.Errorf("解除配對後狀態 %+v（%v），要從頭開始", st, err)
	}
}
