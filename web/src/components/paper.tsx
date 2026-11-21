import { type ComponentProps, type ReactNode, useState } from "react";
import { cn } from "cn";
import { SquircleRing, useSquircle } from "@/components/squircle";
import { Button } from "@/components/ui/button";
import { Drawer, DrawerContent, DrawerTitle } from "@/components/ui/drawer";
import { Input } from "@/components/ui/input";
import { ToggleGroupItem } from "@/components/ui/toggle-group";

export const TOP_CORNERS = { topLeftCornerRadius: 24, topRightCornerRadius: 24, bottomLeftCornerRadius: 0, bottomRightCornerRadius: 0 };

export function PaperCard({ className, children }: { className?: string; children: ReactNode }) {
  const sq = useSquircle<HTMLElement>(18);
  return (
    <section ref={sq.ref} style={sq.style} className={`rounded-[18px] bg-card px-4 ${className ?? ""}`}>
      {children}
    </section>
  );
}

export function PaperInput({ className, ...props }: ComponentProps<typeof Input>) {
  const sq = useSquircle<HTMLDivElement>(12);
  const [focused, setFocused] = useState(false);
  return (
    <div ref={sq.ref} style={sq.style} className={cn("relative rounded-[12px]", className)}>
      <Input
        className="h-10 rounded-[12px] border-transparent bg-card px-3 text-base focus-visible:border-transparent focus-visible:ring-0 md:text-base dark:bg-card"
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        {...props}
      />
      {focused && <SquircleRing shape={sq.shape} className="text-primary" />}
    </div>
  );
}

export function PaperButton({ className, ...props }: ComponentProps<typeof Button>) {
  const sq = useSquircle<HTMLButtonElement>(12);
  return (
    <Button
      ref={sq.ref}
      style={sq.style}
      variant="ghost"
      className={cn("h-11 rounded-[12px] bg-card px-3 text-sm font-normal hover:bg-card active:bg-muted disabled:opacity-35", className)}
      {...props}
    />
  );
}

export function SheetAction(props: ComponentProps<typeof Button>) {
  return <Button variant="ghost" className="h-11 rounded-[12px] px-3 text-sm font-semibold text-primary" {...props} />;
}

export function Sheet({ open, onClose, title, action, children }: {
  open: boolean;
  onClose: () => void;
  title: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  const sq = useSquircle<HTMLDivElement>(TOP_CORNERS);
  return (
    <Drawer open={open} onOpenChange={(o) => !o && onClose()}>
      <DrawerContent
        ref={sq.ref}
        style={sq.style}
        className="border-0 bg-secondary [--drawer-bleed-background:var(--color-secondary)]"
      >
        <div className="flex items-center justify-between border-b border-rule px-4 py-1.5">
          <DrawerTitle className="text-base font-semibold">{title}</DrawerTitle>
          {action ?? <SheetAction onClick={onClose}>完成</SheetAction>}
        </div>
        <div className="flex flex-col gap-3 overflow-y-auto px-4 pt-3 pb-[calc(16px+env(safe-area-inset-bottom))]">{children}</div>
      </DrawerContent>
    </Drawer>
  );
}

export function ChoiceToggle({ value, on, disabled, tall, label, children }: {
  value: string;
  on: boolean;
  disabled?: boolean;
  tall?: boolean;
  label?: string;
  children: ReactNode;
}) {
  const sq = useSquircle<HTMLButtonElement>(12);
  return (
    <ToggleGroupItem
      ref={sq.ref}
      style={sq.style}
      value={value}
      disabled={disabled}
      aria-label={label}
      className={cn(
        "relative rounded-[12px] bg-card px-3 text-sm font-normal hover:bg-card disabled:opacity-35 aria-pressed:bg-accent aria-pressed:font-semibold aria-pressed:text-primary data-pressed:bg-accent",
        tall ? "h-11" : "h-8",
      )}
    >
      {children}
      {on && <SquircleRing shape={sq.shape} width={1.5} className="text-primary" />}
    </ToggleGroupItem>
  );
}
