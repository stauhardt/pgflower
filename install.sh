#!/usr/bin/env bash
# ──────────────────────────────────────────────────────────────────────────────
# pgflower — installer (macOS / Linux)
#
# Downloads the prebuilt binary from GitHub Releases (you do NOT need Go).
# If you run it inside a clone of the repo and the download fails, it builds
# from source.
#
#   curl -fsSL https://raw.githubusercontent.com/stauhardt/pgflower/main/install.sh | bash
#
# Variables:
#   PGFLOWER_INSTALL_DIR   destination (default: ~/.local/bin)
# ──────────────────────────────────────────────────────────────────────────────
set -euo pipefail

REPO="stauhardt/pgflower"
TOOL="pgflower"
INSTALL_DIR="${PGFLOWER_INSTALL_DIR:-$HOME/.local/bin}"

say() { printf '%s\n' "$*"; }

# ── detect platform ────────────────────────────────────────────────────────────
os="$(uname -s)"; arch="$(uname -m)"
case "$os" in
  Darwin) os="darwin" ;;
  Linux)  os="linux" ;;
  *) say "❌  Unsupported OS for this script: $os"
     say "    (On Windows? use install.ps1 from PowerShell)"; exit 1 ;;
esac
case "$arch" in
  x86_64|amd64)  arch="amd64" ;;
  arm64|aarch64) arch="arm64" ;;
  *) say "❌  Unsupported architecture: $arch"; exit 1 ;;
esac

asset="${TOOL}-${os}-${arch}"
url="https://github.com/${REPO}/releases/latest/download/${asset}"
sums_url="https://github.com/${REPO}/releases/latest/download/checksums.txt"

say ""
say "🐘  Installing pgflower (${os}/${arch})..."

mkdir -p "$INSTALL_DIR"
tmp="$(mktemp)"
sums="$(mktemp)"
trap 'rm -f "$tmp" "$sums"' EXIT

verify_sha256() {
  # verify_sha256 <file> <sha256_file> <expected_asset>
  local file="$1" sums_file="$2" expected="$3"
  # Expected line looks like: "<sha>  asset"
  local line expected_sha
  line="$(grep -F "  ${expected}" "$sums_file" 2>/dev/null || true)"
  if [ -z "$line" ]; then
    say "❌  Could not find the checksum for ${expected} in checksums.txt"
    return 1
  fi
  expected_sha="$(printf '%s' "$line" | awk '{print $1}')"
  local actual_sha
  if command -v sha256sum >/dev/null 2>&1; then
    actual_sha="$(sha256sum "$file" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual_sha="$(shasum -a 256 "$file" | awk '{print $1}')"
  else
    say "⚠️   Neither sha256sum nor shasum found — skipping verification."
    return 0
  fi
  if [ "$expected_sha" != "$actual_sha" ]; then
    say "❌  SHA256 mismatch for ${expected}"
    say "    expected: $expected_sha"
    say "    actual:   $actual_sha"
    return 1
  fi
  return 0
}

if curl -fsSL "$url" -o "$tmp" && curl -fsSL "$sums_url" -o "$sums"; then
  if verify_sha256 "$tmp" "$sums" "$asset"; then
    install -m 0755 "$tmp" "$INSTALL_DIR/$TOOL"
    say "✅  Downloaded, verified and installed → $INSTALL_DIR/$TOOL"
  else
    say "    Refusing to install a binary with an invalid checksum. See:"
    say "    https://github.com/${REPO}/releases/latest"
    exit 1
  fi
else
  say "⚠️   Could not download the release ($url)."
  script_dir="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" 2>/dev/null && pwd || true)"
  if [ -n "$script_dir" ] && [ "${script_dir}" != "." ] && [ -f "${script_dir}/go.mod" ] && command -v go >/dev/null 2>&1; then
    say "🔨  Building from source (go build)..."
    (cd "$script_dir" && go build -ldflags="-s -w -X main.version=dev" -o "$INSTALL_DIR/$TOOL" .)
    say "✅  Built and installed → $INSTALL_DIR/$TOOL"
  else
    say "    To verify the binary, clone the repo (which includes checksums.txt)"
    say "    and run:  sha256sum -c dist/checksums.txt"
    say "    Or install Go and re-run the installer."
    exit 1
  fi
fi

# ── runtime deps (warning only) ────────────────────────────────────────────────
missing=()
for dep in psql pg_dump pg_restore ssh; do
  command -v "$dep" >/dev/null 2>&1 || missing+=("$dep")
done
if [ ${#missing[@]} -gt 0 ]; then
  say ""
  say "⚠️   Missing runtime tools: ${missing[*]}"
  say "    macOS:  brew install postgresql"
  say "    Debian: sudo apt install postgresql-client openssh-client"
fi

# ── PATH ────────────────────────────────────────────────────────────────────────
case ":$PATH:" in
  *":$INSTALL_DIR:"*) : ;;
  *)
    rc="$HOME/.$(basename "${SHELL:-bash}")rc"
    say ""
    say "⚠️   $INSTALL_DIR is not in your PATH. Add to $rc:"
    say '       export PATH="$HOME/.local/bin:$PATH"'
    say "    then run:  source $rc"
    ;;
esac

say ""
say "🚀  Done. Run:  pgflower      (help: pgflower --help)"
