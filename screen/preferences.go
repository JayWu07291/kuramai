package screen

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

const preferencesFile = "preferences.json"

type Preferences struct {
	HideBalance  bool    `json:"hideBalance"`
	LastExpense  LastUse `json:"lastExpense"`
	LastIncome   LastUse `json:"lastIncome"`
	ReloginMonth string  `json:"reloginMonth,omitempty"`
}

type LastUse struct {
	PaymentAccountID string              `json:"paymentAccountId"`
	PaymentMethod    rules.PaymentMethod `json:"paymentMethod"`
}

func LoadPreferences(dir string) Preferences {
	var p Preferences
	data, err := os.ReadFile(filepath.Join(dir, preferencesFile))
	if err != nil || json.Unmarshal(data, &p) != nil {
		return Preferences{}
	}
	return p
}

func (p Preferences) Save(dir string) error {
	if dir == "" {
		return errors.New("這台裝置沒有存放設定的資料夾")
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return syncer.WriteFile(filepath.Join(dir, preferencesFile), data)
}
