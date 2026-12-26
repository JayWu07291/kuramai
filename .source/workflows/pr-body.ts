import { cache, defineWorkflow, pullRequest } from '@tanstack-source/ci'

const publicForgeAPI = 'https://source.tanstack.com/api/v1'
const checkHashCmd = "LC_ALL=C ls cmd/check/*.go internal/checkutil/*.go go.mod go.sum | grep -v '_test\\.go$' | xargs sha256sum | sha256sum | awk '{print $1}'"

async function fetchPublicJSON<T>(url: string, label: string): Promise<T> {
  const res = await fetch(url, { headers: { accept: 'application/json' } })
  if (!res.ok) {
    const body = (await res.text()).trim().slice(0, 300)
    throw new Error(`${label}失敗：HTTP ${res.status}${body ? `：${body}` : ''}`)
  }
  return (await res.json()) as T
}

async function ensureCheckBin(ctx: any) {
  const [{ stdout: homeOut }, { stdout: hashOut }] = await Promise.all([
    ctx.sh`printf %s "$HOME"`,
    ctx.sh`bash -lc ${checkHashCmd}`,
  ])
  const checkDir = `${homeOut.trim() || '/root'}/.cache/kuramai-check`
  const checkHash = hashOut.trim().slice(0, 16)
  const checkBin = `${checkDir}/check-${checkHash}`
  await cache({
    key: `kuramai-check-linux-amd64-${checkHash}`,
    paths: ['~/.cache/kuramai-check'],
    restoreKeys: ['kuramai-check-linux-amd64-'],
  }).do(ctx)
  await ctx.sh`mkdir -p ${checkDir}`
  const hasBin = await ctx.sh.nothrow`test -x ${checkBin}`
  if (hasBin.code !== 0) {
    await ctx.sh`find ${checkDir} -maxdepth 1 -name 'check-*' -delete && CGO_ENABLED=0 go build -o ${checkBin} ./cmd/check`
  }
  return checkBin
}

export default defineWorkflow('pr-body', {
  on: [pullRequest({ types: ['opened', 'reopened', 'synchronize', 'edited'] })],
  cancelOlderRuns: false,
})
  .job('closes-issue', {
    image: 'golang:1.27.3-bookworm',
    egress: ['source.tanstack.com'],
    steps: [
      {
        name: '檢查 Closes 連結與 PR 隱私',
        do: async (ctx) => {
          if (ctx.trust === 'local') {
            const checkBin = await ensureCheckBin(ctx)
            await ctx.sh`printf '\n' | ${checkBin} privacy-guard --stdin PR`
            return
          }
          const repo = ctx.env.TSS_REPO ?? process.env.TSS_REPO
          const checkBinPromise = ensureCheckBin(ctx)
          let prNumber: number | undefined
          const fromRef = /^refs\/pull\/(\d+)\/head$/.exec(ctx.ref)
          if (fromRef) {
            prNumber = Number(fromRef[1])
          } else if (ctx.payload?.event === 'pull_request' && ctx.payload.item?.number) {
            prNumber = ctx.payload.item.number
          } else if (repo) {
            const branch = ctx.ref.startsWith('refs/heads/') ? ctx.ref.slice('refs/heads/'.length) : ctx.ref
            const params = new URLSearchParams({ state: 'open', head: branch })
            const listData = await fetchPublicJSON<{ items?: { number: number; head: string }[] }>(
              `${publicForgeAPI}/repos/${repo}/pulls?${params.toString()}`,
              '查詢開啟中 PR',
            )
            const matched = listData.items?.find((item) => item.head === branch)
            if (matched) prNumber = matched.number
          }

          if (!prNumber || !repo) {
            throw new Error(`無法取得 PR 資訊（ref=${ctx.ref}，pr=${String(prNumber ?? 'none')}）`)
          }

          const [detail, checkBin] = await Promise.all([
            fetchPublicJSON<{ title?: string; body?: string; head?: string }>(
              `${publicForgeAPI}/repos/${repo}/pulls/${prNumber}`,
              `讀取 PR #${prNumber}`,
            ),
            checkBinPromise,
          ])
          const headRef = detail.head ?? ''
          const title = detail.title ?? ''
          const body = detail.body ?? ''
          const m = /^[a-z]+\/([0-9]+)-/.exec(headRef)
          if (m) {
            const issue = m[1]
            const closes = new RegExp(`(Closes|Fixes|Resolves) #${issue}([^0-9]|$)`)
            const partOf = new RegExp(`Part of #${issue}([^0-9]|$)`)
            if (!closes.test(body) && !partOf.test(body)) {
              throw new Error(`PR body 缺少 Closes #${issue}（只完成一部分時寫 Part of #${issue}）（分支 ${headRef}）。用 src pr edit 補上。`)
            }
          }
          await ctx.sh`printf '%s\n%s\n' ${title} ${body} | ${checkBin} privacy-guard --stdin PR`
        },
      },
    ],
  })
