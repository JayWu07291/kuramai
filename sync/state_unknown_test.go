package sync

import (
	"context"
	"errors"
	"os"
	"testing"
)

type failingCreds struct{ err error }

func (f failingCreds) Load(string) (Credentials, error) { return Credentials{}, f.err }
func (f failingCreds) Save(Credentials) error           { return f.err }
func (f failingCreds) Delete(string) error              { return f.err }

func TestAMissingStateFileStartsTheFirstSync(t *testing.T) {
	d := newWorld(t).device("phone")
	if st, err := d.coord.State(); err != nil || st.Status != StatusNone || st.SyncedSeq != 0 {
		t.Errorf("沒有狀態檔時得到 %+v（%v），要從頭同步", st, err)
	}
}

func TestACorruptStateFileIsKeptAndStopsEverySyncOperation(t *testing.T) {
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

func TestAnUploadWhoseStateWasNotSavedIsNotSentAgain(t *testing.T) {
	w := newWorld(t)
	d := w.device("phone")
	blockState := func() {}
	d.coord = NewCoordinator(CoordinatorConfig{Env: "test", Store: d.store, Creds: d.creds, StateFile: d.state, MaxUserVersion: 1,
		S3Factory: func(cfg S3Config) S3Client {
			return afterPut{S3Client: NewS3Client(cfg), then: func() { blockState() }}
		}})
	if _, err := d.coord.Pair(bg, w.cfg); err != nil {
		t.Fatal(err)
	}
	d.store.commit()
	blockState = func() {
		if err := os.Mkdir(d.state, 0o700); err != nil {
			t.Error(err)
		}
	}
	res, err := d.coord.Push(bg)
	if !res.Uploaded || !errors.Is(err, ErrStateUnknown) {
		t.Fatalf("上傳後存不了狀態得到 %+v（%v），要回報已上傳且狀態不明", res, err)
	}
	blockState = func() {}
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
