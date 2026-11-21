import { useEffect, useState } from "react";
import { createNavigator, type Navigator } from "./navigation";
import { AccountsPage } from "./pages/AccountsPage";
import { CategoriesPage } from "./pages/CategoriesPage";
import { EntryPage } from "./pages/EntryPage";
import { HomePage } from "./pages/HomePage";
import { SettingsPage } from "./pages/SettingsPage";
import { ConflictDrawer } from "@/components/conflict-drawer";
import { Toaster } from "@/components/ui/sonner";

export type Navigate = Navigator;

export function App() {
  const [path, setPath] = useState(location.pathname);

  useEffect(() => {
    const onPop = () => setPath(location.pathname);
    addEventListener("popstate", onPop);
    return () => removeEventListener("popstate", onPop);
  }, []);

  const [navigate] = useState(() => createNavigator(history, () => setPath(location.pathname)));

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
      <ConflictDrawer />
      <Toaster position="top-center" />
    </>
  );
}
