#!/usr/bin/env bash
# 枚举本机 git worktree，并校验/展示非 main worktree 的 .worktree-task.md。
set -u -o pipefail

card_value() {
  local file="$1" key="$2"
  sed -n "s/^${key}:[[:space:]]*//p" "$file" | head -n 1
}

norm_path() {
  local p=${1//'\'//}
  p=${p%/}
  printf '%s' "$p"
}

worktrees=()
while IFS= read -r line; do
  case "$line" in
    worktree\ *) worktrees+=("${line#worktree }") ;;
  esac
done < <(git worktree list --porcelain)

if [ "${#worktrees[@]}" -eq 0 ]; then
  echo "error: 未发现 git worktree（请在仓库内运行）" >&2
  exit 1
fi

required_keys=(branch worktree cr status owner created_at summary scope exclusive_files merge_after verification notes)
failures=0

echo "== worktree 并行状态 =="
echo

for wt in "${worktrees[@]}"; do
  branch=$(git -C "$wt" branch --show-current 2>/dev/null || true)
  if [ -z "$branch" ]; then
    branch="(detached)"
  fi
  head=$(git -C "$wt" rev-parse --short HEAD 2>/dev/null || echo "?")
  subject=$(git -C "$wt" log -1 --format=%s 2>/dev/null || echo "?")

  status_out=$(git -C "$wt" status --porcelain --untracked-files=normal 2>/dev/null | sed '/^?? \.worktree-task\.md$/d')
  if [ -n "$status_out" ]; then
    dirty="yes"
  else
    dirty="no"
  fi

  ahead="?"
  behind="?"
  if git -C "$wt" rev-parse --verify main >/dev/null 2>&1; then
    counts=$(git -C "$wt" rev-list --left-right --count main...HEAD 2>/dev/null || true)
    if [ -n "$counts" ]; then
      read -r behind ahead <<< "$counts"
    fi
  fi

  echo "[$branch] $wt"
  echo "  head: $head $subject"
  echo "  dirty: $dirty"
  echo "  ahead/behind local main: $ahead/$behind"

  if [ "$branch" = "main" ]; then
    echo "  task: main 集成工作区（免任务卡）"
    echo
    continue
  fi

  card="$wt/.worktree-task.md"
  if [ ! -f "$card" ]; then
    echo "  task: ERROR 缺少 .worktree-task.md"
    failures=1
    echo
    continue
  fi

  missing=()
  for key in "${required_keys[@]}"; do
    value=$(card_value "$card" "$key")
    if [ -z "$value" ]; then
      missing+=("$key")
    fi
  done

  card_branch=$(card_value "$card" "branch")
  card_worktree=$(card_value "$card" "worktree")
  card_status=$(card_value "$card" "status")
  card_cr=$(card_value "$card" "cr")

  errors=()
  if [ "${#missing[@]}" -gt 0 ]; then
    errors+=("缺字段: ${missing[*]}")
  fi
  case "$card_status" in
    active|ready|blocked|merged|abandoned) ;;
    *) errors+=("status 非法: ${card_status:-<empty>}") ;;
  esac
  if [ -n "$card_cr" ] && [[ ! "$card_cr" =~ ^(CR-[0-9]{4}|none)$ ]]; then
    errors+=("cr 格式非法: $card_cr")
  fi
  if [ -n "$card_branch" ] && [ "$card_branch" != "$branch" ]; then
    errors+=("branch 不一致: 卡片=$card_branch 实际=$branch")
  fi
  if [ -n "$card_worktree" ] && [ "$(norm_path "$card_worktree")" != "$(norm_path "$wt")" ]; then
    errors+=("worktree 不一致: 卡片=$card_worktree 实际=$wt")
  fi

  if [ "${#errors[@]}" -gt 0 ]; then
    printf '  task: ERROR %s\n' "${errors[*]}"
    failures=1
  else
    echo "  cr: $(card_value "$card" "cr")"
    echo "  status: $card_status"
    echo "  owner: $(card_value "$card" "owner")"
    echo "  summary: $(card_value "$card" "summary")"
    echo "  scope: $(card_value "$card" "scope")"
    echo "  exclusive_files: $(card_value "$card" "exclusive_files")"
    echo "  merge_after: $(card_value "$card" "merge_after")"
    echo "  verification: $(card_value "$card" "verification")"
  fi
  echo
done

if [ "$failures" -ne 0 ]; then
  echo "error: 存在无效或缺失的 worktree 任务卡" >&2
  exit 1
fi
