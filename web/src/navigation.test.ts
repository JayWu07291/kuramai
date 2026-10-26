import { beforeEach, describe, expect, it } from "vitest";
import { createNavigator, type HistoryPort } from "./navigation";

/** 假的瀏覽紀錄：和瀏覽器一樣，push 會丟掉往前的紀錄，back 移到上一筆並觸發 popstate（這裡同步觸發）。 */
class FakeHistory implements HistoryPort {
  entries: { path: string; state: unknown }[];
  index = 0;
  onPop: () => void = () => {};

  constructor(path: string) {
    this.entries = [{ path, state: null }];
  }

  get state() {
    return this.entries[this.index].state;
  }

  get path() {
    return this.entries[this.index].path;
  }

  /** 還能往上一頁滑幾次（iOS 從左緣往右滑）。 */
  get backSteps() {
    return this.index;
  }

  pushState(state: unknown, _unused: string, url: string) {
    this.entries = [...this.entries.slice(0, this.index + 1), { path: url, state }];
    this.index++;
  }

  replaceState(state: unknown, _unused: string, url: string) {
    this.entries[this.index] = { path: url, state };
  }

  back() {
    if (this.index === 0) return;
    this.index--;
    this.onPop();
  }
}

let history: FakeHistory;
let shown: string[];

function open(path: string) {
  history = new FakeHistory(path);
  shown = [];
  const nav = createNavigator(history, () => shown.push(history.path));
  history.onPop = () => shown.push(history.path);
  return nav;
}

describe("App 內的導覽（#70）", () => {
  beforeEach(() => {
    shown = [];
  });

  it("首頁 → 記帳頁 → 存檔：回到首頁那一筆紀錄，往右滑不會回到記帳頁", () => {
    const nav = open("/");

    nav.to("/new");
    nav.back("/");

    expect(history.path).toBe("/");
    expect(history.backSteps).toBe(0);
    expect(shown).toEqual(["/new", "/"]);
  });

  it("首頁 → 帳戶頁 → 按返回：和往右滑一樣回到首頁", () => {
    const nav = open("/");

    nav.to("/accounts");
    nav.back("/");

    expect(history.path).toBe("/");
    expect(history.backSteps).toBe(0);
  });

  it("記帳頁 → 分類管理 → 返回：回到記帳頁", () => {
    const nav = open("/");
    nav.to("/new");

    nav.to("/categories");
    nav.back("/");

    expect(history.path).toBe("/new");
    expect(history.backSteps).toBe(1);
  });

  it("直接打開記帳頁（Apple Pay 捷徑）→ 存檔：換成首頁，不再多一筆紀錄", () => {
    const nav = open("/new?amount=87");

    nav.back("/");

    expect(history.path).toBe("/");
    expect(history.entries).toHaveLength(1);
    expect(shown).toEqual(["/"]);
  });

  it("一直來回，紀錄不會越堆越多", () => {
    const nav = open("/");

    for (let i = 0; i < 5; i++) {
      nav.to("/new");
      nav.back("/");
      nav.to("/accounts");
      nav.back("/");
    }

    expect(history.backSteps).toBe(0);
  });

  it("往下一層時帶的資料留在 history.state，編輯頁離線時拿得到首頁帶過來的交易", () => {
    const nav = open("/");

    nav.to("/transactions/abc", { transaction: { id: "abc" } });

    expect(history.state).toMatchObject({ transaction: { id: "abc" } });
  });

  it("重新整理後（深度記在 history.state）照樣回到上一層", () => {
    open("/").to("/accounts");

    // 重新整理：同一筆紀錄，state 還在，導覽模組重新建立。
    const reloaded = createNavigator(history, () => shown.push(history.path));
    reloaded.back("/");

    expect(history.path).toBe("/");
    expect(history.backSteps).toBe(0);
  });
});
