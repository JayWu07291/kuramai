import {
  AppWindow, Award, BookOpen, Briefcase, Bus, CarTaxiFront, Circle, Cloud, Cookie, CupSoda,
  Disc3, EggFried, Ellipsis, Gamepad2, GraduationCap, HeartPulse, House, Landmark, Laptop,
  type LucideIcon, Moon, Phone, Pill, Repeat, Shirt, ShoppingBag, ShoppingBasket, Smartphone,
  Soup, Stethoscope, Sticker, Ticket, TrainFront, TrendingUp, Users, Utensils, Wallet, Zap,
} from "lucide-react";

// 帳戶的 icon 欄位存的是 Lucide 的圖示名稱。只匯入用得到的圖示，避免把整個圖示庫打包進來。
const ICONS: Record<string, LucideIcon> = {
  "app-window": AppWindow, award: Award, "book-open": BookOpen, briefcase: Briefcase, bus: Bus,
  "car-taxi-front": CarTaxiFront, cloud: Cloud, cookie: Cookie, "cup-soda": CupSoda,
  "disc-3": Disc3, "egg-fried": EggFried, ellipsis: Ellipsis, "gamepad-2": Gamepad2,
  "graduation-cap": GraduationCap, "heart-pulse": HeartPulse, house: House, landmark: Landmark,
  laptop: Laptop, moon: Moon, phone: Phone, pill: Pill, repeat: Repeat, shirt: Shirt,
  "shopping-bag": ShoppingBag, "shopping-basket": ShoppingBasket, smartphone: Smartphone,
  soup: Soup, stethoscope: Stethoscope, sticker: Sticker, ticket: Ticket,
  "train-front": TrainFront, "trending-up": TrendingUp, users: Users, utensils: Utensils,
  wallet: Wallet, zap: Zap,
};

type Props = { icon: string | null; color: string | null };

// 小類顏色是 API 帶來的資料，用 inline style 蓋過主題的預設底色。
export function CategoryIcon({ icon, color }: Props) {
  const Icon = (icon && ICONS[icon]) || Circle;
  return (
    <span
      className="grid size-10 flex-none place-items-center rounded-full bg-category text-category-foreground"
      style={color ? { background: color } : undefined}
    >
      <Icon size={22} strokeWidth={2} />
    </span>
  );
}
