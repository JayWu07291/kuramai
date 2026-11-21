export const CATEGORY_ICONS = [
  "utensils", "egg-fried", "soup", "moon", "cup-soda", "coffee", "beer", "cookie", "cake",
  "shopping-bag", "shopping-basket", "shopping-cart", "store", "shirt", "scissors", "sparkles", "gift", "laptop",
  "sticker", "disc-3", "gamepad-2", "film", "music", "tv", "ticket", "repeat",
  "bus", "train-front", "car-taxi-front", "car", "bike", "fuel", "square-parking", "plane",
  "house", "building-2", "hotel", "zap", "phone", "sprout", "flower",
  "book-open", "graduation-cap", "heart-pulse", "heart", "stethoscope", "pill",
  "smartphone", "app-window", "cloud", "hand-coins", "briefcase", "award", "users", "trending-up",
  "wallet", "landmark", "ellipsis",
] as const;

export type CategoryIconCode = (typeof CATEGORY_ICONS)[number];

export const isCategoryIcon = (v: unknown): v is CategoryIconCode =>
  typeof v === "string" && (CATEGORY_ICONS as readonly string[]).includes(v);

export const CATEGORY_COLORS = [
  "#c2703d", "#b5577a", "#7a5ea8", "#3f6fa3", "#2f8aa3", "#3e8c84", "#2f6f4e", "#5f8a3a", "#b3412e", "#8a8174",
] as const;
