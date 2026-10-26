import { type ReactNode, useState } from "react";
import { toast } from "sonner";

/** 面板裡的一個欄位：14px 的標籤在上，輸入框在下。 */
export function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="flex flex-col gap-1.5">
      <span className="text-sm text-muted-foreground">{label}</span>
      {children}
    </label>
  );
}

/**
 * 面板的送出：成功時提示、重新載入並關掉面板；失敗時提示錯誤，也重新載入，
 * 改名成功但期初餘額失敗時，畫面上的名稱才會是新的。
 */
export function useSubmit(onSaved: () => void, onClose: () => void) {
  const [busy, setBusy] = useState(false);
  const run = async (work: () => Promise<string>) => {
    setBusy(true);
    try {
      toast(await work());
      onClose();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusy(false);
      onSaved();
    }
  };
  return [busy, run] as const;
}
