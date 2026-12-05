#!/usr/bin/env python3
"""AGENTS 约束 mutation tripwire。

原则：AGENTS*.md 约束区内的任何变更（增/删/改）、以及文件内任何既有非空行的
删除/改写，都要求存在 DECISIONS 中的 D-xxxx 证据且 commit 引用该编号。
信息区纯新增放行；无分区标记的文件按全文件约束面保守处理。
本脚本自身的修改同样视为 mutation。仓库内机制是 tripwire 不是 proof。
"""

from __future__ import annotations

import argparse
import fnmatch
import os
import re
import subprocess
import sys
from pathlib import Path

DECISION_RE = re.compile(r"D-\d{4}")
HUNK_RE = re.compile(r"^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@")
ZONE_BEGIN = "<!-- CONSTRAINTS:BEGIN -->"
ZONE_END = "<!-- CONSTRAINTS:END -->"
ZONE_MARKER_RE = re.compile(r"CONSTRAINTS\s*:\s*(BEGIN|END)")
EVIDENCE_RE = re.compile(r"agents|约束区|mutation", re.IGNORECASE)


def git(root: Path, *args: str) -> str:
    return subprocess.check_output(
        ["git", *args], cwd=root, text=True, encoding="utf-8", errors="replace"
    )


def resolve_base_ref(root: Path, base: str, base_ref: str | None) -> str:
    if base_ref:
        return base_ref
    for candidate in (f"origin/{base}", base):
        try:
            git(root, "rev-parse", "--verify", candidate)
            return candidate
        except subprocess.CalledProcessError:
            continue
    raise RuntimeError(f"无法解析 base ref：origin/{base} 或 {base} 都不存在")


def changed_files(root: Path, base_ref: str) -> list[str]:
    out = git(root, "diff", "--name-only", f"{base_ref}...HEAD")
    return [line.strip() for line in out.splitlines() if line.strip()]


def file_diff(root: Path, base_ref: str, path: str) -> str:
    return git(root, "diff", "--unified=0", f"{base_ref}...HEAD", "--", path)


def head_content(root: Path, path: str) -> str:
    try:
        return git(root, "show", f"HEAD:{path}")
    except subprocess.CalledProcessError:
        return ""


def constraint_zones(content: str) -> tuple[list[tuple[int, int]], bool]:
    """返回 (zone 行号区间列表, 是否存在标记)。无标记或不完整标记返回全文件。"""
    lines = content.splitlines()
    zones: list[tuple[int, int]] = []
    start: int | None = None
    has_marker = False
    for idx, line in enumerate(lines, start=1):
        marker = ZONE_MARKER_RE.search(line)
        if not marker:
            continue
        has_marker = True
        if marker.group(1) == "BEGIN" and start is None:
            start = idx + 1
        elif marker.group(1) == "END" and start is not None:
            if start <= idx - 1:
                zones.append((start, idx - 1))
            start = None
    if not has_marker:
        total = max(len(lines), 1)
        return [(1, total)], False
    if start is not None:
        # BEGIN 未配对的保守处理：从 BEGIN 到文件末尾都算约束区
        zones.append((start, len(lines)))
    return zones, True


def parse_diff(diff_text: str) -> tuple[list[str], list[tuple[int, str]]]:
    """返回 (删除的非空行, [(新文件行号, 新增行内容)])。仅处理 --unified=0 diff。"""
    removed: list[str] = []
    added: list[tuple[int, str]] = []
    new_line_no = 0
    new_count = 0
    for line in diff_text.splitlines():
        hunk = HUNK_RE.match(line)
        if hunk:
            new_line_no = int(hunk.group(1))
            new_count = int(hunk.group(2) or "1")
            continue
        if line.startswith("---") or line.startswith("+++"):
            continue
        if line.startswith("-"):
            content = line[1:].strip()
            if content:
                removed.append(content)
        elif line.startswith("+"):
            content = line[1:]
            added.append((new_line_no, content))
            new_line_no += 1
    return removed, added


