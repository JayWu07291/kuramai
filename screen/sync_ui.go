package screen

import (
	"errors"
	"fmt"
	"math"
	"net"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/sync"
	"github.com/egoist/mygo/ui"
)

func newSyncState() SyncState {
	return SyncState{
		Sync:          ui.NewSignal(SyncStatus{}),
		Snapshots:     ui.NewSignalFunc(SnapshotList{}, nil),
		PairError:     ui.NewSignal(""),
		PairText:      ui.NewSignal(""),
		Snapshot:      ui.NewSignal[*SnapshotSheet](nil),
		syncing:       ui.NewSignal(false),
		open:          ui.NewSignal(false),
		divergence:    ui.NewSignal(false),
		snapshotsOpen: ui.NewSignal(false),
		pair:          ui.NewSignal(PairNone),
		keyID:         ui.NewSignal(""),
		update:        ui.NewSignal(false),
	}
}

type PairCode struct {
	Creds          sync.Credentials
	ClearClipboard bool
	OK             bool
}

func IsPairCode(text string) bool { return strings.HasPrefix(strings.TrimSpace(text), sync.PairPrefix) }

var syncErrors = []struct {
	err  error
	text string
}{
	{sync.ErrAuthFailed, "雲端拒絕這組憑證（403）"},
	{sync.ErrObjectNotFound, "雲端找不到這份快照"},
	{sync.ErrCorruptSnapshot, "快照損壞，或金鑰解不開"},
	{sync.ErrCorruptRecoveryKey, "復原金鑰不完整"},
	{sync.ErrPreconditionFailed, "雲端剛有新的版本，請再試一次"},
	{sync.ErrNotPaired, "還沒有配對雲端同步"},
	{sync.ErrUnsupportedUserVersion, "雲端帳本要用新版 APP 開啟"},
	{sync.ErrStateUnknown, "讀不到同步狀態"},
}

func SyncErrorText(err error) string {
	for _, e := range syncErrors {
		if errors.Is(err, e.err) {
			return e.text
		}
	}
	var network net.Error
	if errors.As(err, &network) {
		return "連不上雲端"
	}
	return errorText(err)
}

func syncErrorMessage(msg string) string {
	for _, e := range syncErrors {
		if strings.Contains(msg, e.err.Error()) {
			return e.text
		}
	}
	return msg
}

func EnvName(env string) string {
	if env == "prod" {
		return "正式"
	}
	return "測試"
}

func otherEnv(env string) string {
	if env == "prod" {
		return "test"
	}
	return "prod"
}

func (a *App) ReadPairCode(text, clipboard, channel string) PairCode {
	code := PairCode{ClearClipboard: IsPairCode(clipboard)}
	text = strings.TrimSpace(text)
	creds, err := sync.DecodePair(text, channel)
	switch {
	case err == nil:
		code.Creds, code.OK = creds, true
		a.SyncState.PairError.Set("")
	case text == "":
		a.SyncState.PairError.Set("剪貼簿裡沒有配對碼")
	case !strings.HasPrefix(text, sync.PairPrefix):
		a.SyncState.PairError.Set("這不是配對碼：配對碼以 " + sync.PairPrefix + " 開頭")
	case errors.Is(err, sync.ErrEnvMismatch):
		a.SyncState.PairError.Set("環境不符：這是" + EnvName(otherEnv(channel)) + "環境的配對碼，這支 APP 是" + EnvName(channel) + "環境")
	default:
		a.SyncState.PairError.Set("配對碼不完整，請在電腦重新複製")
	}
	return code
}

type SyncAlert int

const (
	AlertNone SyncAlert = iota
	AlertAuth
	AlertDiverged
	AlertUpdate
	AlertUnknown
)

type SyncAlertText struct{ Summary, Badge, Detail, Banner, Action, Button string }

