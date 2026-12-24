#!/usr/bin/env bash
# Builds Echis and its release packages.
#
# The default mode builds one target and embeds the already-exported frontend.
# `./build.sh --release` builds and packages the Linux targets: the commands of the agents need Linux.
#
# Environment variables:
#   ECHIS_TARGET_OS=linux             One target OS in single-target mode.
#   ECHIS_TARGET_ARCH=amd64           One target arch in single-target mode.
#   ECHIS_TARGETS=linux/amd64,...     Comma-separated targets for multi-target mode.
#   ECHIS_BUILD_VERSION=v0.3.3        Version embedded in the binary and archive name.
#   ECHIS_OUTPUT=/path/to/echis       Explicit binary path in single-target mode.
#   ECHIS_OUTPUT_DIR=dist             Directory for default binary paths.
#   ECHIS_PACKAGE=1                   Create a zip archive for each target.
#   ECHIS_PACKAGE_DIR=dist            Directory for release archives.
#   ECHIS_COMPRESS=off                UPX mode: off, auto, or required.
#   ECHIS_UPX_ARGS="--best --lzma"    Arguments passed to UPX.
#   ECHIS_SKIP_FRONTEND=1             Reuse server/webui/dist (for CI artifact builds).
#   ECHIS_SKIP_NPM_CI=1               Skip npm ci while rebuilding the frontend.
#   ECHIS_GOSUMDB=sum.golang.org      Go checksum database.
set -euo pipefail

cd "$(cd "$(dirname "$0")" && pwd)"

info() { printf '\033[36m[*]\033[0m %s\n' "$*"; }
ok() { printf '\033[32m[+]\033[0m %s\n' "$*"; }
warn() { printf '\033[33m[!]\033[0m %s\n' "$*" >&2; }
die() { printf '\033[31m[x]\033[0m %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage:
  ./build.sh                         Build for the current system and architecture
  ./build.sh --target linux/amd64   Build one given target
  ./build.sh --release               Build and package the Linux targets

Options:
  --release              Build the Linux targets and create the zips
  --target OS/ARCH       Set a single target, such as windows/amd64
  --upx                  Force UPX compression (may break some Linux environments)
  --no-compress          No UPX, only the Go linker's stripping and the zip compression
  --help                 Show this help

ECHIS_TARGETS overrides the list of targets, for example:
  ECHIS_TARGETS=linux/amd64,windows/amd64 ./build.sh --release
EOF
}

RELEASE_TARGETS_DEFAULT="linux/amd64,linux/arm64"
ECHIS_RELEASE="${ECHIS_RELEASE:-0}"
ECHIS_COMPRESS="${ECHIS_COMPRESS:-off}"
ECHIS_PACKAGE="${ECHIS_PACKAGE:-0}"

while [ "$#" -gt 0 ]; do
  case "$1" in
    --release)
      ECHIS_RELEASE=1
      ECHIS_PACKAGE=1
      shift
      ;;
    --target)
      [ "$#" -ge 2 ] || die "--target needs an OS/ARCH argument"
      target_arg="$2"
      case "$target_arg" in
        */*)
          ECHIS_TARGET_OS="${target_arg%%/*}"
          ECHIS_TARGET_ARCH="${target_arg##*/}"
          ECHIS_TARGETS="$target_arg"
          ;;
        *) die "the target must be OS/ARCH, such as linux/amd64" ;;
      esac
      shift 2
      ;;
    --no-compress)
      ECHIS_COMPRESS=0
      shift
      ;;
    --upx)
      ECHIS_COMPRESS=required
      shift
      ;;
    --help|-h)
      usage
      exit 0
      ;;
    *) die "unknown argument: $1 (see --help)" ;;
  esac
done

command -v go >/dev/null 2>&1 || die "Go not found (Go 1.26 or later is required)"