def mutation_lines(root: Path, base_ref: str, path: str, strict: bool) -> list[str]:
    diff_text = file_diff(root, base_ref, path)
    if not diff_text.strip():
        return []
    if strict:
        removed, added = parse_diff(diff_text)
        hits = list(removed)
        hits.extend(content.strip() for _n, content in added if content.strip())
        return hits

    zones, has_marker = constraint_zones(head_content(root, path))
    removed, added = parse_diff(diff_text)
    hits: list[str] = list(removed)
    for line_no, content in added:
        text = content.strip()
        if not text:
            continue
        if ZONE_MARKER_RE.search(text):
            hits.append(text)
            continue
        if has_marker:
            if any(start <= line_no <= end for start, end in zones):
                hits.append(text)
        else:
            hits.append(text)
    return hits


def evidence_ok(root: Path, base_ref: str, decisions: str) -> tuple[bool, str]:
    try:
        decisions_diff = file_diff(root, base_ref, decisions)
        commit_messages = git(root, "log", "--format=%B", f"{base_ref}..HEAD")
    except (subprocess.CalledProcessError, OSError) as exc:
        return False, f"无法检查 decision 证据：{exc}"
    additions = [
        line[1:]
        for line in decisions_diff.splitlines()
        if line.startswith("+") and not line.startswith("+++")
    ]
    decision_ids = {m for line in additions for m in DECISION_RE.findall(line)}
    agents_evidence = any(EVIDENCE_RE.search(line) for line in additions)
    committed_ids = set(DECISION_RE.findall(commit_messages))
    evidenced = sorted(decision_ids & committed_ids)
    if not decision_ids or not agents_evidence:
        return False, "DECISIONS 缺少明确覆盖 AGENTS 约束变更的 D-xxxx 记录"
    if not evidenced:
        return False, "没有 commit message 引用覆盖本次 mutation 的 D-xxxx"
    return True, ", ".join(evidenced)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo-root", default=".")
    parser.add_argument("--base", default=os.environ.get("GITHUB_BASE_REF", "main"))
    parser.add_argument("--base-ref", help="显式指定 base ref，覆盖 --base")
    parser.add_argument("--decisions", default="docs/DECISIONS.md")
    parser.add_argument("--agents-pattern", default="AGENTS*.md", help="basename glob")
    parser.add_argument(
        "--extra-protected",
        action="append",
        default=[],
        help="额外全文件约束面路径（任何变更都要证据），可重复",
    )
    args = parser.parse_args()
    root = Path(args.repo_root).resolve()

    try:
        base_ref = resolve_base_ref(root, args.base, args.base_ref)
        files = changed_files(root, base_ref)
    except (RuntimeError, subprocess.CalledProcessError, OSError) as exc:
        print(f"agents mutation check 失败：{exc}")
        return 1

    strict_files = set()
    try:
        strict_files.add(str(Path(__file__).resolve().relative_to(root)).replace("\\", "/"))
    except ValueError:
        pass
    canonical = Path("scripts") / Path(__file__).name
    if (root / canonical).is_file():
        strict_files.add(str(canonical).replace("\\", "/"))
    strict_files.update(p.replace("\\", "/").strip("/") for p in args.extra_protected)

    agents_files = [
        p for p in files if fnmatch.fnmatch(Path(p).name, args.agents_pattern)
    ]
    protected = [(p, p in strict_files) for p in files if p in strict_files]
    protected += [(p, False) for p in agents_files if p not in strict_files]

    if not protected:
        print("agents mutation check 通过：本次 diff 未触及 AGENTS 约束面")
        return 0

    mutations: dict[str, list[str]] = {}
    for path, strict in protected:
        hits = mutation_lines(root, base_ref, path, strict)
        if hits:
            mutations[path] = hits

    if not mutations:
        print("agents mutation check 通过：仅有信息区新增，无约束 mutation")
        return 0

    ok, detail = evidence_ok(root, base_ref, args.decisions)
    print("agents mutation check：" + ("通过" if ok else "失败"))
    for path, hits in mutations.items():
        print(f"- {path}: 检测到 {len(hits)} 行约束变更（删改/约束区新增）")
    print(f"- 证据检查：{detail}")
    if not ok:
        print(
            "约束区 mutation 必须在 docs/DECISIONS.md 新增覆盖该变更的 D-xxxx"
            "（含用户原话批准证据），且至少一个 commit message 引用该编号。"
        )
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
