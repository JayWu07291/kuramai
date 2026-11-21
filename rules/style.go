package rules

import (
	"regexp"
	"slices"
	"strings"
)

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

var Colors = []string{"#c2703d", "#b5577a", "#7a5ea8", "#3f6fa3", "#2f8aa3", "#3e8c84", "#2f6f4e", "#5f8a3a", "#b3412e", "#8a8174"}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func checkIcon(icon string) error {
	if icon != "" && !slices.Contains(Icons, icon) {
		return inputError(CodeInvalidIcon, "圖示必須是分類管理裡的其中一個")
	}
	return nil
}

func colorOf(color string) (string, error) {
	if color != "" && !hexColor.MatchString(color) {
		return "", inputError(CodeInvalidColor, "顏色必須是 #rrggbb 格式")
	}
	return strings.ToLower(color), nil
}
