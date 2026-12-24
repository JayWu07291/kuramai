package main

type updateOutlet struct {
	url                string
	buttonTitle        string
	cloudLedgerHint    string
	snapshotTooNewHint string
	openErrorPrefix    string
}

var sideloadUpdateOutlet = updateOutlet{
	url:                "sidestore://",
	buttonTitle:        "前往 SideStore 更新",
	cloudLedgerHint:    "雲端帳本要用新版 APP 開啟，請到 SideStore 更新。",
	snapshotTooNewHint: "這份快照的資料格式比這版 APP 新。為了不寫壞帳本，不能還原。請先到 SideStore 更新 APP。",
	openErrorPrefix:    "打不開 SideStore：",
}

var updateOutletsByChannel = map[string]updateOutlet{
	"prod": sideloadUpdateOutlet,
	"test": sideloadUpdateOutlet,
}

func updateOutletForChannel(channel string) updateOutlet {
	if outlet, ok := updateOutletsByChannel[channel]; ok {
		return outlet
	}
	return sideloadUpdateOutlet
}

func (a *app) updateOutlet() updateOutlet {
	return updateOutletForChannel(a.about.channel)
}

func (a *app) openUpdateOutlet() {
	outlet := a.updateOutlet()
	if err := a.platform.OpenExternal(outlet.url); err != nil {
		a.showError(outlet.openErrorPrefix + err.Error())
	}
}
