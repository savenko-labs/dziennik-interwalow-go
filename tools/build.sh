#!/usr/bin/env bash
# Build the Go/WASM site into DIST_DIR (default: ./dist, relative to repo root).
#
# Version stamp: VERSION is the first 16 hex chars of SHA-256 over, for each
# input sorted by name, the concatenation of "name + sha256hex(bytes)".
# Inputs: all *.go under internal/journal and cmd/app, styles.css,
# manifest.webmanifest, icons/* and dist/web/app.wasm.
#
# Honest limitation: the wasm binary embeds BuildVersion via -X, so the final
# wasm cannot be hashed before it is built. We therefore build the wasm
# WITHOUT -X first, hash sources+assets+that pre-version wasm, then rebuild
# the wasm embedding the resulting 16-char version. The rebuild only embeds
# the 16-character string, but the final wasm bytes may still differ, so
# VERSION is a hash over sources plus the pre-version wasm, not a strict
# hash of the shipped wasm. Set VERSION_OVERRIDE to pin the version instead
# (the wasm is then built once, directly with -X).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(dirname "$SCRIPT_DIR")"
cd "$REPO_ROOT"

# Harmless in CI, where go is already in PATH via setup-go.
export PATH="$HOME/.local/go/bin:$PATH"

DIST_DIR="${DIST_DIR:-dist}"
DIST_DIR="${DIST_DIR%/}"
case "$DIST_DIR" in
  /*) ;;
  *)
    if [ "$DIST_DIR" = "." ] || [ "$DIST_DIR" = "$REPO_ROOT" ]; then
      echo "ERROR: DIST_DIR must not be the repo root or '.'" >&2
      exit 1
    fi
    DIST_DIR="$REPO_ROOT/$DIST_DIR"
    ;;
esac
if [ "$DIST_DIR" = "/" ] || [ -z "$DIST_DIR" ]; then
  echo "ERROR: refusing unsafe DIST_DIR: '$DIST_DIR'" >&2
  exit 1
fi

TMP_BUILD="$(mktemp -d)"
trap 'rm -rf "$TMP_BUILD"' EXIT

rm -rf "$DIST_DIR"
mkdir -p "$DIST_DIR/web"

build_wasm() {
  local ldflags="$1"
  GOOS=js GOARCH=wasm go build -trimpath -ldflags="$ldflags" \
    -o "$DIST_DIR/web/app.wasm" ./cmd/app
}

compute_version() {
  # Canonical names: repo-relative paths; the wasm is named web/app.wasm
  # regardless of DIST_DIR, so the version does not depend on DIST_DIR.
  local list="$TMP_BUILD/version-inputs.txt"
  {
    find internal/journal cmd/app -type f -name '*.go' -print0 |
      while IFS= read -r -d '' f; do printf '%s\t%s\n' "$f" "$f"; done
    printf 'styles.css\tstyles.css\n'
    printf 'manifest.webmanifest\tmanifest.webmanifest\n'
    find icons -type f -print0 |
      while IFS= read -r -d '' f; do printf '%s\t%s\n' "$f" "$f"; done
    printf 'web/app.wasm\t%s\n' "$DIST_DIR/web/app.wasm"
  } | LC_ALL=C sort > "$list"

  local name path hash
  {
    while IFS="$(printf '\t')" read -r name path; do
      hash="$(sha256sum "$path" | cut -d' ' -f1)"
      printf '%s%s' "$name" "$hash"
    done < "$list"
  } | sha256sum | cut -c1-16
}

if [ -n "${VERSION_OVERRIDE:-}" ]; then
  VERSION="$VERSION_OVERRIDE"
  build_wasm "-s -w -X main.BuildVersion=$VERSION"
else
  # First build without -X (see limitation note at the top), hash, rebuild.
  build_wasm "-s -w"
  VERSION="$(compute_version)"
  build_wasm "-s -w -X main.BuildVersion=$VERSION"
fi

# Native generator: writes index.html, app.js, app-worker.js,
# manifest.webmanifest, app.css and wasm_exec.js into its working directory.
# APP_VERSION is passed via the environment; the same version is also linked
# in via -X in case the generator reads the BuildVersion variable instead.
GEN_BIN="$TMP_BUILD/dist_gen_bin"
go build -trimpath -ldflags="-s -w -X main.BuildVersion=$VERSION" \
  -o "$GEN_BIN" ./cmd/app
(cd "$DIST_DIR" && APP_VERSION="$VERSION" "$GEN_BIN")

# The generator writes into dist/ where web/app.wasm already lives. If it
# wipes or replaces that file, fail loudly instead of silently shipping a
# broken dist; the integrator adjusts the generator/script order then.
for required in web/app.wasm index.html app.js app-worker.js; do
  if [ ! -f "$DIST_DIR/$required" ]; then
    echo "ERROR: dist/$required missing after running the generator." >&2
    echo "       The generator may have wiped web/app.wasm; check its behavior." >&2
    exit 1
  fi
done

cp styles.css "$DIST_DIR/styles.css"
# Root manifest (deployed values) overwrites the generated manifest.
cp manifest.webmanifest "$DIST_DIR/manifest.webmanifest"
cp -R icons "$DIST_DIR/icons"
# Use the wasm_exec.js matching this Go toolchain, not the generated copy.
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$DIST_DIR/wasm_exec.js"
# Keep the generated app.css: go-app's index.html references /app.css
# (loader styles). It is harmless alongside the app's own styles.css.

cat > "$DIST_DIR/_headers" <<'EOF'
/
  Cache-Control: no-cache
/index.html
  Cache-Control: no-cache
/app.js
  Cache-Control: no-cache
/app-worker.js
  Cache-Control: no-cache
/wasm_exec.js
  Cache-Control: no-cache
/web/app.wasm
  Cache-Control: no-cache
/manifest.webmanifest
  Cache-Control: no-cache
EOF

WASM_SIZE="$(stat -c%s "$DIST_DIR/web/app.wasm" 2>/dev/null || stat -f%z "$DIST_DIR/web/app.wasm")"
echo "VERSION=$VERSION"
echo "app.wasm: $WASM_SIZE bytes ($(du -h "$DIST_DIR/web/app.wasm" | cut -f1))"
echo "dist files:"
(cd "$DIST_DIR" && find . -type f | LC_ALL=C sort | sed 's|^\./||')