ECHIS_GOSUMDB="${ECHIS_GOSUMDB:-sum.golang.org}"
if [ -z "${ECHIS_BUILD_VERSION:-}" ]; then
  if command -v git >/dev/null 2>&1 && git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    ECHIS_BUILD_VERSION="$(git describe --tags --always --dirty)"
  else
    ECHIS_BUILD_VERSION="dev"
  fi
fi
# Release tags are commonly passed as v0.3.3; keep the binary version consistent.
ECHIS_BUILD_VERSION="${ECHIS_BUILD_VERSION#v}"
ECHIS_OUTPUT_DIR="${ECHIS_OUTPUT_DIR:-dist}"
ECHIS_PACKAGE_DIR="${ECHIS_PACKAGE_DIR:-$ECHIS_OUTPUT_DIR}"
ECHIS_UPX_ARGS="${ECHIS_UPX_ARGS:---best --lzma}"

if [ "${ECHIS_RELEASE}" = "1" ]; then
  ECHIS_TARGETS="${ECHIS_TARGETS:-$RELEASE_TARGETS_DEFAULT}"
else
  ECHIS_TARGET_OS="${ECHIS_TARGET_OS:-$(GOSUMDB="$ECHIS_GOSUMDB" go env GOOS)}"
  ECHIS_TARGET_ARCH="${ECHIS_TARGET_ARCH:-$(GOSUMDB="$ECHIS_GOSUMDB" go env GOARCH)}"
  ECHIS_TARGETS="${ECHIS_TARGETS:-${ECHIS_TARGET_OS}/${ECHIS_TARGET_ARCH}}"
fi

if [ "${ECHIS_SKIP_FRONTEND:-0}" = "1" ]; then
  [ -d server/webui/dist ] || die "ECHIS_SKIP_FRONTEND=1 but server/webui/dist does not exist"
else
  command -v npm >/dev/null 2>&1 || die "npm not found (the static frontend build needs Node.js/npm)"
  command -v rsync >/dev/null 2>&1 || die "rsync not found"
  info "Building the static frontend"
  if [ "${ECHIS_SKIP_NPM_CI:-0}" != "1" ]; then
    (cd web && npm ci)
  fi
  (cd web && npm run build:static)
  info "Copying the frontend to server/webui/dist"
  mkdir -p server/webui/dist
  rsync -a --delete web/out/ server/webui/dist/
fi

compress_binary() {
  binary="$1"
  goos="$2"
  case "$ECHIS_COMPRESS" in
    0|off|false|none)
      info "Skipping UPX: $binary"
      return 0
      ;;
    auto|required|true|1) ;;
    *) die "ECHIS_COMPRESS must be off, auto or required" ;;
  esac

  if ! command -v upx >/dev/null 2>&1; then
    if [ "$ECHIS_COMPRESS" = "required" ]; then
      die "ECHIS_COMPRESS=required but upx was not found"
    fi
    warn "upx not found, keeping the linker's output: $binary"
    return 0
  fi

  before=$(wc -c < "$binary" | tr -d ' ')
  upx_args="$ECHIS_UPX_ARGS"
  [ "$goos" = "darwin" ] && upx_args="$upx_args --force-macos"
  # shellcheck disable=SC2086
  if ! upx $upx_args -- "$binary"; then
    if [ "$ECHIS_COMPRESS" = "required" ]; then
      die "UPX compression failed: $binary"
    fi
    warn "UPX does not support this target format, keeping the uncompressed binary: $binary"
    return 0
  fi
  after=$(wc -c < "$binary" | tr -d ' ')
  ok "UPX compression finished: $binary (${before} -> ${after} bytes)"
}

