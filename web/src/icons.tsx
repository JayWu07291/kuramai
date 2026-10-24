import {
  RiAlbumLine, RiArrowLeftRightLine, RiAwardLine, RiBankLine, RiBookOpenLine, RiBowlLine, RiBreadLine,
  RiBriefcaseLine, RiBusLine, RiCapsuleLine, RiCheckboxBlankCircleLine, RiCloudLine, RiCookieLine, RiDrinks2Line,
  RiEmojiStickerLine, RiFlashlightLine, RiGamepadLine, RiGraduationCapLine, RiGroupLine,
  RiHeartPulseLine, RiHome4Line, RiMacbookLine, RiMoonLine, RiMoreLine, RiPhoneLine, RiRepeatLine,
  RiRestaurantLine, RiShirtLine, RiShoppingBagLine, RiShoppingBasketLine, RiSmartphoneLine,
  RiStethoscopeLine, RiStockLine, RiTaxiLine, RiTicketLine, RiTrainLine, RiWallet3Line,
  RiWindowLine, type RemixiconComponentType,
} from "@remixicon/react";

// 帳戶的 icon 欄位存的是 Ledger 自己的圖示代號（沿用最早 Lucide 的命名），在這裡對應到 Remix Icon。
// 只匯入用得到的圖示，避免把整個圖示庫打包進來。
const ICONS: Record<string, RemixiconComponentType> = {
  "app-window": RiWindowLine, award: RiAwardLine, "book-open": RiBookOpenLine,
  briefcase: RiBriefcaseLine, bus: RiBusLine, "car-taxi-front": RiTaxiLine, cloud: RiCloudLine,
  cookie: RiCookieLine, "cup-soda": RiDrinks2Line, "disc-3": RiAlbumLine, "egg-fried": RiBreadLine,
  ellipsis: RiMoreLine, "gamepad-2": RiGamepadLine, "graduation-cap": RiGraduationCapLine,
  "heart-pulse": RiHeartPulseLine, house: RiHome4Line, landmark: RiBankLine, laptop: RiMacbookLine,
  moon: RiMoonLine, phone: RiPhoneLine, pill: RiCapsuleLine, repeat: RiRepeatLine, shirt: RiShirtLine,
  "shopping-bag": RiShoppingBagLine, "shopping-basket": RiShoppingBasketLine,
  smartphone: RiSmartphoneLine, soup: RiBowlLine, stethoscope: RiStethoscopeLine,
  sticker: RiEmojiStickerLine, ticket: RiTicketLine, "train-front": RiTrainLine,
  "trending-up": RiStockLine, users: RiGroupLine, utensils: RiRestaurantLine,
  wallet: RiWallet3Line, zap: RiFlashlightLine,
};

type Props = { icon: string | null; color: string | null };

// 小類顏色是 API 帶來的資料，用 inline style 蓋過主題的預設底色。
export function CategoryIcon({ icon, color }: Props) {
  const Icon = (icon && ICONS[icon]) || RiCheckboxBlankCircleLine;
  return (
    <span
      className="grid size-10 flex-none place-items-center rounded-full bg-category text-category-foreground"
      style={color ? { background: color } : undefined}
    >
      <Icon size={22} />
    </span>
  );
}

/**
 * 轉帳的圖示：和小類圖示一樣大，用次要色，和支出、收入的彩色圖示分得出來。
 * 底色預設是米色（放在白紙卡片上）；放在米色面板上時改用 bg-card。
 */
export function TransferIcon({ className = "bg-secondary" }: { className?: string }) {
  return (
    <span className={`grid size-10 flex-none place-items-center rounded-full text-muted-foreground ${className}`}>
      <RiArrowLeftRightLine size={22} />
    </span>
  );
}
