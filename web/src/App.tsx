import { useEffect, useState } from "react";
import { createNavigator, type Navigator } from "./navigation";
import { AccountsPage } from "./pages/AccountsPage";
import { CategoriesPage } from "./pages/CategoriesPage";
import { EntryPage } from "./pages/EntryPage";
import { HomePage } from "./pages/HomePage";
import { SettingsPage } from "./pages/SettingsPage";
import { ConflictDrawer } from "@/components/conflict-drawer";
import { Toaster } from "@/components/ui/sonner";

/** 頁面拿到的導覽：to 往下一層，back 回上一層（見 navigation.ts）。 */
export type Navigate = Navigator;

export function App() {
  const [path, setPath] = useState(location.pathname);

  useEffect(() => {
    const onPop = () => setPath(location.pathname);
    addEventListener("popstate", onPop);
    return () => removeEventListener("popstate", onPop);
  }, []);

  // 路由只看路徑；查詢參數（例如分類頁的 ?kind=income）由頁面自己讀。
  const [navigate] = useState(() => createNavigator(history, () => setPath(location.pathname)));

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
