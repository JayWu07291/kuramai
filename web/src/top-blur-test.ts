// 暫時的診斷（#69）：iOS 27 的主畫面 App 會在上緣蓋一層模糊，連標題列都糊掉，本機重現不了。
// 設定頁可以切換幾種上緣的做法，在 iPhone 上看哪一種有效，確認後整組拿掉，只留下有效的那個。
// index.html 在第一個畫面之前讀同一個 key，把版本放在 <html data-top-test>，styles.css 依它套規則。

export const TOP_TEST_KEY = "ledger.topTest";

export const TOP_TESTS = [
  { value: "shield", label: "現在：狀態列高的底色條" },
  { value: "red", label: "底色條改成紅色（看它有沒有畫出來）" },
  { value: "tall", label: "底色條加高到狀態列下 52px" },
  { value: "none", label: "沒有底色條" },
  { value: "sticky", label: "標題列貼頂，從螢幕最上緣開始" },
  { value: "pushed", label: "標題列往下推 48px" },
] as const;

export type TopTest = (typeof TOP_TESTS)[number]["value"];

/** 存下的版本；沒存過、不認得、或讀不到 localStorage（無痕模式）時是現在的做法。 */
export function readTopTest(storage: Pick<Storage, "getItem">): TopTest {
  try {
    const value = storage.getItem(TOP_TEST_KEY);
    return TOP_TESTS.find((t) => t.value === value)?.value ?? "shield";
  } catch {
    return "shield";
  }
}

/** 換版本：存起來後重新整理，iOS 可能只在載入時判斷上緣要不要模糊。 */
export function chooseTopTest(value: TopTest): void {
  try {
    localStorage.setItem(TOP_TEST_KEY, value);
  } catch {
    // 存不了就只套用這一次。
  }
  location.reload();
}
