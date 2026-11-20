package screen

// Phase 是 APP 的登入階段。
type Phase int

const (
	// PhaseLogin：沒有登入資料，例如第一次打開或登出後。
	PhaseLogin Phase = iota
	// PhaseRelogin：refresh token 被拒，顯示「需要重新登入」。
	PhaseRelogin
	// PhaseReady：已登入。
	PhaseReady
)

// Tab 是已登入時底部的分頁。
type Tab int

const (
	TabAccounts Tab = iota
	TabSettings
)

// App 是整個 APP 的畫面狀態。版面只讀它；改它的方法都在 main thread 呼叫
// （背景工作的結果用平台的方式送回 main thread，iPhone 是 mygo.Window.Update）。
type App struct {
	Phase Phase
	Tab   Tab
	// AuthBusy 是登入或登出進行中：正在打開瀏覽器、換 token 或刪除登入資料。
	AuthBusy bool
	// AuthError 是上次登入或登出失敗的原因，空字串是沒有。
	AuthError string

	Accounts AccountsPage
}

// AccountsPage 是帳戶頁的狀態。
type AccountsPage struct {
	Loaded  bool
	Loading bool
	Content Accounts
	// Error 是上次讀取失敗的原因，空字串是沒有。失敗時保留上次讀到的內容。
	Error string
}

// New 建立畫面狀態。loggedIn 是登入套件有沒有登入資料。
func New(loggedIn bool) App {
	if loggedIn {
		return App{Phase: PhaseReady}
	}
	return App{Phase: PhaseLogin}
}

// AuthStarted 在開始登入、處理回呼或登出時呼叫。
func (a *App) AuthStarted() {
	a.AuthBusy, a.AuthError = true, ""
}

// BrowserOpened 在打開瀏覽器後呼叫：登入等回呼網址再繼續，使用者也可能不登入就回到 APP，
// 所以按鈕先恢復可按。失敗時 err 是原因。
func (a *App) BrowserOpened(err error) {
	a.authDone(err)
}

// LoginFinished 在處理完回呼時呼叫：成功時 err 是 nil。
func (a *App) LoginFinished(err error) {
	if a.authDone(err) {
		a.Phase, a.Tab = PhaseReady, TabAccounts
		a.Accounts = AccountsPage{}
	}
}

// LogoutFinished 在登出結束時呼叫：成功時清掉畫面上的帳戶資料，失敗時留在原畫面顯示原因。
func (a *App) LogoutFinished(err error) {
	if a.authDone(err) {
		*a = App{Phase: PhaseLogin}
	}
}

// authDone 結束登入或登出，回報是否成功。
func (a *App) authDone(err error) bool {
	a.AuthBusy = false
	if err != nil {
		a.AuthError = err.Error()
		return false
	}
	a.AuthError = ""
	return true
}

// NeedsRead 回報帳戶頁是不是還沒讀過：沒有內容、沒在讀，也沒有失敗。失敗後由使用者按「重新讀取」。
func (p AccountsPage) NeedsRead() bool { return !p.Loaded && !p.Loading && p.Error == "" }

// AccountsLoading 在開始讀帳戶頁時呼叫。
func (a *App) AccountsLoading() { a.Accounts.Loading = true }

// AccountsRead 在讀完帳戶頁時呼叫。需要重新登入時，APP 轉到「需要重新登入」。
// 不在已登入階段時（讀取中登出了）丟掉結果。
func (a *App) AccountsRead(acc Accounts, err error) {
	if a.Phase != PhaseReady {
		return
	}
	a.Accounts.Loading = false
	switch {
	case IsLoginRequired(err):
		a.Phase = PhaseRelogin
	case err != nil:
		a.Accounts.Error = err.Error()
	default:
		a.Accounts = AccountsPage{Loaded: true, Content: acc}
	}
}
