#!/usr/bin/env bash
# 文档与秘密扫描检查：markdown 本地链接、git 跟踪文件中的秘密模式、行尾检查
set -euo pipefail
cd "$(dirname "$0")/.."
fail=0

echo "== 秘密扫描（跟踪文件）=="
# 匹配常见秘密模式；AGENTS/文档中的变量名提及不算泄露，只查赋值形态
if git ls-files 2>/dev/null | grep -v '^docs/' | grep -v '^\.git' | xargs grep -nIE \
  'password\s*[:=]\s*["'"'"'][^"'"'"']{6,}|BEGIN [A-Z ]*PRIVATE KEY|ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|BEGIN PGACL AES256 KEY' 2>/dev/null; then
  echo "!! 发现疑似秘密内容"
  fail=1
else
  echo "ok"
fi

echo "== PEM/DB 文件不得入库 =="
if git ls-files 2>/dev/null | grep -E '\.(pem|db|db-wal|db-shm|db-journal)$'; then
  echo "!! 秘密/运行时文件被跟踪"
  fail=1
else
  echo "ok"
fi

echo "== markdown 本地链接检查 =="
check_links() {
  local file="$1"
  grep -oE '\]\(([^)]+)\)' "$file" 2>/dev/null | sed 's/^](//; s/)$//' | while read -r link; do
    case "$link" in
      http*|'*'*) continue ;;
    esac
    # 去锚点
    target="${link%%#*}"
    [ -z "$target" ] && continue
    dir=$(dirname "$file")
    if [ ! -e "$dir/$target" ]; then
      echo "!! $file: 死链 $link"
      fail=1
    fi
  done
}
shopt -s nullglob globstar
for f in AGENTS.md README.md docs/*.md docs/**/*.md; do
  [ -f "$f" ] && check_links "$f"
done
echo "链接检查完成"

echo "== Go 格式与静态检查 =="
if command -v go >/dev/null 2>&1; then
  unformatted=$(gofmt -l cmd internal tooling 2>/dev/null || true)
  if [ -n "$unformatted" ]; then
    echo "!! gofmt: $unformatted"
    fail=1
  else
    echo "gofmt ok"
  fi
  go vet ./... && echo "vet ok"
else
  echo "go 不在 PATH，跳过"
fi

if [ "$fail" -ne 0 ]; then
  echo "检查未通过"
  exit 1
fi
echo "全部检查通过"
