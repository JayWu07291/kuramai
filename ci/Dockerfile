ARG GO_VERSION=1.27.3
FROM golang:${GO_VERSION}-bookworm

LABEL org.opencontainers.image.source="https://github.com/JayWu07291/kuramai"
LABEL org.opencontainers.image.description="Prebuilt Linux CI image for Kuramai"

SHELL ["/bin/bash", "-o", "pipefail", "-c"]

RUN apt-get update -qq \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends \
       jq \
       libglib2.0-0 \
       libpango-1.0-0 \
       libpangocairo-1.0-0 \
       libfontconfig1 \
       fonts-dejavu-core \
       fonts-wqy-microhei \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /tmp/ci-deps
COPY go.mod go.sum ./
COPY tools/go.mod tools/go.sum ./tools/

RUN set -eux \
    && go mod download \
    && go build -o /usr/local/bin/mygo github.com/egoist/mygo/cmd/mygo \
    && go build -modfile=tools/go.mod -o /usr/local/bin/actionlint github.com/rhysd/actionlint/cmd/actionlint \
    && ver="$(awk '$1=="github.com/golangci/golangci-lint/v2"{print $2}' tools/go.mod)" \
    && test -n "$ver" \
    && bare="${ver#v}" \
    && name="golangci-lint-${bare}-linux-amd64" \
    && base="https://github.com/golangci/golangci-lint/releases/download/${ver}" \
    && curl -sSfLO "${base}/${name}.tar.gz" \
    && curl -sSfL "${base}/golangci-lint-${bare}-checksums.txt" | grep -E " ${name//./\\.}\\.tar\\.gz$" | sha256sum -c - \
    && tar -xzf "${name}.tar.gz" \
    && mv "${name}/golangci-lint" /usr/local/bin/golangci-lint \
    && mygo_dir="$(go list -m -f '{{.Dir}}' github.com/egoist/mygo)" \
    && manifest="${mygo_dir}/plugins/sqlite/internal/sqlitecore/mygo-plugin.json" \
    && so_url="$(jq -r '.libraries[0].files["linux-amd64"].url' "$manifest")" \
    && so_sha="$(jq -r '.libraries[0].files["linux-amd64"].sha256' "$manifest")" \
    && test -n "$so_url" && test -n "$so_sha" \
    && mkdir -p /opt/kuramai \
    && curl -sSfL "$so_url" -o /opt/kuramai/libSqlitecore.so \
    && echo "${so_sha}  /opt/kuramai/libSqlitecore.so" | sha256sum -c - \
    && go build std github.com/egoist/mygo github.com/egoist/mygo/ui github.com/egoist/mygo/plugins/sqlite github.com/kubai087/kubai-icons/packages/mygo/line rsc.io/qr \
    && go build -race std github.com/egoist/mygo github.com/egoist/mygo/ui github.com/egoist/mygo/plugins/sqlite github.com/kubai087/kubai-icons/packages/mygo/line rsc.io/qr \
    && GOOS=windows go build std github.com/egoist/mygo/plugins/sqlite golang.org/x/sys/windows rsc.io/qr \
    && find /go/pkg/mod/cache/download -name '*.zip' -delete 2>/dev/null || true \
    && rm -rf /tmp/ci-deps

WORKDIR /workspace
ENV GOLANGCI_LINT=/usr/local/bin/golangci-lint \
    ACTIONLINT=/usr/local/bin/actionlint \
    MYGO=/usr/local/bin/mygo \
    MYGO_NATIVE_SQLITECORE=/opt/kuramai/libSqlitecore.so \
    GOTOOLCHAIN=local
