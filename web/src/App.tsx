import { useEffect, useState } from "preact/hooks";
import { EntryPage } from "./pages/EntryPage";
import { HomePage } from "./pages/HomePage";

export type Navigate = (path: string) => void;

export function App() {
  const [path, setPath] = useState(location.pathname);

  useEffect(() => {
    const onPop = () => setPath(location.pathname);
    addEventListener("popstate", onPop);
    return () => removeEventListener("popstate", onPop);
  }, []);

  const navigate: Navigate = (to) => {
    history.pushState(null, "", to);
    setPath(to);
  };

  return path === "/new" ? <EntryPage navigate={navigate} /> : <HomePage navigate={navigate} />;
}
