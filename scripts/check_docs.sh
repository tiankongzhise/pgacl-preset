#!/usr/bin/env bash
# 文档与秘密扫描检查：markdown 本地链接、git 跟踪文件中的秘密模式、行尾检查
set -euo pipefail
cd "$(dirname "$0")/.."
fail=0

echo "== 秘密扫描（跟踪文件）=="
# 匹配常见秘密模式；排除本扫描器自身（含模式定义）与 docs（仅提及变量名）
if git ls-files 2>/dev/null | grep -v '^docs/' | grep -v '^\.git' | grep -v '^scripts/check_docs\.sh$' | xargs grep -nIE \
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

echo "== 构建/运行产物不得入库 =="
if git ls-files 2>/dev/null | grep -E '(^|/)(dist|\.smoke)(/|$)|\.(exe|test)$'; then
  echo "!! 构建/运行产物被跟踪（即使 force-add 也不允许）"
  fail=1
else
  echo "ok"
fi

echo "== markdown 本地链接检查 =="
check_links() {
  local file="$1"
  local links
  links=$(grep -oE '\]\(([^)]+)\)' "$file" 2>/dev/null | sed 's/^](//; s/)$//' || true)
  [ -z "$links" ] && return 0
  while IFS= read -r link; do
    case "$link" in
      http*|\**) continue ;;
    esac
    target="${link%%#*}"
    [ -z "$target" ] && continue
    dir=$(dirname "$file")
    if [ ! -e "$dir/$target" ]; then
      echo "!! $file: 死链 $link"
      return 1
    fi
  done <<< "$links"
  return 0
}
shopt -s nullglob globstar
linkfail=0
for f in AGENTS.md README.md docs/*.md docs/**/*.md; do
  if [ -f "$f" ]; then
    check_links "$f" || linkfail=1
  fi
done
if [ "$linkfail" -ne 0 ]; then
  fail=1
fi
echo "链接检查完成"


echo "== Python 治理检查脚本可编译 =="
export PYTHONIOENCODING=utf-8
PY=python
if ! command -v python >/dev/null 2>&1; then
  PY=python3
fi
if command -v "$PY" >/dev/null 2>&1; then
  if "$PY" -m py_compile scripts/check_*.py; then
    echo "ok"
  else
    echo "!! Python 检查脚本编译失败"
    fail=1
  fi
else
  echo "!! python/python3 不在 PATH"
  fail=1
fi

echo "== 文档权威/状态/生命周期/Git/版本治理 =="
if ! "$PY" scripts/check_doc_authority.py; then fail=1; fi
if ! "$PY" scripts/check_project_status.py --require-sections; then fail=1; fi
if ! "$PY" scripts/check_doc_lifecycle.py; then fail=1; fi
if [ "${CI:-}" = "true" ]; then
  echo "CI ephemeral checkout：跳过本机 git remote/identity policy；本地 prepush 仍强制执行"
else
  if ! "$PY" scripts/check_git_policy.py --require-local-identity; then fail=1; fi
fi
if ! "$PY" scripts/check_version.py; then fail=1; fi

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
