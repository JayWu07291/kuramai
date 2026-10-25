import { usePalette } from "@/palette-store"
import { Toaster as Sonner, type ToasterProps } from "sonner"
import { RiCheckboxCircleLine, RiInformationLine, RiAlertLine, RiCloseCircleLine, RiLoader4Line } from "@remixicon/react"

const Toaster = ({ ...props }: ToasterProps) => {
  // 深淺色跟著設定頁的配色（palette-store.ts），不用 next-themes。
  const { scheme } = usePalette()

  return (
    <Sonner
      theme={scheme}
      className="toaster group"
      icons={{
        success: (
          <RiCheckboxCircleLine className="size-4" />
        ),
        info: (
          <RiInformationLine className="size-4" />
        ),
        warning: (
          <RiAlertLine className="size-4" />
        ),
        error: (
          <RiCloseCircleLine className="size-4" />
        ),
        loading: (
          <RiLoader4Line className="size-4 animate-spin" />
        ),
      }}
      style={
        {
          "--normal-bg": "var(--popover)",
          "--normal-text": "var(--popover-foreground)",
          "--normal-border": "var(--border)",
          "--border-radius": "var(--radius)",
        } as React.CSSProperties
      }
      toastOptions={{
        classNames: {
          // 帳本紙：不加框線和陰影（web/README「設計語言：帳本紙」）。
          toast: "cn-toast border-0! shadow-none!",
          // 字級只用 12／14／16／22／28，字重只用 400／600。
          title: "text-sm! font-normal!",
          description: "text-xs!",
        },
      }}
      {...props}
    />
  )
}

export { Toaster }
