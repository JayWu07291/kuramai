import { cache, defineWorkflow, pullRequest, push } from '@tanstack-source/ci'

const baseEgress = [
  'proxy.golang.org',
  'sum.golang.org',
  'storage.googleapis.com',
  'github.com',
  'objects.githubusercontent.com',
  'release-assets.githubusercontent.com',
]

const iosEgress = [
  ...baseEgress,
  'deb.debian.org',
]

const iosInputs = [
  'app/ios/**',
  'screen/**',
  'ledger/**',
  'rules/**',
  'rates/**',
  'sync/**',
  'seed/**',
  'internal/atomicfile/**',
  'internal/guitest/**',
  'DESIGN.md',
  'go.mod',
  'go.sum',
  'cmd/check/main.go',
  'cmd/check/shard.go',
  '.source/workflows/ci.ts',
]

const coreInputs = [
  'ledger/**',
  'rules/**',
  'rates/**',
  'screen/**',
  'sync/**',
  'seed/**',
  'cliproto/**',
  'reconcile/**',
  'cmd/kuramai/**',
  'cmd/seed/**',
  'cmd/ioscache/**',
  'cmd/cloudflare-guard/**',
  'cmd/layoutcheck/**',
  'cmd/mygodocs/**',
  'cmd/reply-language/**',
  'cmd/upgrade-mygo/**',
  'internal/**',
  'app/ios/iosnative/**',
  'go.mod',
  'go.sum',
  '.github/workflows/cli.yml',
  '.source/workflows/ci.ts',
]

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

const checkHashCmd = "LC_ALL=C ls cmd/check/*.go internal/checkutil/*.go go.mod go.sum | grep -v '_test\\.go$' | xargs sha256sum | sha256sum | awk '{print $1}'"
const toolsHashCmd = "{ go env GOVERSION; LC_ALL=C ls cmd/layoutcheck/*.go go.mod go.sum tools/go.mod tools/go.sum | grep -v '_test\\.go$' | xargs sha256sum; } | sha256sum | awk '{print $1}'"

const buildCachePrefix = {
  static: 'go-static-build-v1-',
  core: 'go-core-cache-v1-',
  ios: 'go-ios-cache-v1-',
}

type buildCacheKind = keyof typeof buildCachePrefix

async function restoreJobCaches(
  ctx: any,
  opts: { kind: buildCacheKind; withApt?: boolean; withCheckBin?: boolean },
) {
  const [{ stdout: goEnvOut }, { stdout: modHashOut }, { stdout: homeOut }, checkHashRes] = await Promise.all([
    ctx.sh`go env GOCACHE GOMODCACHE`,
    ctx.sh`sha256sum go.sum | awk '{print $1}'`,
    ctx.sh`printf %s "$HOME"`,
    opts.withCheckBin ? ctx.sh`bash -lc ${checkHashCmd}` : Promise.resolve({ stdout: '' }),
  ])
  const [goCache, goModCache] = goEnvOut
    .split('\n')
    .map((s: string) => s.trim())
    .filter(Boolean)
  const modHash = modHashOut.trim().slice(0, 16)
  const home = homeOut.trim() || '/root'
  const checkDir = `${home}/.cache/kuramai-check`
  const checkHash = checkHashRes.stdout.trim().slice(0, 16)

  const modMarker = `${goModCache}/.kuramai-mod-${modHash}`
  const modTask = cache({
    key: `go-mod-v1-${modHash}`,
    paths: [goModCache, '~/.cache/mygo/natives'],
    restoreKeys: ['go-mod-v1-'],
  })
    .do(ctx)
    .then(async () => {
      const hasAll = await ctx.sh.nothrow`test -f ${modMarker}`
      if (hasAll.code !== 0) {
        await ctx.sh`go list -e -test -deps ./... >/dev/null && GOOS=windows go list -e -test -deps ./... >/dev/null && touch ${modMarker}`
      }
    })

  const buildPrefix = buildCachePrefix[opts.kind]
  const tasks: Promise<unknown>[] = [
    modTask,
    cache({ key: `${buildPrefix}${modHash}`, paths: [goCache], restoreKeys: [buildPrefix] }).do(ctx),
  ]
  if (opts.withCheckBin) {
    tasks.push(
      cache({
        key: `kuramai-check-linux-amd64-${checkHash}`,
        paths: ['~/.cache/kuramai-check'],
        restoreKeys: ['kuramai-check-linux-amd64-'],
      }).do(ctx),
    )
  }
  if (opts.withApt) {
    tasks.push(
      cache({
        key: aptCacheKey,
        paths: ['~/.cache/kuramai-apt'],
        restoreKeys: ['apt-pango-bookworm-'],
      })
        .do(ctx)
        .then(() => ctx.sh`bash -lc ${installAptCmd}`),
    )
  }
  await Promise.all(tasks)

  return { home, checkDir, checkHash, goCache, goModCache }
}