package_binary() {
  binary="$1"
  goos="$2"
  goarch="$3"
  package_name="echis-${ECHIS_BUILD_VERSION}-${goos}-${goarch}"
  package_root="${ECHIS_PACKAGE_DIR}/${package_name}"
  archive="${ECHIS_PACKAGE_DIR}/${package_name}.zip"

  command -v zip >/dev/null 2>&1 || die "packaging needs zip"
  rm -rf "$package_root" "$archive"
  mkdir -p "$package_root"
  cp "$binary" "$package_root/"
  # The supervisor script is the official entry point: the one-click update relies on it to start the
  # process again after it exits; running echis directly would never come back. Only ship the target's own.
  if [ "$goos" = "windows" ]; then
    cp start.bat "$package_root/"
  else
    cp start.sh "$package_root/"
    chmod +x "$package_root/start.sh"
  fi
  cp -R skills "$package_root/"
  cp config.example.json "$package_root/"
  cp README.md README.pt-BR.md LICENSE "$package_root/"
  [ "$goos" != linux ] || cp echis.apparmor "$package_root/"
  cp web/LICENSE "$package_root/LICENSE-interface"   # the template the interface started from
  (cd "$ECHIS_PACKAGE_DIR" && zip -q -r -9 "$(basename "$archive")" "$(basename "$package_root")")
  rm -rf "$package_root"
  ok "Release archive: $archive"
}

build_target() {
  target="$1"
  case "$target" in
    */*) ;;
    *) die "invalid target: $target (must be OS/ARCH)" ;;
  esac
  goos="${target%%/*}"
  goarch="${target##*/}"
  case "$goos" in
    linux|darwin|windows) ;;
    *) die "unsupported system: $goos (linux, darwin and windows are supported)" ;;
  esac

  binary_name="echis"
  [ "$goos" = "windows" ] && binary_name="echis.exe"
  if [ -n "${ECHIS_OUTPUT:-}" ] && [ "$ECHIS_RELEASE" != "1" ]; then
    output="$ECHIS_OUTPUT"
  else
    output="${ECHIS_OUTPUT_DIR}/echis-${goos}-${goarch}/${binary_name}"
  fi
  mkdir -p "$(dirname "$output")"

  info "Building ${goos}/${goarch}, version ${ECHIS_BUILD_VERSION}"
  GOSUMDB="$ECHIS_GOSUMDB" \
  CGO_ENABLED=0 \
  GOOS="$goos" \
  GOARCH="$goarch" \
  go build \
    -tags embedui \
    -trimpath \
    -ldflags "-s -w -buildid= -X main.version=${ECHIS_BUILD_VERSION}" \
    -o "$output" \
    ./cmd/echis

  compress_binary "$output" "$goos"
  if command -v file >/dev/null 2>&1; then file "$output"; fi
  if [ "$ECHIS_PACKAGE" = "1" ]; then package_binary "$output" "$goos" "$goarch"; fi
  ok "Build finished: $output"
}

write_checksums() {
  [ "$ECHIS_PACKAGE" = "1" ] || return 0
  checksum_file="$ECHIS_PACKAGE_DIR/SHA256SUMS"
  if command -v sha256sum >/dev/null 2>&1; then
    (cd "$ECHIS_PACKAGE_DIR" && for archive in *.zip; do sha256sum "$archive"; done > "$(basename "$checksum_file")")
  elif command -v shasum >/dev/null 2>&1; then
    (cd "$ECHIS_PACKAGE_DIR" && for archive in *.zip; do shasum -a 256 "$archive"; done > "$(basename "$checksum_file")")
  else
    warn "sha256sum or shasum not found, skipping SHA256SUMS"
    return 0
  fi
  ok "Checksums: $checksum_file"
}

mkdir -p "$ECHIS_OUTPUT_DIR"
if [ "$ECHIS_PACKAGE" = "1" ]; then mkdir -p "$ECHIS_PACKAGE_DIR"; fi

old_ifs="$IFS"
IFS=','
read -r -a targets <<< "$ECHIS_TARGETS"
IFS="$old_ifs"
[ "${#targets[@]}" -gt 0 ] || die "ECHIS_TARGETS cannot be empty"
for target in "${targets[@]}"; do
  target="${target//[[:space:]]/}"
  [ -n "$target" ] || continue
  build_target "$target"
done

if [ "$ECHIS_PACKAGE" = "1" ]; then
  write_checksums
  info "Release packages created in: $ECHIS_PACKAGE_DIR"
fi
