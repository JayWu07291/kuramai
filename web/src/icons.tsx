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

export const iconOf = (icon: string | null): RemixiconComponentType =>
  (icon && ICONS[icon as CategoryIconCode]) || RiCheckboxBlankCircleLine;

type Props = { icon: string | null; color: string | null };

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

export function TransferIcon({ className = "bg-secondary" }: { className?: string }) {
  return (
    <span className={`grid size-10 flex-none place-items-center rounded-full text-muted-foreground ${className}`}>
      <RiArrowLeftRightLine size={22} />
    </span>
  );
}
