// App 內的導覽：讓瀏覽紀錄和頁面的層級一致，iOS 從螢幕邊緣滑動（瀏覽器的上一頁、下一頁）才會照 App 的層級走。
// 往下一層 pushState，回上一層盡量用 history.back()，不再推一筆新的紀錄；否則來回幾次後紀錄裡堆著一串頁面，
// 在首頁往右滑會回到剛剛存檔的記帳頁（#70）。

/** 測試用的接縫：瀏覽器的 history 就符合這個形狀。 */
export type HistoryPort = {
  readonly state: unknown;
  pushState(state: unknown, unused: string, url: string): void;
  replaceState(state: unknown, unused: string, url: string): void;
  back(): void;
};

export type Navigator = {
  /** 往下一層。state 存進 history.state，重新整理後仍然在；編輯頁用它拿首頁帶過來的交易。 */
  to(path: string, state?: object): void;
  /**
   * 回上一層：這一筆是 App 內推進來的（depth > 0），上一筆紀錄就是上一層，用 history.back()；
   * 直接打開的頁面（例如 Apple Pay 捷徑打開 /new）沒有上一層，把這一筆換成 fallback。
   */
  back(fallback: string): void;
};

/** 在 App 內第幾層：直接打開的頁面是 0，每往下一層加 1。存在 history.state，重新整理後還在。 */
const depthOf = (state: unknown): number => {
  const depth = (state as { depth?: unknown } | null)?.depth;
  return typeof depth === "number" ? depth : 0;
};

/** onChange：pushState、replaceState 不會觸發 popstate，換了頁面要自己通知；history.back() 由 popstate 通知。 */
export function createNavigator(history: HistoryPort, onChange: () => void): Navigator {
  return {
    to(path, state) {
      history.pushState({ ...state, depth: depthOf(history.state) + 1 }, "", path);
      onChange();
    },
    back(fallback) {
      if (depthOf(history.state) > 0) return history.back();
      history.replaceState({ depth: 0 }, "", fallback);
      onChange();
    },
  };
}
