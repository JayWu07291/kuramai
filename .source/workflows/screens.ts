import { readdirSync } from 'node:fs'
import { join } from 'node:path'
import { cache, defineWorkflow, manual, pullRequest } from '@tanstack-source/ci'

const installAptCmd =
  "ldconfig -p | grep -q libpango-1.0.so.0 || (sed -i 's|http://|https://|g' /etc/apt/sources.list.d/debian.sources && apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends libglib2.0-0 libpango-1.0-0 libpangocairo-1.0-0 libfontconfig1 fonts-dejavu-core fonts-wqy-microhei)"

export default defineWorkflow('screens', {
  on: [
    pullRequest({ branches: ['main'], paths: ['app/ios/**', 'screen/**', 'DESIGN.md'] }),
    manual(),
  ],
  surface: { deleteFilesOnClose: true },
})
  .job('preview', {
    image: 'golang:1.27.3-bookworm',
    egress: [
      'proxy.golang.org',
      'sum.golang.org',
      'storage.googleapis.com',
      'deb.debian.org',
      'github.com',
      'objects.githubusercontent.com',
      'release-assets.githubusercontent.com',
    ],
    steps: [
      {
        name: '並行準備字型相依與 Go 快取',
        do: async (ctx) => {
          const { stdout: goEnvOut } = await ctx.sh`go env GOCACHE GOMODCACHE`
          const [goCache, goModCache] = goEnvOut
            .split('\n')
            .map((s) => s.trim())
            .filter(Boolean)
          const { stdout: hashOut } = await ctx.sh`sha256sum go.sum | awk '{print $1}'`
          const hash = hashOut.trim().slice(0, 16)
          await Promise.all([
            ctx.sh`bash -lc ${installAptCmd}`,
            cache({
              key: `go-screens-linux-${hash}`,
              paths: [goCache, goModCache, '~/.cache/mygo/natives'],
              restoreKeys: ['go-screens-linux-', 'go-linux-v3-', 'go-linux-'],
            }).do(ctx),
          ])
        },
      },
      {
        name: '產出 iPhone 畫面截圖',
        run: 'rm -rf /tmp/kuramai-pr-screens && mkdir -p /tmp/kuramai-pr-screens && KURAMAI_SCREENS=/tmp/kuramai-pr-screens go test ./app/ios -run TestScreenCheck',
      },
      {
        name: '上傳截圖至 PR Surface',
        do: async (ctx) => {
          const dir = '/tmp/kuramai-pr-screens'
          const pngs = readdirSync(dir)
            .filter((f) => f.endsWith('.png'))
            .sort()
          const groups = new Map<string, string[]>()
          for (const f of pngs) {
            const baseName = f.replace(/\.png$/, '')
            const prefix = baseName.split('-')[0] || 'other'
            const list = groups.get(prefix) ?? []
            list.push(f)
            groups.set(prefix, list)
          }
          const uploadConcurrency = 8
          let next = 0
          await Promise.all(
            Array.from({ length: Math.min(uploadConcurrency, pngs.length) }, async () => {
              while (next < pngs.length) {
                const f = pngs[next++]
                await ctx.surface.file(f, join(dir, f))
              }
            }),
          )
          await Promise.all(
            Array.from(groups, ([group, files]) => {
              const md = files.map((f) => `### ${f}\n![${f}](${f})`).join('\n\n')
              return ctx.surface.set(group, { title: `${group} (${files.length})`, markdown: md })
            }),
          )
        },
      },
    ],
  })
