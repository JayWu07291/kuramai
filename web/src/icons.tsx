import {
  RiAlbumLine, RiArrowLeftRightLine, RiAwardLine, RiBankLine, RiBeerLine, RiBikeLine, RiBookOpenLine, RiBowlLine,
  RiBreadLine, RiBriefcaseLine, RiBuildingLine, RiBusLine, RiCake3Line, RiCapsuleLine, RiCarLine,
  RiCheckboxBlankCircleLine, RiCloudLine, RiCookieLine, RiCupLine, RiDrinks2Line, RiEmojiStickerLine, RiFilmLine,
  RiFlashlightLine, RiFlowerLine, RiGamepadLine, RiGasStationLine, RiGiftLine, RiGraduationCapLine, RiGroupLine,
  RiHandCoinLine, RiHeartLine, RiHeartPulseLine, RiHome4Line, RiHotelLine, RiMacbookLine, RiMoonLine, RiMoreLine,
  RiMusic2Line, RiParkingLine, RiPhoneLine, RiPlaneLine, RiPlantLine, RiRepeatLine, RiRestaurantLine,
  RiScissorsLine, RiShirtLine, RiShoppingBagLine, RiShoppingBasketLine, RiShoppingCartLine, RiSmartphoneLine,
  RiSparklingLine, RiStethoscopeLine, RiStockLine, RiStore2Line, RiTaxiLine, RiTicketLine, RiTrainLine, RiTv2Line,
  RiWallet3Line, RiWindowLine, type RemixiconComponentType,
} from "@remixicon/react";
import type { CategoryIconCode } from "../../worker/src/category-style";

// 帳戶的 icon 欄位存的是 Ledger 自己的圖示代號（沿用最早 Lucide 的命名），在這裡對應到 Remix Icon。
// 只匯入用得到的圖示，避免把整個圖示庫打包進來。分類管理能選的代號都要在這裡（型別會檢查）。
const ICONS: Record<CategoryIconCode, RemixiconComponentType> = {
  "app-window": RiWindowLine, award: RiAwardLine, beer: RiBeerLine, bike: RiBikeLine, "book-open": RiBookOpenLine,
  briefcase: RiBriefcaseLine, "building-2": RiBuildingLine, bus: RiBusLine, cake: RiCake3Line, car: RiCarLine,
  "car-taxi-front": RiTaxiLine, cloud: RiCloudLine, coffee: RiCupLine, cookie: RiCookieLine,
  "cup-soda": RiDrinks2Line, "disc-3": RiAlbumLine, "egg-fried": RiBreadLine, ellipsis: RiMoreLine,
  film: RiFilmLine, flower: RiFlowerLine, fuel: RiGasStationLine, "gamepad-2": RiGamepadLine, gift: RiGiftLine,
  "graduation-cap": RiGraduationCapLine, "hand-coins": RiHandCoinLine, heart: RiHeartLine,
  "heart-pulse": RiHeartPulseLine, hotel: RiHotelLine, house: RiHome4Line, landmark: RiBankLine,
  laptop: RiMacbookLine, moon: RiMoonLine, music: RiMusic2Line, phone: RiPhoneLine, pill: RiCapsuleLine,
  plane: RiPlaneLine, repeat: RiRepeatLine, scissors: RiScissorsLine, shirt: RiShirtLine,
  "shopping-bag": RiShoppingBagLine, "shopping-basket": RiShoppingBasketLine, "shopping-cart": RiShoppingCartLine,
  smartphone: RiSmartphoneLine, soup: RiBowlLine, sparkles: RiSparklingLine, sprout: RiPlantLine,
  "square-parking": RiParkingLine, stethoscope: RiStethoscopeLine, sticker: RiEmojiStickerLine, store: RiStore2Line,
  ticket: RiTicketLine, "train-front": RiTrainLine, "trending-up": RiStockLine, tv: RiTv2Line, users: RiGroupLine,
  utensils: RiRestaurantLine, wallet: RiWallet3Line, zap: RiFlashlightLine,
};

/** 圖示代號對應的 Remix 圖示；找不到時是圓圈。 */
export const iconOf = (icon: string | null): RemixiconComponentType =>
  (icon && ICONS[icon as CategoryIconCode]) || RiCheckboxBlankCircleLine;

type Props = { icon: string | null; color: string | null };

// 小類顏色是 API 帶來的資料，用 inline style 蓋過主題的預設底色。
export function CategoryIcon({ icon, color }: Props) {
  const Icon = iconOf(icon);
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
