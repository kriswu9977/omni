#!/usr/bin/env bash
set -euo pipefail

# Build Omni locally for macOS (arm64/amd64), Windows (amd64/arm64), and Linux (amd64/arm64).
# Usage:
#   ./scripts/build-release.sh                # uses version from mygo.json
#   ./scripts/build-release.sh 0.2.0          # overrides version for this build

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT_DIR"

export CGO_ENABLED=0
export GOTOOLCHAIN="${GOTOOLCHAIN:-auto}"

PLATFORMS="${OMNI_PLATFORMS:-darwin/arm64,darwin/amd64,windows/amd64,windows/arm64,linux/amd64,linux/arm64}"
VER="${1:-}"

if [ -n "$VER" ]; then
  VER="${VER#v}"
  TMP_JSON="$(mktemp)"
  cp mygo.json "$TMP_JSON"
  trap 'mv "$TMP_JSON" mygo.json' EXIT
  python3 -c 'import json,sys; d=json.load(open("mygo.json")); d["version"]=sys.argv[1]; json.dump(d,open("mygo.json","w"),indent=2); open("mygo.json","a").write("\n")' "$VER"
else
  VER="$(python3 -c 'import json; print(json.load(open("mygo.json")).get("version","0.1.0"))')"
fi

echo "==> Building Omni v${VER} for: ${PLATFORMS}"
go run github.com/egoist/mygo/cmd/mygo build -platform "$PLATFORMS"

OUT_DIR="${ROOT_DIR}/dist/release-v${VER}"
rm -rf "$OUT_DIR"
mkdir -p "$OUT_DIR"

# Collect macOS
if [ -d dist/darwin-arm64 ]; then
  cp dist/darwin-arm64/*.dmg "$OUT_DIR/" 2>/dev/null || true
  if [ -d dist/darwin-arm64/Omni.app ]; then
    (cd dist/darwin-arm64 && zip -ry -X "$OUT_DIR/Omni-${VER}-macos-arm64.zip" Omni.app >/dev/null)
  fi
fi
if [ -d dist/darwin-amd64 ]; then
  cp dist/darwin-amd64/*.dmg "$OUT_DIR/" 2>/dev/null || true
  if [ -d dist/darwin-amd64/Omni.app ]; then
    (cd dist/darwin-amd64 && zip -ry -X "$OUT_DIR/Omni-${VER}-macos-intel.zip" Omni.app >/dev/null)
  fi
fi

# Collect Windows (clean ZIP without __MACOSX metadata)
if [ -f dist/windows-amd64/Omni.exe ]; then
  zip -j -X "$OUT_DIR/Omni-${VER}-windows-x64.zip" dist/windows-amd64/Omni.exe >/dev/null
  cp dist/windows-amd64/*-setup-*.exe "$OUT_DIR/" 2>/dev/null || true
fi
if [ -f dist/windows-arm64/Omni.exe ]; then
  zip -j -X "$OUT_DIR/Omni-${VER}-windows-arm64.zip" dist/windows-arm64/Omni.exe >/dev/null
  cp dist/windows-arm64/*-setup-*.exe "$OUT_DIR/" 2>/dev/null || true
fi

# Collect Linux
for arch in amd64 arm64; do
  if [ -d "dist/linux-${arch}" ]; then
    cp "dist/linux-${arch}"/*.deb "$OUT_DIR/" 2>/dev/null || true
    cp "dist/linux-${arch}"/*.tar.gz "$OUT_DIR/" 2>/dev/null || true
  fi
done

(cd "$OUT_DIR" && shasum -a 256 * > SHA256SUMS.txt)
echo "==> Done! Release artifacts in: ${OUT_DIR}"
ls -lh "$OUT_DIR"
