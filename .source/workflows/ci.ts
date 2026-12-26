import { cache, defineWorkflow, pullRequest, push } from '@tanstack-source/ci'

const iosInputPrefixes = [
  'app/ios/',
  'screen/',
  'ledger/',
  'rules/',
  'rates/',
  'sync/',
  'internal/atomicfile/',
]

const iosInputFiles = new Set([
  'DESIGN.md',
  'go.mod',
  'go.sum',
  '.source/workflows/ci.ts',
  'cmd/check/shard.go',
])

function affectsIOS(file: string): boolean {
  return iosInputFiles.has(file) || iosInputPrefixes.some((p) => file.startsWith(p))
}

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
          let needIOS = true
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
                needIOS = files.length === 0 || files.some(affectsIOS)
              }
            }
          }

          if (!hasCode) {
            await ctx.sh`go run ./cmd/check doc-sizes`
            await ctx.sh`go run ./cmd/check privacy-guard`
            return
          }

          if (needIOS) {
            await ctx.sh`ldconfig -p | grep -q libpango-1.0.so.0 || (sed -i 's|http://|https://|g' /etc/apt/sources.list.d/debian.sources && apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends libglib2.0-0 libpango-1.0-0 libpangocairo-1.0-0 libfontconfig1 fonts-dejavu-core fonts-wqy-microhei)`
          }

          const { stdout: goEnvOut } = await ctx.sh`go env GOCACHE GOMODCACHE`
          const [goCache, goModCache] = goEnvOut
            .split('\n')
            .map((s) => s.trim())
            .filter(Boolean)
          const { stdout: hashOut } = await ctx.sh`sha256sum go.mod go.sum tools/go.mod tools/go.sum .golangci.yml | sha256sum | awk '{print $1}'`
          const hash = hashOut.trim().slice(0, 16)
          const { stdout: homeOut } = await ctx.sh`printf %s "$HOME"`
          const toolsDir = `${homeOut.trim() || '/root'}/.cache/kuramai-tools`
          await cache({
            key: `go-linux-v2-${hash}`,
            paths: [goCache, goModCache, '~/.cache/mygo/natives', '~/.cache/golangci-lint', '~/.cache/kuramai-tools'],
            restoreKeys: ['go-linux-v2-', 'go-linux-'],
          }).do(ctx)

          const { stdout: verOut } = await ctx.sh`awk '$1=="github.com/golangci/golangci-lint/v2"{print $2}' tools/go.mod`
          const version = verOut.trim()
          if (!version) throw new Error('tools/go.mod 找不到 golangci-lint 的版本')
          const bare = version.replace(/^v/, '')
          const name = `golangci-lint-${bare}-linux-amd64`
          const lintBin = `${toolsDir}/golangci-lint-${bare}`
          const actionlintBin = `${toolsDir}/actionlint-${hash}`
          const mygoBin = `${toolsDir}/mygo-${hash}`

          await ctx.sh`mkdir -p ${toolsDir}`
          const hasLint = await ctx.sh.nothrow`test -x ${lintBin}`
          if (hasLint.code !== 0) {
            const base = `https://github.com/golangci/golangci-lint/releases/download/${version}`
            const tarball = `${name}.tar.gz`
            const pattern = ` ${name.replace(/\./g, '\\.')}\\.tar\\.gz$`
            await ctx.sh`set -o pipefail && find ${toolsDir} -maxdepth 1 -name 'golangci-lint-*' -delete && mkdir -p /tmp/golangci-lint && cd /tmp/golangci-lint && curl -sSfLO ${`${base}/${tarball}`} && curl -sSfL ${`${base}/golangci-lint-${bare}-checksums.txt`} | grep -E ${pattern} | sha256sum -c - && tar -xzf ${tarball} && mv ${`${name}/golangci-lint`} ${lintBin} && rm -rf /tmp/golangci-lint`
          }
          const hasActionlint = await ctx.sh.nothrow`test -x ${actionlintBin}`
          if (hasActionlint.code !== 0) {
            await ctx.sh`find ${toolsDir} -maxdepth 1 -name 'actionlint-*' -delete && go build -modfile=tools/go.mod -o ${actionlintBin} github.com/rhysd/actionlint/cmd/actionlint`
          }
          const hasMygo = await ctx.sh.nothrow`test -x ${mygoBin}`
          if (hasMygo.code !== 0) {
            await ctx.sh`find ${toolsDir} -maxdepth 1 -name 'mygo-*' -delete && go build -o ${mygoBin} github.com/egoist/mygo/cmd/mygo`
          }

          await ctx.sh`GOLANGCI_LINT=${lintBin} ACTIONLINT=${actionlintBin} MYGO=${mygoBin} go run ./cmd/check static`
          await ctx.sh`go run ./cmd/check windows`

          const shmCheck = await ctx.sh.nothrow`test -d /dev/shm && mkdir -p /dev/shm/kuramai-test-tmp`
          const tmpEnv = shmCheck.code === 0 ? 'TMPDIR=/dev/shm/kuramai-test-tmp' : ''
          if (tmpEnv) {
            await ctx.sh`TMPDIR=/dev/shm/kuramai-test-tmp GOLANGCI_LINT=${lintBin} go test ./cmd/... ./internal/... ./rates/... ./rules/... ./seed/... ./app/ios/iosnative`
            await ctx.sh`TMPDIR=/dev/shm/kuramai-test-tmp go test -race ./ledger/... ./screen/... ./sync/...`
          } else {
            await ctx.sh`GOLANGCI_LINT=${lintBin} go test ./cmd/... ./internal/... ./rates/... ./rules/... ./seed/... ./app/ios/iosnative`
            await ctx.sh`go test -race ./ledger/... ./screen/... ./sync/...`
          }
          if (needIOS) {
            await ctx.sh`go run ./cmd/check test-shard -race -workers 2 ./app/ios`
          }
        },
      },
    ],
  })