func (s SyncAlert) Text() SyncAlertText {
	switch s {
	case AlertUnknown:
		return SyncAlertText{Summary: "同步狀態不明", Badge: "狀態不明", Detail: "本機照常可以記帳，暫時無法同步。", Banner: "讀不到同步狀態", Action: "重試", Button: "重試"}
	case AlertAuth:
		return SyncAlertText{Summary: "憑證已失效", Badge: "憑證已失效", Detail: "憑證已失效，請重新配對。本機照常可以記帳。", Banner: "憑證已失效，請重新配對", Action: "重新配對", Button: "重新配對"}
	case AlertDiverged:
		return SyncAlertText{Summary: "版本分歧", Badge: "版本分歧", Detail: "雲端和本機的版本分歧，請選一邊。", Banner: "雲端與本機版本分歧", Action: "處理", Button: "處理版本分歧"}
	case AlertUpdate:
		return SyncAlertText{Summary: "要更新 APP", Badge: "要更新 APP", Banner: "雲端帳本要用新版 APP 開啟", Action: "更新"}
	}
	return SyncAlertText{}
}

type PairMode int

const (
	PairNone PairMode = iota
	PairCamera
	PairPaste
)

func (a *App) OpenSync()       { a.SyncState.open.Set(true) }
func (a *App) CloseSync()      { a.SyncState.open.Set(false) }
func (a *App) SyncOpen() bool  { return a.SyncState.open.Get() }
func (a *App) OpenDivergence() { a.SyncState.divergence.Set(true) }
func (a *App) CloseDivergence() {
	a.SyncState.divergence.Set(false)
}

func (a *App) DivergenceOpen() bool {
	return a.SyncState.divergence.Get() && a.SyncAlert() == AlertDiverged
}

func (a *App) OpenSnapshots() { a.SyncState.snapshotsOpen.Set(true) }

func (a *App) CloseSnapshots() {
	a.SyncState.Snapshot.Set(nil)
	a.SyncState.snapshotsOpen.Set(false)
}

func (a *App) SnapshotsOpen() bool {
	return a.SyncState.snapshotsOpen.Get() && a.SyncState.Sync.Get().Paired()
}

func (a *App) OpenPairing(m PairMode) {
	a.SyncState.PairError.Set("")
	a.SyncState.pair.Set(m)
}

func (a *App) ClosePairing() {
	a.SyncState.PairError.Set("")
	a.SyncState.PairText.Set("")
	a.SyncState.pair.Set(PairNone)
}

func (a *App) Pairing() PairMode { return a.SyncState.pair.Get() }

func (a *App) SetSyncKey(keyID string) { a.SyncState.keyID.Set(keyID) }

func (a *App) SyncKey() string { return a.SyncState.keyID.Get() }

func (a *App) SyncedSeq() string {
	st := a.SyncState.Sync.Get()
	switch {
	case st.Unknown():
		return "未知"
	case st.State.SyncedSeq == 0:
		return "還沒有上傳"
	}
	return SeqLabel(st.State.SyncedSeq)
}

func (a *App) PendingUploads() string {
	st := a.SyncState.Sync.Get()
	switch {
	case st.Unknown() || st.PendingUnknown:
		return "未知"
	case st.Pending > 0:
		return fmt.Sprintf("%d 筆", st.Pending)
	}
	return ""
}

func (a *App) SyncUnpaired() bool {
	return a.SyncState.Sync.Get().Pairing == PairingNone
}

func (a *App) SetSyncing(on bool) { a.SyncState.syncing.Set(on) }

func (a *App) Syncing() bool { return a.SyncState.syncing.Get() }

func (s SyncStatus) alert() SyncAlert {
	if s.Unknown() {
		return AlertUnknown
	}
	if !s.Paired() {
		return AlertNone
	}
	switch s.State.Status {
	case sync.StatusAuthFailed403:
		return AlertAuth
	case sync.StatusDiverged:
		return AlertDiverged
	}
	return AlertNone
}

func (a *App) SyncAlert() SyncAlert {
	st := a.SyncState.Sync.Get()
	if alert := st.alert(); alert != AlertNone || !st.Paired() || !a.SyncState.update.Get() {
		return alert
	}
	return AlertUpdate
}