async function restoreStaticTools(ctx: any) {
  const [{ stdout: toolsHashOut }, { stdout: lintHashOut }] = await Promise.all([
    ctx.sh`bash -c ${toolsHashCmd}`,
    ctx.sh`sha256sum go.sum tools/go.mod .golangci.yml | sha256sum | awk '{print $1}'`,
  ])
  const toolsHash = toolsHashOut.trim().slice(0, 16)
  const lintHash = lintHashOut.trim().slice(0, 16)
  await Promise.all([
    cache({
      key: `kuramai-tools-v1-${toolsHash}`,
      paths: ['~/.cache/kuramai-tools'],
      restoreKeys: ['kuramai-tools-v1-'],
    }).do(ctx),
    cache({
      key: `golangci-lint-v1-${lintHash}`,
      paths: ['~/.cache/golangci-lint'],
      restoreKeys: ['golangci-lint-v1-'],
    }).do(ctx),
  ])
  return toolsHash
}

async function ensureCheckBin(ctx: any, checkDir: string, checkHash: string) {
  const checkBin = `${checkDir}/check-${checkHash}`
  await ctx.sh`mkdir -p ${checkDir}`
  const hasBin = await ctx.sh.nothrow`test -x ${checkBin}`
  if (hasBin.code !== 0) {
    await ctx.sh`find ${checkDir} -maxdepth 1 -name 'check-*' -delete && CGO_ENABLED=0 go build -o ${checkBin} ./cmd/check`
  }
  return checkBin
}

async function prepareTestTmp(ctx: any) {
  const shm = await ctx.sh.nothrow`mkdir -p /dev/shm/kuramai-test-tmp && go env -w GOTMPDIR=/tmp`
  return shm.code === 0 ? '/dev/shm/kuramai-test-tmp' : '/tmp'
}

async function trimCaches(ctx: any, goCache: string, goModCache: string) {
  await ctx.sh.nothrow`find ${goModCache}/cache/download -name '*.zip' -delete`
  await ctx.sh.nothrow`find ${goCache} -mindepth 2 -maxdepth 2 -name '*-[ad]' -mmin +120 -exec rm -rf {} +`
}

