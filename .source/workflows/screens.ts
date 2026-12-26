import { readdirSync } from 'node:fs'
import { join } from 'node:path'
import { cache, defineWorkflow, manual, pullRequest } from '@tanstack-source/ci'

const aptCacheKey = 'apt-pango-bookworm-v1'
const aptPkgs = 'libglib2.0-0 libpango-1.0-0 libpangocairo-1.0-0 libfontconfig1 fonts-dejavu-core fonts-wqy-microhei'
const installAptCmd = `ldconfig -p | grep -q libpango-1.0.so.0 && exit 0
apt_dir="$HOME/.cache/kuramai-apt"
mkdir -p "$apt_dir"
if ls "$apt_dir"/*.deb >/dev/null 2>&1; then
  if dpkg -i --force-confold "$apt_dir"/*.deb >/dev/null 2>&1; then
    exit 0
  fi
  rm -f "$apt_dir"/*.deb
fi
mkdir -p "$apt_dir/partial"
sed -i 's|http://|https://|g' /etc/apt/sources.list.d/debian.sources
apt-get update -qq
DEBIAN_FRONTEND=noninteractive apt-get install -d -y -qq --no-install-recommends -o "Dir::Cache::archives=$apt_dir" ${aptPkgs}
dpkg -i --force-confold "$apt_dir"/*.deb
rm -rf "$apt_dir/partial" "$apt_dir/lock"`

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
          const [{ stdout: goEnvOut }, { stdout: modHashOut }] = await Promise.all([
            ctx.sh`go env GOCACHE GOMODCACHE`,
            ctx.sh`sha256sum go.sum | awk '{print $1}'`,
          ])
          const [goCache, goModCache] = goEnvOut
            .split('\n')
            .map((s) => s.trim())
            .filter(Boolean)
          const modHash = modHashOut.trim().slice(0, 16)
          await Promise.all([
            cache({
              key: aptCacheKey,
              paths: ['~/.cache/kuramai-apt'],
              restoreKeys: ['apt-pango-bookworm-'],
            })
              .do(ctx)
              .then(() => ctx.sh`bash -lc ${installAptCmd}`),
            cache({
              key: `go-mod-v1-${modHash}`,
              paths: [goModCache, '~/.cache/mygo/natives'],
              restoreKeys: ['go-mod-v1-'],
            }).do(ctx),
            cache({
              key: `go-core-cache-v1-${modHash}`,
              paths: [goCache],
              restoreKeys: ['go-core-cache-v1-'],
            }).do(ctx),
          ])
        },
      },
      {
        name: '產出 iPhone 畫面截圖',
        do: async (ctx) => {
          const shmCheck = await ctx.sh.nothrow`test -d /dev/shm && mkdir -p /dev/shm/kuramai-test-tmp`
          if (shmCheck.code === 0) {
            await ctx.sh`rm -rf /tmp/kuramai-pr-screens && mkdir -p /tmp/kuramai-pr-screens && GOTMPDIR=/tmp TMPDIR=/dev/shm/kuramai-test-tmp KURAMAI_SCREENS=/tmp/kuramai-pr-screens go test ./app/ios -run TestScreenCheck`
          } else {
            await ctx.sh`rm -rf /tmp/kuramai-pr-screens && mkdir -p /tmp/kuramai-pr-screens && KURAMAI_SCREENS=/tmp/kuramai-pr-screens go test ./app/ios -run TestScreenCheck`
          }
        },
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
