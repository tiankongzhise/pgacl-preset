#!/usr/bin/env bash
# 双平台构建：Windows 测试版 + Linux 生产版，产物在 dist/（含 web/ 副本）
set -euo pipefail
cd "$(dirname "$0")/.."

mkdir -p dist
rm -rf dist/web
cp -r web dist/web

echo "== windows amd64 =="
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" \
  -o dist/pgacl-preset.exe ./cmd/pgacl-preset

echo "== linux amd64 =="
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" \
  -o dist/pgacl-preset-linux-amd64 ./cmd/pgacl-preset

echo "== 产物 =="
ls -la dist/
file dist/pgacl-preset.exe dist/pgacl-preset-linux-amd64 2>/dev/null || true
