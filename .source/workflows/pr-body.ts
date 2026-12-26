import { defineWorkflow, pullRequest } from '@tanstack-source/ci'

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
          const apiBase = ctx.env.TSS_FORGE_URL ?? process.env.TSS_FORGE_URL
          const repo = ctx.env.TSS_REPO ?? process.env.TSS_REPO
          let prNumber: number | undefined
          const fromRef = /^refs\/pull\/(\d+)\/head$/.exec(ctx.ref)
          if (fromRef) {
            prNumber = Number(fromRef[1])
          } else if (ctx.payload?.event === 'pull_request' && ctx.payload.item?.number) {
            prNumber = ctx.payload.item.number
          } else if (apiBase && repo) {
            const branch = ctx.ref.startsWith('refs/heads/') ? ctx.ref.slice('refs/heads/'.length) : ctx.ref
            const listRes = await fetch(`${apiBase}/repos/${repo}/pulls?state=open`)
            if (!listRes.ok) {
              throw new Error(`查詢開啟中 PR 失敗：HTTP ${listRes.status}`)
            }
            const listData = (await listRes.json()) as { items?: { number: number; head: string }[] }
            const matched = listData.items?.find((item) => item.head === branch)
            if (matched) prNumber = matched.number
          }

          if (!prNumber || !apiBase || !repo) {
            if (ctx.trust === 'local') {
              await ctx.sh`printf '\n' | go run ./cmd/check privacy-guard --stdin PR`
              return
            }
            throw new Error(`無法取得 PR 資訊（ref=${ctx.ref}，pr=${String(prNumber ?? 'none')}）`)
          }

          const res = await fetch(`${apiBase}/repos/${repo}/pulls/${prNumber}`)
          if (!res.ok) {
            throw new Error(`讀取 PR #${prNumber} 失敗：HTTP ${res.status}`)
          }
          const detail = (await res.json()) as { title?: string; body?: string; head?: string }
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
          await ctx.sh`printf '%s\n%s\n' ${title} ${body} | go run ./cmd/check privacy-guard --stdin PR`
        },
      },
    ],
  })