func (a *App) SetNeedsUpdate(on bool) { a.SyncState.update.Set(on) }

func (a *App) NeedsUpdate() bool { return a.SyncState.update.Get() }

func (a *App) RetrySnapshots() {
	l := a.SyncState.Snapshots.Peek()
	l.Loading = true
	a.SyncState.Snapshots.Set(l)
}

var taipei = time.FixedZone("Asia/Taipei", 8*60*60)

func (a *App) syncTime(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return "尚未同步"
	}
	t = t.In(taipei)
	clock := t.Format("15:04")
	switch day := t.Format(time.DateOnly); {
	case day == a.today.Get():
		return "今天 " + clock
	case day[:4] == a.today.Get()[:4]:
		return fmt.Sprintf("%d/%d %s", int(t.Month()), t.Day(), clock)
	}
	return fmt.Sprintf("%d/%d/%d %s", t.Year(), int(t.Month()), t.Day(), clock)
}

func (a *App) LastSync() string { return a.syncTime(a.SyncState.Sync.Get().State.LastSyncAt) }

func (a *App) SyncSummary() string {
	st := a.SyncState.Sync.Get()
	alert := a.SyncAlert()
	switch {
	case alert != AlertNone:
		return alert.Text().Summary
	case !st.Paired():
		return "未配對"
	case a.SyncState.syncing.Get():
		return "同步中…"
	case st.Pending > 0:
		return fmt.Sprintf("%d 筆待上傳", st.Pending)
	}
	return a.syncTime(st.State.LastSyncAt)
}

type SyncBanner struct {
	Text, Action string
	Alert        SyncAlert
}

func (a *App) SyncBanner() SyncBanner {
	st := a.SyncState.Sync.Get()
	alert := a.SyncAlert()
	switch {
	case alert != AlertNone:
		text := alert.Text()
		return SyncBanner{Text: text.Banner, Action: text.Action, Alert: alert}
	case !st.Paired() || a.online.Get():
		return SyncBanner{}
	case st.Pending > 0:
		return SyncBanner{Text: fmt.Sprintf("沒有網路・%d 筆待上傳", st.Pending)}
	}
	return SyncBanner{Text: "沒有網路"}
}

func SeqLabel(seq uint64) string { return fmt.Sprintf("#%06d", seq) }

func sizeLabel(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1f MB", math.Floor(float64(n)/100_000)/10)
	case n >= 1_000:
		return fmt.Sprintf("%d KB", n/1_000)
	}
	return fmt.Sprintf("%d B", n)
}

type SnapshotRow struct {
	Seq           uint64
	Title, Detail string
	Current       bool
}

func (a *App) SnapshotRows() []SnapshotRow {
	synced := a.SyncState.Sync.Get().State.SyncedSeq
	list := a.SyncState.Snapshots.Get().List
	rows := make([]SnapshotRow, 0, len(list))
	for _, s := range list {
		rows = append(rows, SnapshotRow{Seq: s.Seq, Title: SeqLabel(s.Seq), Current: s.Seq == synced,
			Detail: a.syncTime(s.LastModified.UTC().Format(time.RFC3339)) + "・" + sizeLabel(s.Size)})
	}
	return rows
}

type SnapshotStage int

const (
	SnapshotLoading SnapshotStage = iota
	SnapshotReady
	SnapshotNeedsKey
	SnapshotTooNew
	SnapshotFailed
)

type Fact struct{ Name, Value string }

type SnapshotSheet struct {
	Summary sync.SnapshotSummary
	Stage   *ui.Signal[SnapshotStage]
	KeyText *ui.Signal[string]
	Error   *ui.Signal[string]
	Busy    *ui.Signal[bool]
	preview *ui.Signal[sync.SnapshotPreview]
	key     string
	app     *App
}

