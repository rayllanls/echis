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
FROM python:3.12-slim-bookworm
ARG TARGETARCH
# Common tools: ripgrep / curl / vim plus a few usual recon ones (adjust as needed).
# Node 20.x comes from NodeSource: bookworm's own apt nodejs is 18 and Playwright needs >=20.
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates bubblewrap ripgrep curl wget vim git jq unzip \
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
