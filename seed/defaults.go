package seed

import "github.com/JayWu07291/kuramai/rules"

type Defaults struct {
	Categories    []rules.Category
	Subcategories []rules.Subcategory
	Tags          []rules.Tag
}

func DefaultSettings() Defaults {
	return Defaults{
		Categories: []rules.Category{
			{ID: "food", Kind: rules.KindExpense, Name: "飲食", Icon: "utensils", Color: "#c2703d", SortOrder: 1},
			{ID: "shopping", Kind: rules.KindExpense, Name: "消費", Icon: "shopping-bag", Color: "#b5577a", SortOrder: 2},
			{ID: "entertainment", Kind: rules.KindExpense, Name: "娛樂", Icon: "gamepad-2", Color: "#7a5ea8", SortOrder: 3},
			{ID: "transport", Kind: rules.KindExpense, Name: "交通", Icon: "train-front", Color: "#3f6fa3", SortOrder: 4},
			{ID: "living", Kind: rules.KindExpense, Name: "生活", Icon: "house", Color: "#3e8c84", SortOrder: 5},
			{ID: "learning", Kind: rules.KindExpense, Name: "學習", Icon: "book-open", Color: "#5f8a3a", SortOrder: 6},
			{ID: "health", Kind: rules.KindExpense, Name: "健康", Icon: "heart-pulse", Color: "#b3412e", SortOrder: 7},
			{ID: "digital", Kind: rules.KindExpense, Name: "數位", Icon: "smartphone", Color: "#2f8aa3", SortOrder: 8},
			{ID: "other", Kind: rules.KindExpense, Name: "其他", Icon: "ellipsis", Color: "#8a8174", SortOrder: 9},
			{ID: "pay", Kind: rules.KindIncome, Name: "薪水", Icon: "briefcase", Color: "#5f8a3a", SortOrder: 1},
			{ID: "trade", Kind: rules.KindIncome, Name: "買賣", Icon: "hand-coins", Color: "#c2703d", SortOrder: 2},
			{ID: "investment", Kind: rules.KindIncome, Name: "投資", Icon: "trending-up", Color: "#2f8aa3", SortOrder: 3},
			{ID: "other-income", Kind: rules.KindIncome, Name: "其他", Icon: "ellipsis", Color: "#8a8174", SortOrder: 4},
		},
		Subcategories: []rules.Subcategory{
			{ID: "breakfast", CategoryID: "food", Kind: rules.KindExpense, Name: "早餐", Icon: "egg-fried", Color: "#c2703d", SortOrder: 1},
			{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "午餐", Icon: "utensils", Color: "#c2703d", SortOrder: 2},
			{ID: "dinner", CategoryID: "food", Kind: rules.KindExpense, Name: "晚餐", Icon: "soup", Color: "#c2703d", SortOrder: 3},
			{ID: "late-night", CategoryID: "food", Kind: rules.KindExpense, Name: "宵夜", Icon: "moon", Color: "#c2703d", SortOrder: 4},
			{ID: "drinks", CategoryID: "food", Kind: rules.KindExpense, Name: "飲料", Icon: "cup-soda", Color: "#c2703d", SortOrder: 5},
			{ID: "snacks", CategoryID: "food", Kind: rules.KindExpense, Name: "零食", Icon: "cookie", Color: "#c2703d", SortOrder: 6},
			{ID: "daily-goods", CategoryID: "shopping", Kind: rules.KindExpense, Name: "日用品", Icon: "shopping-basket", Color: "#b5577a", SortOrder: 1},
			{ID: "clothing", CategoryID: "shopping", Kind: rules.KindExpense, Name: "衣物", Icon: "shirt", Color: "#b5577a", SortOrder: 2},
			{ID: "electronics", CategoryID: "shopping", Kind: rules.KindExpense, Name: "3C", Icon: "laptop", Color: "#b5577a", SortOrder: 3},
			{ID: "merch", CategoryID: "entertainment", Kind: rules.KindExpense, Name: "周邊", Icon: "sticker", Color: "#7a5ea8", SortOrder: 1},
			{ID: "discs", CategoryID: "entertainment", Kind: rules.KindExpense, Name: "CD/碟片", Icon: "disc-3", Color: "#7a5ea8", SortOrder: 2},
			{ID: "game-top-up", CategoryID: "entertainment", Kind: rules.KindExpense, Name: "遊戲儲值", Icon: "gamepad-2", Color: "#7a5ea8", SortOrder: 3},
			{ID: "subscriptions", CategoryID: "entertainment", Kind: rules.KindExpense, Name: "訂閱", Icon: "repeat", Color: "#7a5ea8", SortOrder: 4},
			{ID: "tickets", CategoryID: "entertainment", Kind: rules.KindExpense, Name: "門票", Icon: "ticket", Color: "#7a5ea8", SortOrder: 5},
			{ID: "public-transit", CategoryID: "transport", Kind: rules.KindExpense, Name: "大眾運輸", Icon: "bus", Color: "#3f6fa3", SortOrder: 1},
			{ID: "train", CategoryID: "transport", Kind: rules.KindExpense, Name: "火車", Icon: "train-front", Color: "#3f6fa3", SortOrder: 2},
			{ID: "taxi", CategoryID: "transport", Kind: rules.KindExpense, Name: "計程車", Icon: "car-taxi-front", Color: "#3f6fa3", SortOrder: 3},
			{ID: "rent", CategoryID: "living", Kind: rules.KindExpense, Name: "房租", Icon: "house", Color: "#3e8c84", SortOrder: 1},
			{ID: "utilities", CategoryID: "living", Kind: rules.KindExpense, Name: "水電瓦斯", Icon: "zap", Color: "#3e8c84", SortOrder: 2},
			{ID: "phone-bill", CategoryID: "living", Kind: rules.KindExpense, Name: "電話費", Icon: "phone", Color: "#3e8c84", SortOrder: 3},
			{ID: "books", CategoryID: "learning", Kind: rules.KindExpense, Name: "書籍", Icon: "book-open", Color: "#5f8a3a", SortOrder: 1},
			{ID: "courses", CategoryID: "learning", Kind: rules.KindExpense, Name: "課程", Icon: "graduation-cap", Color: "#5f8a3a", SortOrder: 2},
			{ID: "medical", CategoryID: "health", Kind: rules.KindExpense, Name: "醫療", Icon: "stethoscope", Color: "#b3412e", SortOrder: 1},
			{ID: "medicine", CategoryID: "health", Kind: rules.KindExpense, Name: "藥品", Icon: "pill", Color: "#b3412e", SortOrder: 2},
			{ID: "software", CategoryID: "digital", Kind: rules.KindExpense, Name: "軟體", Icon: "app-window", Color: "#2f8aa3", SortOrder: 1},
			{ID: "cloud-services", CategoryID: "digital", Kind: rules.KindExpense, Name: "雲端服務", Icon: "cloud", Color: "#2f8aa3", SortOrder: 2},
			{ID: "misc", CategoryID: "other", Kind: rules.KindExpense, Name: "雜項", Icon: "ellipsis", Color: "#8a8174", SortOrder: 1},
			{ID: "fx-gain-loss", CategoryID: "other", Kind: rules.KindExpense, Name: "匯兌損益", Icon: "repeat", Color: "#8a8174", SortOrder: 98, IsSystem: true},
			{ID: "unrecorded-cash", CategoryID: "other", Kind: rules.KindExpense, Name: "未記錄的現金支出", Icon: "wallet", Color: "#8a8174", SortOrder: 99, IsSystem: true},
			{ID: "salary", CategoryID: "pay", Kind: rules.KindIncome, Name: "薪資", Icon: "briefcase", Color: "#5f8a3a", SortOrder: 1},
			{ID: "dividend", CategoryID: "investment", Kind: rules.KindIncome, Name: "股利", Icon: "trending-up", Color: "#2f8aa3", SortOrder: 1},
			{ID: "scholarship", CategoryID: "other-income", Kind: rules.KindIncome, Name: "獎學金", Icon: "award", Color: "#3e8c84", SortOrder: 1},
			{ID: "family", CategoryID: "other-income", Kind: rules.KindIncome, Name: "家人給", Icon: "users", Color: "#2f6f4e", SortOrder: 2},
			{ID: "other-income-misc", CategoryID: "other-income", Kind: rules.KindIncome, Name: "其他", Icon: "ellipsis", Color: "#8a8174", SortOrder: 3},
		},
		Tags: []rules.Tag{
			{ID: "non-essential", Name: "非必要"},
		},
	}
}