func (a *App) PickSnapshot(sum sync.SnapshotSummary) {
	a.SyncState.Snapshot.Set(&SnapshotSheet{
		Summary: sum,
		Stage:   ui.NewSignal(SnapshotLoading),
		KeyText: ui.NewSignal(""),
		Error:   ui.NewSignal(""),
		Busy:    ui.NewSignal(false),
		preview: ui.NewSignalFunc(sync.SnapshotPreview{SnapshotSummary: sum}, nil),
		app:     a,
	})
}

func (a *App) CloseSnapshot() { a.SyncState.Snapshot.Set(nil) }

func (sh *SnapshotSheet) Title() string { return "快照 " + SeqLabel(sh.Summary.Seq) }

func (sh *SnapshotSheet) Key() string { return sh.key }

func (sh *SnapshotSheet) KeyID() string { return sh.preview.Get().KeyID }

func (sh *SnapshotSheet) Facts() []Fact {
	p := sh.preview.Get()
	facts := []Fact{
		{Name: "備份時間", Value: sh.app.syncTime(sh.Summary.LastModified.UTC().Format(time.RFC3339))},
		{Name: "交易筆數／大小", Value: sizeLabel(sh.Summary.Size)},
		{Name: "加密金鑰／格式", Value: "—"},
	}
	if sh.Stage.Get() == SnapshotReady {
		facts[1].Value = fmt.Sprintf("%d 筆・%s", p.TxCount, sizeLabel(sh.Summary.Size))
	}
	if p.KeyID != "" {
		facts[2].Value = p.KeyID
		if p.UserVersion > 0 {
			facts[2].Value += fmt.Sprintf("・v%d", p.UserVersion)
		}
	}
	return facts
}

func (sh *SnapshotSheet) KeyToTry() (string, bool) {
	text := strings.TrimSpace(sh.KeyText.Peek())
	if _, _, err := sync.DecodeRecoveryKey(text); err != nil {
		sh.Error.Set("復原金鑰不完整，請重新複製 " + sync.RecoveryKeyPrefix + " 開頭的整串文字")
		return "", false
	}
	sh.Error.Set("")
	return text, true
}

func (sh *SnapshotSheet) Inspected(key string, p sync.SnapshotPreview, err error) {
	var needs sync.ErrRecoveryKeyRequired
	sh.preview.Set(p)
	sh.Error.Set("")
	switch {
	case err == nil:
		sh.key = key
		sh.Stage.Set(SnapshotReady)
	case errors.As(err, &needs):
		if key != "" {
			sh.Error.Set("這把復原金鑰不是這份快照的，要金鑰 " + needs.KeyID)
		}
		sh.Stage.Set(SnapshotNeedsKey)
	case errors.Is(err, sync.ErrUnsupportedUserVersion):
		sh.Stage.Set(SnapshotTooNew)
	default:
		sh.Error.Set(SyncErrorText(err))
		sh.Stage.Set(SnapshotFailed)
	}
}

type DivergenceView struct {
	Remote, RemoteDetail string
	Local, LocalDetail   string
	Next                 string
	First                bool
}

func (a *App) Divergence() DivergenceView {
	st := a.SyncState.Sync.Get()
	info := st.State.Divergence
	if info == nil {
		return DivergenceView{}
	}
	d := DivergenceView{Remote: SeqLabel(info.RemoteSeq), Next: SeqLabel(info.RemoteSeq + 1), First: info.LocalSeq == 0,
		Local: "基於 " + SeqLabel(info.LocalSeq), LocalDetail: fmt.Sprintf("%d 筆交易", info.LocalTxCount)}
	if d.First {
		d.Local = "沒有同步過"
	}
	if st.Pending > 0 {
		d.LocalDetail += fmt.Sprintf("，%d 筆還沒上傳", st.Pending)
	}
	if info.PreviewError != "" {
		d.RemoteDetail = "讀不到雲端的摘要：" + syncErrorMessage(info.PreviewError)
	} else {
		p := info.RemotePreview
		d.RemoteDetail = fmt.Sprintf("%d 筆交易・%s 上傳", p.TxCount, a.syncTime(p.LastModified.UTC().Format(time.RFC3339)))
	}
	return d
}
