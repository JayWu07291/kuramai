package rules

import (
	"regexp"
	"slices"
	"strings"
)

// 付款帳戶的幣別、主類別和子類別的圖示和顏色。從 worker/src/currency.ts、category-style.ts 移植。

// Currencies 是支援的幣別，依記帳頁的順序，第一個是台幣（GLOSSARY「幣別」）。
var Currencies = []string{"TWD", "JPY", "USD", "EUR", "KRW", "CNY", "HKD", "GBP", "THB", "SGD"}

// Icons 是可以選的圖示代號。代號沿用 Lucide 的命名，APP 把每個代號對應到自己的圖示。
var Icons = []string{
	"utensils", "egg-fried", "soup", "moon", "cup-soda", "coffee", "beer", "cookie", "cake",
	"shopping-bag", "shopping-basket", "shopping-cart", "store", "shirt", "scissors", "sparkles", "gift", "laptop",
	"sticker", "disc-3", "gamepad-2", "film", "music", "tv", "ticket", "repeat",
	"bus", "train-front", "car-taxi-front", "car", "bike", "fuel", "square-parking", "plane",
	"house", "building-2", "hotel", "zap", "phone", "sprout", "flower",
	"book-open", "graduation-cap", "heart-pulse", "heart", "stethoscope", "pill",
	"smartphone", "app-window", "cloud", "hand-coins", "briefcase", "award", "users", "trending-up",
	"wallet", "landmark", "ellipsis",
}

// Colors 是分類管理的色票：帳本紙的大地色，白色圖示在上面都超過 3:1。
// 顏色是使用者的資料，規則接受任何 #rrggbb；畫面上只給這幾個選。
var Colors = []string{"#c2703d", "#b5577a", "#7a5ea8", "#3f6fa3", "#2f8aa3", "#3e8c84", "#2f6f4e", "#5f8a3a", "#b3412e", "#8a8174"}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// checkIcon：圖示是空字串（沒有）或 Icons 中的一個。
func checkIcon(icon string) error {
	if icon != "" && !slices.Contains(Icons, icon) {
		return inputError(CodeInvalidIcon, "圖示必須是分類管理裡的其中一個")
	}
	return nil
}

// colorOf：顏色是空字串（沒有）或 #rrggbb，存成小寫，同一個顏色才只有一種寫法。
func colorOf(color string) (string, error) {
	if color != "" && !hexColor.MatchString(color) {
		return "", inputError(CodeInvalidColor, "顏色必須是 #rrggbb 格式")
	}
	return strings.ToLower(color), nil
}
