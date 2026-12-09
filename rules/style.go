package rules

import "slices"

var Currencies = []string{"TWD", "JPY", "USD", "EUR", "KRW", "CNY", "HKD", "GBP", "THB", "SGD"}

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

const SwatchCount = 10

func checkIcon(icon string) error {
	if icon != "" && !slices.Contains(Icons, icon) {
		return inputError(CodeInvalidIcon, "圖示必須是分類管理裡的其中一個")
	}
	return nil
}

func checkSwatch(swatch int) error {
	if swatch < 1 || swatch > SwatchCount {
		return inputError(CodeInvalidSwatch, "色票號碼必須是 1 到 10")
	}
	return nil
}
