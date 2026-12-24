# syntax=docker/dockerfile:1
#
# Builds Echis from this folder and puts it in an image with the tools of the agents:
#   docker compose up -d --build        (or: docker build -t echis .)
#
# The interface and the server are built on the machine's own architecture; in a multi-arch build only the
# tools of the final image are emulated.
FROM --platform=$BUILDPLATFORM node:24-trixie-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build:static

FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS server
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party/ third_party/
RUN go mod download
COPY . .
COPY --from=web /src/web/out server/webui/dist
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -tags embedui -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /echis ./cmd/echis

# The scanners written in Go, from the source of their latest releases: the ready-made files were built with
# older versions of Go and of these libraries, which have known flaws. Go checks every module it downloads.
FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS scanners
ARG TARGETOS TARGETARCH
RUN cat > /usr/local/bin/build-tool <<'SH'
#!/bin/sh
# build-tool <repository> <tag> <commit> <package> <linker flags> <module@version>...
set -eu
repo=$1 tag=$2 commit=$3 package=$4 flags=$5; shift 5
git -c advice.detachedHead=false clone -q --depth 1 --branch "$tag" "https://github.com/$repo.git" /src
cd /src && test "$(git rev-parse HEAD)" = "$commit"
go get "$@" && go mod tidy
CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w $flags" -o "/out/${repo#*/}" "$package"
rm -rf /src
SH
RUN chmod +x /usr/local/bin/build-tool && mkdir /out
RUN build-tool ffuf/ffuf v2.3.0 256c1b02499f5f8672af965d4ad7a321d606bc65 . \
      "-X github.com/ffuf/ffuf/v2/pkg/ffuf.VERSION=2.3.0 -X github.com/ffuf/ffuf/v2/pkg/ffuf.VERSION_APPENDIX=" \
      golang.org/x/net@v0.65.0 golang.org/x/crypto@v0.62.0 golang.org/x/text@v0.45.0
RUN build-tool gitleaks/gitleaks v8.30.1 83d9cd684c87d95d656c1458ef04895a7f1cbd8e . \
      "-X github.com/zricethezav/gitleaks/v8/version.Version=8.30.1" \
      golang.org/x/net@v0.65.0 golang.org/x/crypto@v0.62.0 golang.org/x/text@v0.45.0 github.com/klauspost/compress@v1.21.0
RUN build-tool projectdiscovery/nuclei v3.11.1 a8c88feb4a1c8e961b7902534ce3af97e9d524a4 ./cmd/nuclei "" \
      golang.org/x/net@v0.65.0 golang.org/x/crypto@v0.62.0 golang.org/x/text@v0.45.0 golang.org/x/mod@v0.44.0 \
      github.com/klauspost/compress@v1.21.0 github.com/go-git/go-git/v5@v5.19.5 google.golang.org/grpc@v1.86.0 \
      github.com/go-jose/go-jose/v4@v4.1.9 github.com/bytedance/sonic@v1.16.0

# John the Ripper "jumbo", which john_crack needs: Debian only has the basic version. On amd64 it uses AVX2
# and changes to a second program on older processors.
FROM debian:trixie-slim AS john
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates git build-essential libssl-dev zlib1g-dev
WORKDIR /opt/john
RUN git init -q . && git fetch -q --depth 1 https://github.com/openwall/john.git ea6b98c095559785903a10d51c47d90aafcc52c8 \
    && git checkout -q FETCH_HEAD
RUN if [ "$(dpkg --print-architecture)" = amd64 ]; then \
      cp -r /opt/john /opt/older && cd /opt/older/src \
      && ./configure --disable-native-tests --enable-simd=sse2 && make -s -j"$(nproc)" \
      && cp ../run/john /opt/john/run/john-sse2 && cd /opt/john/src \
      && ./configure --disable-native-tests --enable-simd=avx2 \
           CPPFLAGS='-DCPU_FALLBACK -DCPU_FALLBACK_BINARY="\"john-sse2\""'; \
    else cd /opt/john/src && ./configure --disable-native-tests; fi \
    && make -s -j"$(nproc)"

# Hydra 9.9: the 9.5 of Debian ignores the port in PostgreSQL, so it never finds the password on another
# port, and has flaws that a malicious target could use.
FROM debian:trixie-slim AS hydra
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates git build-essential pkg-config libssl-dev zlib1g-dev libssh-dev libpq-dev libpcre2-dev \
      default-libmysqlclient-dev freerdp3-dev libwinpr3-dev libmongoc-dev libbson-dev \
      freetds-dev libidn-dev libgcrypt20-dev
WORKDIR /opt/hydra
RUN git -c advice.detachedHead=false clone -q --depth 1 --branch v9.9 https://github.com/vanhauser-thc/thc-hydra.git . \
    && test "$(git rev-parse HEAD)" = bcd14dc4b3e0798a52227468a1b4a646475f891a \
    && ./configure --disable-xhydra > configure.txt && make -s -j"$(nproc)" && strip hydra

FROM python:3.12-slim-trixie
ARG TARGETARCH
# Common tools: ripgrep / curl / vim plus a few usual recon ones (adjust as needed).
# Node 24.x comes from NodeSource. Debian 13, because the passt of Debian 12 does not work as root.
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates bubblewrap passt iproute2 hydra libsybdb5 sqlmap ripgrep curl wget vim git jq unzip \
      dnsutils iputils-ping netcat-openbsd inetutils-telnet whois nmap procps \
    && curl -fsSL https://deb.nodesource.com/setup_24.x | bash - \
    && apt-get install -y --no-install-recommends nodejs \
    && rm -rf /var/lib/apt/lists/*
# The browser MCP and playwright-cli, with the Chromium that the MCP expects: each release of Playwright only
# opens its own. Nothing is downloaded at runtime. /usr/bin/chromium is for the api-recon skill.
RUN npm install -g @playwright/mcp@latest @playwright/cli@latest \
    && playwright-cli --version \
    && node "$(npm root -g)/@playwright/mcp/node_modules/playwright/cli.js" install --with-deps chromium \
    && ln -s /root/.cache/ms-playwright/chromium-*/chrome-linux*/chrome /usr/bin/chromium && chromium --version \
    && rm -rf /var/lib/apt/lists/*
# Code analysis (SAST) scanners, pinned. Semgrep gets its own environment so its
# dependencies never mix with the Python used by agents.
RUN python -m venv /opt/semgrep \
    && /opt/semgrep/bin/pip install --no-cache-dir semgrep==1.190.0 \
    && ln -s /opt/semgrep/bin/semgrep /opt/semgrep/bin/pysemgrep /usr/local/bin/ \
    && case "${TARGETARCH:-$(dpkg --print-architecture)}" in \
         amd64) t=64bit; \
           ts=c9504e6ff8184b91e8e7266c84ad8538f76347f1e5488e07cb083855883cd9a6; \
           hs=6e23e5a51c4be627243c31300c3b00f0aa8582d8de691c6be1d0a0b4e4108b67 ;; \
         arm64) t=ARM64; \
           ts=fd74c0251b136a68532f1cdbe38c3a52c2da1b4f11b0b81f643babfbc36ca595; \
           hs=24238c8ce1fd697755db00a229378c629e1f99bef43649e26632e845c3dcf0ea ;; \
         *) echo "unsupported architecture" >&2; exit 1 ;; \
       esac \
    && curl -fsSL -o /tmp/trivy.tgz "https://github.com/aquasecurity/trivy/releases/download/v0.77.0/trivy_0.77.0_Linux-${t}.tar.gz" \
    && curl -fsSL -o /tmp/trufflehog.tgz "https://github.com/trufflesecurity/trufflehog/releases/download/v3.101.0/trufflehog_3.101.0_linux_${TARGETARCH:-$(dpkg --print-architecture)}.tar.gz" \
    && printf '%s  /tmp/trivy.tgz\n%s  /tmp/trufflehog.tgz\n' "$ts" "$hs" | sha256sum -c - \
    && tar -xzf /tmp/trivy.tgz -C /usr/local/bin trivy \
    && tar -xzf /tmp/trufflehog.tgz -C /usr/local/bin trufflehog \
    && rm /tmp/trivy.tgz /tmp/trufflehog.tgz \
    && semgrep --version && trivy --version && trufflehog --version
# Gitleaks, Nuclei and ffuf, from the stage above, and the templates of Nuclei, pinned.
COPY --from=scanners /out/ /usr/local/bin/
RUN git clone -q --depth 1 --branch v10.5.4 https://github.com/projectdiscovery/nuclei-templates.git /opt/nuclei-templates \
    && test "$(git -C /opt/nuclei-templates rev-parse HEAD)" = e7a2f7f0267cc447568b0463bf398a85685e6793 \
    && rm -rf /opt/nuclei-templates/.git \
    && gitleaks version && nuclei -version && ffuf -V
# Over the one of the package, which brings the libraries. Without one of them a service would be missing.
COPY --from=hydra /opt/hydra/hydra /usr/bin/hydra
RUN hydra -h > /tmp/hydra.txt; ! ldd /usr/bin/hydra | grep 'not found' && grep -q 'Hydra v9.9' /tmp/hydra.txt \
    && for s in ftp mongodb mssql mysql postgres rdp redis smb ssh telnet vnc; do \
         grep '^Supported services' /tmp/hydra.txt | grep -qE "[ :]$s([[ ]|$)" || { echo "hydra without $s" >&2; exit 1; }; \
       done && rm /tmp/hydra.txt
COPY --from=john /opt/john/run /opt/john/run
# Not a link: john looks for its files next to the path it was called by.
RUN printf '#!/bin/sh\nexec /opt/john/run/john "$@"\n' > /usr/local/bin/john && chmod +x /usr/local/bin/john \
    && john --list=build-info
WORKDIR /app
COPY --from=server /echis /app/echis
# Supervisor script: decides by the exit code whether to start again; the one-click update needs it to swap.
# It also forwards SIGTERM to echis: docker stop only signals PID 1, and without forwarding echis would
# never get it, could not shut down cleanly and would be killed with SIGKILL 10 seconds later.
COPY start.sh /app/start.sh
RUN chmod +x /app/echis /app/start.sh
COPY skills/ /app/skills/
COPY LICENSE /app/LICENSE
COPY web/LICENSE /app/LICENSE-interface
# data/ has the files of the tasks. The login key stays out of it, because the panel lists that folder.
# data/ can be on a disk where the files belong to the user of the host (such as a Windows one): without
# this, git refuses the repositories that the agents clone there.
RUN git config --system safe.directory '*'
ENV ECHIS_KEY_DIR=/app/keys
RUN mkdir -m 700 /app/keys
VOLUME ["/app/data", "/app/keys"]
EXPOSE 8787 8788
ENTRYPOINT ["/app/start.sh"]
CMD ["-addr", ":8787", "-proxy", ":8788"]
