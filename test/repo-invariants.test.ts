import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { avoidWords, GLOSSARY, WORDS_LIST } from "../scripts/avoid-words.ts";
import { ROOT } from "../scripts/run.ts";

const read = (rel: string) => readFileSync(join(ROOT, rel), "utf8");

describe("go.mod 與 MyGO 釘版規則", () => {
  const goMod = read("go.mod");

  it("go.mod 不含 replace 指令", () => {
    expect(goMod).not.toMatch(/^\s*replace\b/m);
  });

  it("MyGO 釘在上游 release 或 prerelease tag，且保留 CLI tool 宣告", () => {
    const req = goMod.match(/github\.com\/egoist\/mygo\s+(\S+)/);
    expect(req?.[1]).toMatch(/^v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/);
    expect(goMod).toMatch(/^\s*tool\s+github\.com\/egoist\/mygo\/cmd\/mygo\s*$/m);
  });
});

describe("pnpm-workspace.yaml 的 workerd allowBuilds", () => {
  it("與 pnpm-lock.yaml 的 workerd 版本完全一致", () => {
    const lock = read("pnpm-lock.yaml");
    const workspace = read("pnpm-workspace.yaml");
    const lockVersions = [...new Set([...lock.matchAll(/^\s{2}workerd@([0-9.]+):/gm)].map((m) => m[1]))].sort();
    const allowVersions = [...new Set([...workspace.matchAll(/^\s{2}workerd@([0-9.]+):\s*true/gm)].map((m) => m[1]))].sort();
    expect(allowVersions).toEqual(lockVersions);
  });
});

describe("iOS APP 設定與畫面文字不變式", () => {
  it("app/ios/mygo.json 的 name 必須是純 ASCII", () => {
    const cfg = JSON.parse(read("app/ios/mygo.json")) as { name: string };
    expect(cfg.name).toMatch(/^[\x20-\x7e]+$/);
  });

  it("app/ios 與 screen 的畫面字串不出現瀏覽器品牌名稱", () => {
    const dirs = ["app/ios", "screen"];
    const browserNames = /\b(Safari|Chrome|Firefox|Edge)\b/;
    const hits: string[] = [];
    for (const dir of dirs) {
      for (const name of readdirSync(join(ROOT, dir))) {
        if (!name.endsWith(".go") || name.endsWith("_test.go")) continue;
        const src = read(`${dir}/${name}`);
        for (const match of src.matchAll(/"([^"\\]|\\.)*"|`[^`]*`/g)) {
          if (browserNames.test(match[0])) hits.push(`${dir}/${name}: ${match[0]}`);
        }
      }
    }
    expect(hits).toEqual([]);
  });
});

describe("D1 migration 僅限新增且不放業務 CHECK", () => {
  const dir = join(ROOT, "api/migrations");
  const files = readdirSync(dir)
    .filter((f) => f.endsWith(".sql"))
    .sort();

  it("不含 DROP TABLE、DROP COLUMN、RENAME COLUMN 或 RENAME TO", () => {
    const destructive = /\b(DROP\s+TABLE|DROP\s+COLUMN|RENAME\s+COLUMN|RENAME\s+TO)\b/i;
    const hits = files.filter((f) => destructive.test(read(`api/migrations/${f}`)));
    expect(hits).toEqual([]);
  });

  it("除了 ledger 的 CHECK (id = 1) 之外，不設其他 CHECK 約束", () => {
    const hits: string[] = [];
    for (const f of files) {
      for (const m of read(`api/migrations/${f}`).matchAll(/\bCHECK\s*\([^)]*\)/gi)) {
        if (!/^CHECK\s*\(\s*id\s*=\s*1\s*\)$/i.test(m[0])) hits.push(`${f}: ${m[0]}`);
      }
    }
    expect(hits).toEqual([]);
  });
});

describe("根目錄測試與掃描排除 .claude/worktrees/", () => {
  it.each(["vitest.config.ts", "scripts/comments.ts", "scripts/avoid-words.ts", "scripts/doc-sizes.ts", "scripts/privacy-guard.ts"])("%s 排除 .claude/worktrees/", (file) => {
    expect(read(file)).toContain(".claude/worktrees/");
  });
});

describe("禁用詞清單同步", () => {
  it("GLOSSARY.md 存在時，scripts/avoid-words-list.json 與其同步", () => {
    if (!existsSync(join(ROOT, GLOSSARY))) return;
    const fromGlossary = avoidWords(read(GLOSSARY));
    const fromJson = JSON.parse(read(WORDS_LIST)) as string[];
    expect(fromJson).toEqual(fromGlossary);
  });
});

describe("Worker GET 端點契約範例同步", () => {
  const indexSrc = read("api/src/index.ts");
  const slugs = [...indexSrc.matchAll(/\.get\("\/([^"]+)"/g)].map((m) => m[1]);
  const apiTests = readdirSync(join(ROOT, "api/test"))
    .filter((f) => f.endsWith(".ts"))
    .map((f) => read(`api/test/${f}`))
    .join("\n");

  it("每個 GET 端點在 api-examples/ 都有對應的 <slug>-200.json 並在 api/test/ 中引用", () => {
    const missingFiles = slugs.filter((s) => !existsSync(join(ROOT, `api-examples/${s}-200.json`)));
    const unreferenced = slugs.filter((s) => !apiTests.includes(`${s}-200.json`));
    expect(missingFiles).toEqual([]);
    expect(unreferenced).toEqual([]);
  });
});

describe("腳本與檢查工具不指向已刪除的文件", () => {
  const targets = [
    ...readdirSync(join(ROOT, "scripts"))
      .filter((f) => f.endsWith(".ts"))
      .map((f) => `scripts/${f}`),
    "cmd/layoutcheck/main.go",
  ];

  it("程式碼字串不引用不存在的 docs/agents/ 或 CODING_STANDARDS.md 路徑", () => {
    const hits: string[] = [];
    for (const file of targets) {
      const src = read(file);
      for (const m of src.matchAll(/\b(docs\/agents\/[a-z0-9-]+\.md|CODING_STANDARDS\.md)\b/g)) {
        if (file === "scripts/doc-sizes.ts" && m[1] === "CODING_STANDARDS.md") continue;
        if (!existsSync(join(ROOT, m[1]))) hits.push(`${file}: ${m[1]}`);
      }
    }
    expect(hits).toEqual([]);
  });
});
