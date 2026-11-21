package screen

type Phase int

const (
	PhaseLogin Phase = iota
	PhaseRelogin
	PhaseReady
)

type Tab int

const (
	TabAccounts Tab = iota
	TabSettings
)

type App struct {
	Phase     Phase
	Tab       Tab
	AuthBusy  bool
	AuthError string

	Accounts AccountsPage
}

type AccountsPage struct {
	Loaded  bool
	Loading bool
	Content Accounts
	Error   string
}

func New(loggedIn bool) App {
	if loggedIn {
		return App{Phase: PhaseReady}
	}
	return App{Phase: PhaseLogin}
}

func (a *App) AuthStarted() {
	a.AuthBusy, a.AuthError = true, ""
}

func (a *App) BrowserOpened(err error) {
	a.authDone(err)
}

func (a *App) LoginFinished(err error) {
	if a.authDone(err) {
		a.Phase, a.Tab = PhaseReady, TabAccounts
		a.Accounts = AccountsPage{}
	}
}

func (a *App) LogoutFinished(err error) {
	if a.authDone(err) {
		*a = App{Phase: PhaseLogin}
	}
}

func (a *App) authDone(err error) bool {
	a.AuthBusy = false
	if err != nil {
		a.AuthError = err.Error()
		return false
	}
	a.AuthError = ""
	return true
}

func (p AccountsPage) NeedsRead() bool { return !p.Loaded && !p.Loading && p.Error == "" }

func (a *App) AccountsLoading() { a.Accounts.Loading = true }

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