async function ensureStaticTools(ctx: any, hash: string, toolsDir: string, checkDir: string, checkHash: string) {
  const { stdout: verOut } = await ctx.sh`awk '$1=="github.com/golangci/golangci-lint/v2"{print $2}' tools/go.mod`
  const version = verOut.trim()
  if (!version) throw new Error('tools/go.mod 找不到 golangci-lint 的版本')
  const bare = version.replace(/^v/, '')
  const name = `golangci-lint-${bare}-linux-amd64`
  const lintBin = `${toolsDir}/golangci-lint-${bare}`
  const actionlintBin = `${toolsDir}/actionlint-${hash}`
  const mygoBin = `${toolsDir}/mygo-${hash}`
  const layoutcheckBin = `${toolsDir}/layoutcheck-${hash}`

  await ctx.sh`mkdir -p ${toolsDir}`
  const [hasLint, hasActionlint, hasMygo, hasLayoutcheck] = await Promise.all([
    ctx.sh.nothrow`test -x ${lintBin}`,
    ctx.sh.nothrow`test -x ${actionlintBin}`,
    ctx.sh.nothrow`test -x ${mygoBin}`,
    ctx.sh.nothrow`test -x ${layoutcheckBin}`,
  ])
  const builds: Promise<unknown>[] = [ensureCheckBin(ctx, checkDir, checkHash)]
  if (hasLint.code !== 0) {
    const base = `https://github.com/golangci/golangci-lint/releases/download/${version}`
    const tarball = `${name}.tar.gz`
    const pattern = ` ${name.replace(/\./g, '\\.')}\\.tar\\.gz$`
    builds.push(
      ctx.sh`set -o pipefail && find ${toolsDir} -maxdepth 1 -name 'golangci-lint-*' -delete && mkdir -p /tmp/golangci-lint && cd /tmp/golangci-lint && curl -sSfLO ${`${base}/${tarball}`} && curl -sSfL ${`${base}/golangci-lint-${bare}-checksums.txt`} | grep -E ${pattern} | sha256sum -c - && tar -xzf ${tarball} && mv ${`${name}/golangci-lint`} ${lintBin} && rm -rf /tmp/golangci-lint`,
    )
  }
  if (hasActionlint.code !== 0) {
    builds.push(
      ctx.sh`find ${toolsDir} -maxdepth 1 -name 'actionlint-*' -delete && go build -modfile=tools/go.mod -o ${actionlintBin} github.com/rhysd/actionlint/cmd/actionlint`,
    )
  }
  if (hasMygo.code !== 0) {
    builds.push(ctx.sh`find ${toolsDir} -maxdepth 1 -name 'mygo-*' -delete && go build -o ${mygoBin} github.com/egoist/mygo/cmd/mygo`)
  }
  if (hasLayoutcheck.code !== 0) {
    builds.push(ctx.sh`find ${toolsDir} -maxdepth 1 -name 'layoutcheck-*' -delete && go build -o ${layoutcheckBin} ./cmd/layoutcheck`)
  }
  const [checkBin] = (await Promise.all(builds)) as [string]
  return { lintBin, actionlintBin, mygoBin, layoutcheckBin, checkBin }
}

async function changedFilesOnPR(ctx: any): Promise<string[] | null> {
  if (ctx.event !== 'pull_request' || !ctx.base) return null
  let target = ctx.base
  const hasBase = await ctx.sh.nothrow`git cat-file -e ${ctx.base}`
  if (hasBase.code !== 0) {
    const fetched = await ctx.sh.nothrow`git fetch origin ${ctx.base} --depth=1`
    if (fetched.code !== 0) return null
    target = 'FETCH_HEAD'
  }
  const diff = await ctx.sh.nothrow`git diff --name-only --no-renames ${target}..HEAD`
  if (diff.code !== 0) return null
  const files: string[] = diff.stdout.split('\n').filter(Boolean)
  const hasQuotedPath = files.some((f) => f.startsWith('"'))
  return files.length === 0 || hasQuotedPath ? null : files
}

const supportedInput = /^(?!\.{1,2}\/)[\w.-]+(?:\/[\w.-]+)*(?:\/\*\*)?$/

function touchesInputs(files: string[] | null, inputs: string[]) {
  if (files === null || !inputs.every((input) => supportedInput.test(input))) return true
  return files.some((f) => inputs.some((input) => (input.endsWith('/**') ? f.startsWith(input.slice(0, -2)) : f === input)))
}

