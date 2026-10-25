import { useEffect, useState } from "react";
import { AccountsPage } from "./pages/AccountsPage";
import { CategoriesPage } from "./pages/CategoriesPage";
import { EntryPage } from "./pages/EntryPage";
import { HomePage } from "./pages/HomePage";
import { SettingsPage } from "./pages/SettingsPage";
import { ConflictDrawer } from "@/components/conflict-drawer";
import { Toaster } from "@/components/ui/sonner";

/** state 存進 history.state，重新整理後仍然在；編輯頁用它拿首頁帶過來的交易。 */
export type Navigate = (path: string, state?: unknown) => void;

export function App() {
  const [path, setPath] = useState(location.pathname);

  useEffect(() => {
    const onPop = () => setPath(location.pathname);
    addEventListener("popstate", onPop);
    return () => removeEventListener("popstate", onPop);
  }, []);

  const navigate: Navigate = (to, state) => {
    history.pushState(state ?? null, "", to);
    // 路由只看路徑；查詢參數（例如分類頁的 ?kind=income）由頁面自己讀。
    setPath(location.pathname);
  };

  // 編輯交易：/transactions/<id>，和記帳頁共用同一個畫面。
  const editId = /^\/transactions\/([^/]+)$/.exec(path)?.[1];
  const page = editId ? (
    <EntryPage key={editId} navigate={navigate} editId={editId} />
  ) : path === "/new" ? (
    <EntryPage navigate={navigate} />
  ) : path === "/accounts" ? (
    <AccountsPage navigate={navigate} />
  ) : path === "/categories" ? (
    <CategoriesPage navigate={navigate} />
  ) : path === "/settings" ? (
    <SettingsPage navigate={navigate} />
  ) : (
    <HomePage navigate={navigate} />
  );
  return (
    <>
      {page}
      {/* 兩台裝置改了同一筆，背景送出收到 409 時選要保留哪一版。 */}
      <ConflictDrawer />
      {/* 背景送出被伺服器拒絕時的提示。 */}
      <Toaster position="top-center" />
    </>
  );
}
