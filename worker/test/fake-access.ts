import { setAccessVerifier } from "../src/access";

// 其他測試不管登入：換成一律放行的假驗證器。真的 JWT 驗證在 access.test.ts 測。
setAccessVerifier(async () => {});