export default defineWorkflow('ci', {
  on: [pullRequest({ branches: ['main'] }), push({ branches: ['main'] })],
})
  .job('static', {
    image: 'golang:1.27.3-bookworm',
    checkout: { depth: 2 },
    egress: baseEgress,
    steps: [
      {
        name: '靜態檢查與 Windows 交叉建置',
        do: async (ctx) => {
          const files = await changedFilesOnPR(ctx)
          const hasCode = files === null || files.some((f) => !f.endsWith('.md') && !f.startsWith('docs/'))

          if (!hasCode) {
            const { stdout: homeOut } = await ctx.sh`printf %s "$HOME"`
            const { stdout: checkHashOut } = await ctx.sh`bash -lc ${checkHashCmd}`
            const checkDir = `${homeOut.trim() || '/root'}/.cache/kuramai-check`
            const checkHash = checkHashOut.trim().slice(0, 16)
            await cache({
              key: `kuramai-check-linux-amd64-${checkHash}`,
              paths: ['~/.cache/kuramai-check'],
              restoreKeys: ['kuramai-check-linux-amd64-'],
            }).do(ctx)
            const checkBin = await ensureCheckBin(ctx, checkDir, checkHash)
            await ctx.sh`${checkBin} doc-sizes && ${checkBin} privacy-guard`
            return
          }

          const [{ home, checkDir, checkHash, goCache, goModCache }, toolsHash] = await Promise.all([
            restoreJobCaches(ctx, { kind: 'static', withCheckBin: true }),
            restoreStaticTools(ctx),
          ])
          const { lintBin, actionlintBin, mygoBin, layoutcheckBin, checkBin } = await ensureStaticTools(
            ctx,
            toolsHash,
            `${home}/.cache/kuramai-tools`,
            checkDir,
            checkHash,
          )
          const testTmp = await prepareTestTmp(ctx)
          await ctx.sh`GOLANGCI_LINT=${lintBin} ACTIONLINT=${actionlintBin} MYGO=${mygoBin} LAYOUTCHECK=${layoutcheckBin} ${checkBin} static`
          await ctx.sh`${checkBin} windows`
          await ctx.sh`TMPDIR=${testTmp} GOLANGCI_LINT=${lintBin} ACTIONLINT=${actionlintBin} go test ./cmd/check`
          await trimCaches(ctx, goCache, goModCache)
        },
      },
    ],
  })
  .job('core', {
    image: 'golang:1.27.3-bookworm',
    checkout: { depth: 2 },
    inputs: coreInputs,
    egress: baseEgress,
    steps: [
      {
        name: '核心套件測試與 race 檢查',
        cache: { inputs: coreInputs },
        do: async (ctx) => {
          if (!touchesInputs(await changedFilesOnPR(ctx), coreInputs)) return
          const { goCache, goModCache } = await restoreJobCaches(ctx, { kind: 'core' })
          const testTmp = await prepareTestTmp(ctx)
          await Promise.all([
            ctx.sh`TMPDIR=${testTmp} go test ./cmd/cloudflare-guard ./cmd/kuramai ./cmd/layoutcheck ./cmd/mygodocs ./cmd/reply-language ./cmd/seed ./cmd/upgrade-mygo ./internal/... ./rates/... ./rules/... ./seed/... ./reconcile ./app/ios/iosnative && go test ./cmd/ioscache ./cliproto`,
            ctx.sh`TMPDIR=${testTmp} go test -race -skip '^(TestSeededReadsStayUnderTheLatencyLimit|TestEveryStepMatchesAFullReplay)$' ./internal/guitest ./ledger/... ./screen/... ./sync/...`,
          ])
          await ctx.sh`TMPDIR=${testTmp} go test -count=1 -run '^(TestSeededReadsStayUnderTheLatencyLimit|TestEveryStepMatchesAFullReplay)$' ./ledger`
          await trimCaches(ctx, goCache, goModCache)
        },
      },
    ],
  })
  .job('ios', {
    image: 'golang:1.27.3-bookworm',
    matrix: { shard: ['1/2', '2/2'] },
    checkout: { depth: 2 },
    inputs: iosInputs,
    egress: iosEgress,
    steps: [
      {
        name: 'app/ios 分片 race 測試',
        cache: { inputs: iosInputs },
        do: async (ctx) => {
          if (!touchesInputs(await changedFilesOnPR(ctx), iosInputs)) return
          const { checkDir, checkHash, goCache, goModCache } = await restoreJobCaches(ctx, {
            kind: 'ios',
            withApt: true,
            withCheckBin: true,
          })
          const checkBin = await ensureCheckBin(ctx, checkDir, checkHash)
          await ctx.sh`${checkBin} test-shard -race -shard ${ctx.matrix.shard} -workers 2 ./app/ios`
          await trimCaches(ctx, goCache, goModCache)
        },
      },
    ],
  })
  .requireAll('check', { needs: ['static', 'core', 'ios'] })
