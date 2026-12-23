# syntax=docker/dockerfile:1
#
# Runtime image (nothing is compiled in it): common tools plus a **prebuilt single Linux binary**.
# The CI binaries job cross-compiles it (pure Go, no QEMU) and places it by architecture in
# dist/<TARGETARCH>/artex of the build context. In a multi-arch build arm64 then only emulates the
# apt layer and not the Next/Go builds, which is much faster.
#
# To build the image by hand, prepare the binary first:
#   cd web && npm run build:static && cd ..
#   cp -r web/out server/webui/dist
#   CGO_ENABLED=0 GOARCH=amd64 go build -tags embedui -o dist/amd64/artex ./cmd/artex
#   docker build -t artex:local .
FROM python:3.12-slim-trixie
ARG TARGETARCH
# Common tools: ripgrep / curl / vim plus a few usual recon ones (adjust as needed).
# Node 20.x comes from NodeSource. Debian 13, because the passt of Debian 12 does not work as root.
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates bubblewrap passt iproute2 hydra john sqlmap ripgrep curl wget vim git jq unzip \
      dnsutils iputils-ping netcat-openbsd inetutils-telnet whois nmap \
    && curl -fsSL https://deb.nodesource.com/setup_20.x | bash - \
    && apt-get install -y --no-install-recommends nodejs \
    && rm -rf /var/lib/apt/lists/*
# Playwright MCP and CLI are preinstalled (global), so npx downloads nothing at runtime.
# @playwright/mcp: the browser MCP is just `npx @playwright/mcp` (already global, no -y/@latest needed).
# @playwright/cli: provides playwright-cli; --help checks that it runs.
# Then playwright (which manages the browsers), with --with-deps to include chromium and its system
# dependencies, so MCP/CLI work on first start in the container without downloading a browser.
RUN npm install -g @playwright/mcp@latest @playwright/cli@latest playwright@latest \
    && playwright-cli --help \
    && playwright install --with-deps chromium \
    && rm -rf /var/lib/apt/lists/*
# Code analysis (SAST) scanners, pinned. Semgrep gets its own environment so its
# dependencies never mix with the Python used by agents.
RUN python -m venv /opt/semgrep \
    && /opt/semgrep/bin/pip install --no-cache-dir semgrep==1.190.0 \
    && ln -s /opt/semgrep/bin/semgrep /opt/semgrep/bin/pysemgrep /usr/local/bin/ \
    && case "${TARGETARCH:-$(dpkg --print-architecture)}" in \
         amd64) g=x64; t=64bit; \
           gs=551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb; \
           ts=c9504e6ff8184b91e8e7266c84ad8538f76347f1e5488e07cb083855883cd9a6; \
           hs=6e23e5a51c4be627243c31300c3b00f0aa8582d8de691c6be1d0a0b4e4108b67 ;; \
         arm64) g=arm64; t=ARM64; \
           gs=e4a487ee7ccd7d3a7f7ec08657610aa3606637dab924210b3aee62570fb4b080; \
           ts=fd74c0251b136a68532f1cdbe38c3a52c2da1b4f11b0b81f643babfbc36ca595; \
           hs=24238c8ce1fd697755db00a229378c629e1f99bef43649e26632e845c3dcf0ea ;; \
         *) echo "unsupported architecture" >&2; exit 1 ;; \
       esac \
    && curl -fsSL -o /tmp/gitleaks.tgz "https://github.com/gitleaks/gitleaks/releases/download/v8.30.1/gitleaks_8.30.1_linux_${g}.tar.gz" \
    && curl -fsSL -o /tmp/trivy.tgz "https://github.com/aquasecurity/trivy/releases/download/v0.77.0/trivy_0.77.0_Linux-${t}.tar.gz" \
    && curl -fsSL -o /tmp/trufflehog.tgz "https://github.com/trufflesecurity/trufflehog/releases/download/v3.101.0/trufflehog_3.101.0_linux_${TARGETARCH:-$(dpkg --print-architecture)}.tar.gz" \
    && printf '%s  /tmp/gitleaks.tgz\n%s  /tmp/trivy.tgz\n%s  /tmp/trufflehog.tgz\n' "$gs" "$ts" "$hs" | sha256sum -c - \
    && tar -xzf /tmp/gitleaks.tgz -C /usr/local/bin gitleaks \
    && tar -xzf /tmp/trivy.tgz -C /usr/local/bin trivy \
    && tar -xzf /tmp/trufflehog.tgz -C /usr/local/bin trufflehog \
    && rm /tmp/gitleaks.tgz /tmp/trivy.tgz /tmp/trufflehog.tgz \
    && semgrep --version && gitleaks version && trivy --version && trufflehog --version
# Target scanners, pinned: Nuclei with its templates, and ffuf. The tools nuclei_scan and ffuf_fuzz use them.
RUN case "${TARGETARCH:-$(dpkg --print-architecture)}" in \
         amd64) a=amd64; \
           ns=ea63d4ae232808cd7c6bc00d0142428e231fab59dae01042246097d195835ab6; \
           fs=b2a3c725fcb9da175159682f54d6e9149f2905b00d84d155e7efc5d599975ceb ;; \
         arm64) a=arm64; \
           ns=8044e3d9768ba0a744b2872c1a87e813006f013da97ca9f50f7661a4203bec07; \
           fs=e2d712615d53da797ee929006e41f2df5a7960a5353133db9c150ddaa22ae4e8 ;; \
         *) echo "unsupported architecture" >&2; exit 1 ;; \
       esac \
    && curl -fsSL -o /tmp/nuclei.zip "https://github.com/projectdiscovery/nuclei/releases/download/v3.11.1/nuclei_3.11.1_linux_${a}.zip" \
    && curl -fsSL -o /tmp/ffuf.tgz "https://github.com/ffuf/ffuf/releases/download/v2.3.0/ffuf_2.3.0_linux_${a}.tar.gz" \
    && printf '%s  /tmp/nuclei.zip\n%s  /tmp/ffuf.tgz\n' "$ns" "$fs" | sha256sum -c - \
    && unzip -q /tmp/nuclei.zip nuclei -d /usr/local/bin \
    && tar -xzf /tmp/ffuf.tgz -C /usr/local/bin ffuf \
    && git clone -q --depth 1 --branch v10.5.4 https://github.com/projectdiscovery/nuclei-templates.git /opt/nuclei-templates \
    && test "$(git -C /opt/nuclei-templates rev-parse HEAD)" = e7a2f7f0267cc447568b0463bf398a85685e6793 \
    && rm -rf /opt/nuclei-templates/.git /tmp/nuclei.zip /tmp/ffuf.tgz \
    && nuclei -version && ffuf -V
WORKDIR /app
# Prebuilt binary of this architecture (dist/amd64/artex or dist/arm64/artex)
COPY dist/${TARGETARCH}/artex /app/artex
# Supervisor script: decides by the exit code whether to start again; the one-click update needs it to swap.
# It also forwards SIGTERM to artex: docker stop only signals PID 1, and without forwarding artex would
# never get it, could not shut down cleanly and would be killed with SIGKILL 10 seconds later.
COPY start.sh /app/start.sh
RUN chmod +x /app/artex /app/start.sh
COPY skills/ /app/skills/
# where data/ (SQLite + jwt.key) persists
VOLUME ["/app/data"]
EXPOSE 8787 8788
ENTRYPOINT ["/app/start.sh"]
CMD ["-addr", ":8787", "-proxy", ":8788"]
