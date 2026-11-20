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
	// LoggingIn 是登入進行中：瀏覽器已打開，或正在換 token。
	LoggingIn bool
	// LoginError 是上次登入失敗的原因，空字串是沒有。
	LoginError string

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

// LoginStarted 在開始登入時呼叫。
func (a *App) LoginStarted() {
	a.LoggingIn, a.LoginError = true, ""
}

// BrowserOpened 在打開瀏覽器後呼叫：登入等回呼網址再繼續，使用者也可能不登入就回到 APP，
// 所以按鈕先恢復可按。失敗時 err 是原因。
func (a *App) BrowserOpened(err error) {
	a.LoggingIn = false
	if err != nil {
		a.LoginError = err.Error()
	}
}

// LoginFinished 在登入結束時呼叫：成功時 err 是 nil。
func (a *App) LoginFinished(err error) {
	a.LoggingIn = false
	if err != nil {
		a.LoginError = err.Error()
		return
	}
	a.LoginError = ""
	a.Phase, a.Tab = PhaseReady, TabAccounts
	a.Accounts = AccountsPage{}
}

// LoggedOut 在登出後呼叫：清掉畫面上的帳戶資料。
func (a *App) LoggedOut() {
	*a = App{Phase: PhaseLogin}
}

// AccountsLoading 在開始讀帳戶頁時呼叫。
func (a *App) AccountsLoading() { a.Accounts.Loading = true }

// AccountsRead 在讀完帳戶頁時呼叫。需要重新登入時，APP 轉到「需要重新登入」。
func (a *App) AccountsRead(acc Accounts, err error) {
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
