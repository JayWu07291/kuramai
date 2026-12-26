import { cache, defineWorkflow, pullRequest, push } from '@tanstack-source/ci'

export default defineWorkflow('ci', {
  on: [pullRequest({ branches: ['main'] }), push({ branches: ['main'] })],
})
  .job('check', {
    image: 'golang:1.27.3-bookworm',
    checkout: { depth: 2 },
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
        name: '依改動範圍執行檢核與測試',
        do: async (ctx) => {
          let hasCode = true
          if (ctx.event === 'pull_request' && ctx.base) {
            const hasBase = await ctx.sh.nothrow`git cat-file -e ${ctx.base}`
            let target = ctx.base
            if (hasBase.code !== 0) {
              const fetched = await ctx.sh.nothrow`git fetch origin ${ctx.base} --depth=1`
              target = fetched.code === 0 ? 'FETCH_HEAD' : ''
            }
            if (target) {
              const diff = await ctx.sh.nothrow`git diff --name-only ${target}..HEAD`
              if (diff.code === 0) {
                const files = diff.stdout
                  .split('\n')
                  .map((s) => s.trim())
                  .filter(Boolean)
                hasCode = files.length === 0 || files.some((f) => !f.endsWith('.md') && !f.startsWith('docs/'))
              }
            }
          }

          if (!hasCode) {
            await ctx.sh`go run ./cmd/check doc-sizes`
            await ctx.sh`go run ./cmd/check adr-r15`
            await ctx.sh`go run ./cmd/check privacy-guard`
            return
          }

          await ctx.sh`ldconfig -p | grep -q libpango-1.0.so.0 || (sed -i 's|http://|https://|g' /etc/apt/sources.list.d/debian.sources && apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends libglib2.0-0 libpango-1.0-0 libpangocairo-1.0-0 libfontconfig1 fonts-dejavu-core fonts-wqy-microhei)`
          const { stdout: goEnvOut } = await ctx.sh`go env GOCACHE GOMODCACHE`
          const [goCache, goModCache] = goEnvOut
            .split('\n')
            .map((s) => s.trim())
            .filter(Boolean)
          const { stdout: hashOut } = await ctx.sh`sha256sum go.sum tools/go.sum .golangci.yml | sha256sum | awk '{print $1}'`
          const hash = hashOut.trim().slice(0, 16)
          await cache({
            key: `go-linux-${hash}`,
            paths: [goCache, goModCache, '~/.cache/mygo/natives', '~/.cache/golangci-lint'],
            restoreKeys: ['go-linux-'],
          }).do(ctx)

          const { stdout: verOut } = await ctx.sh`awk '$1=="github.com/golangci/golangci-lint/v2"{print $2}' tools/go.mod`
          const version = verOut.trim()
          if (!version) throw new Error('tools/go.mod 找不到 golangci-lint 的版本')
          const bare = version.replace(/^v/, '')
          const name = `golangci-lint-${bare}-linux-amd64`
          const dir = `/tmp/golangci-lint/${name}`
          const bin = `${dir}/golangci-lint`
          const check = await ctx.sh.nothrow`test -x ${bin}`
          if (check.code !== 0) {
            const base = `https://github.com/golangci/golangci-lint/releases/download/${version}`
            const tarball = `${name}.tar.gz`
            const pattern = ` ${name.replace(/\./g, '\\.')}\\.tar\\.gz$`
            await ctx.sh`set -o pipefail && mkdir -p /tmp/golangci-lint && cd /tmp/golangci-lint && curl -sSfLO ${`${base}/${tarball}`} && curl -sSfL ${`${base}/golangci-lint-${bare}-checksums.txt`} | grep -E ${pattern} | sha256sum -c - && tar -xzf ${tarball}`
          }
          ctx.addPath(dir)

          await ctx.sh`GOLANGCI_LINT=${bin} go run ./cmd/check`
          await ctx.sh`go test -race ./ledger/... ./screen/... ./sync/... ./app/ios/...`
        },
      },
    ],
  })
