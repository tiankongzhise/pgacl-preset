#!/usr/bin/env python3
"""检查 commit message 是否符合“英文 type + 中文信息密度”规范。"""
from __future__ import annotations

import argparse
import locale
import re
import subprocess
import sys
import unicodedata
from pathlib import Path

TYPES = "feat|fix|docs|style|refactor|test|chore|ci|perf|revert"
SUBJECT_RE = re.compile(rf"^({TYPES})(\([a-z0-9][a-z0-9._/-]*\))?: .+")
AI_PATTERNS = [
    re.compile(r"^Co-Authored-By:.*(ai|bot|devin|claude|codex|copilot)", re.I | re.M),
    re.compile(r"Generated with .*(Claude|Devin|Codex|Copilot)", re.I),
    re.compile(r"🤖"),
]
FORBIDDEN_SUBJECTS = {
    "更新文档", "修复问题", "优化结构", "更新", "修改", "调整", "misc", "wip",
}
SECRET_PATTERNS = [
    re.compile(r"-----BEGIN (?:RSA |EC |OPENSSH |PGP )?PRIVATE KEY-----"),
    re.compile(r"github_pat_[A-Za-z0-9_]{20,}"),
    re.compile(r"gh[pousr]_[A-Za-z0-9]{20,}"),
]


def unique_encodings(encodings) -> list[str]:
    result: list[str] = []
    seen = set()
    for encoding in encodings:
        if not encoding:
            continue
        normalized = str(encoding).strip().lower().replace('_', '-')
        if not normalized or normalized in seen:
            continue
        seen.add(normalized)
        result.append(str(encoding))
    return result


def decode_stdin_bytes(data: bytes, fallback_encodings=None) -> str:
    candidates = ["utf-8-sig"]
    candidates.extend(fallback_encodings or [])
    candidates.append("gbk")
    for encoding in unique_encodings(candidates):
        try:
            return data.decode(encoding)
        except (LookupError, UnicodeDecodeError):
            continue
    return data.decode("utf-8", errors="replace")


def read_stdin_text() -> str:
    buffer = getattr(sys.stdin, "buffer", None)
    if buffer is None:
        return sys.stdin.read()
    return decode_stdin_bytes(
        buffer.read(),
        [sys.stdin.encoding, locale.getpreferredencoding(False)],
    )


def configure_stdio_utf8() -> None:
    for stream in (sys.stdout, sys.stderr):
        reconfigure = getattr(stream, "reconfigure", None)
        if reconfigure is None:
            continue
        try:
            reconfigure(encoding="utf-8", errors="replace")
        except (OSError, ValueError):
            pass


def split_message(text: str) -> tuple[str, str]:
    lines = text.strip("\n").splitlines()
    subject = lines[0].strip() if lines else ""
    body_lines = lines[1:]
    if body_lines and not body_lines[0].strip():
        body_lines = body_lines[1:]
    return subject, "\n".join(body_lines).strip()


def visible_len(text: str) -> int:
    return len(re.sub(r"\s+", "", text))


def display_width(text: str) -> int:
    """返回终端显示宽度的确定性近似值。

    参考 wcwidth 的工程语义：East Asian Wide/Fullwidth 计 2 列；Ambiguous
    在中文项目语境下按宽字符保守计 2 列；其他字符默认计 1 列；组合符和
    零宽格式字符不计列。该函数用于 commit 首行门禁，不声称完整实现终端/字体的
    grapheme cluster 排版差异。
    """
    width = 0
    for char in text:
        if unicodedata.combining(char) or unicodedata.category(char) in {"Mn", "Me", "Cf"}:
            continue
        width += 2 if unicodedata.east_asian_width(char) in {"W", "F", "A"} else 1
    return width


def check_message(text: str, allow_ai: bool = False, min_body_chars: int = 30) -> list[str]:
    errors: list[str] = []
    subject, body = split_message(text)
    if not subject:
        return ["提交信息为空"]
    if not SUBJECT_RE.match(subject):
        errors.append("首行必须符合 `<type>(<scope>): <中文摘要>`，type 限定为 Conventional Commits 英文小写")
    summary = subject.split(": ", 1)[-1].strip()
    if summary in FORBIDDEN_SUBJECTS or len(summary) < 4:
        errors.append(f"摘要信息量为零或过低：{summary!r}")
    if not re.search(r"[一-鿿]", summary):
        errors.append("摘要未检出中文字符；默认要求中文摘要")
    subject_width = display_width(subject)
    if subject_width > 72:
        errors.append(f"完整首行超过 72 显示列（当前 {subject_width} 列）")
    if not body:
        errors.append("正文为空；必须说明为什么改、改了什么、边界/影响")
    else:
        body_without_verify = re.sub(r"^验证：.*$", "", body, flags=re.M)
        if not re.search(r"[一-鿿]", body_without_verify):
            errors.append("正文未检出中文字符；默认要求中文正文")
        if visible_len(body_without_verify) < min_body_chars:
            errors.append(f"正文过短（去空白和验证行后少于 {min_body_chars} 字符）")
    if not re.search(r"^验证：\S", body, re.M):
        errors.append("缺少必填的 `验证：` 行，或该行内容为空")
    if not allow_ai:
        for pattern in AI_PATTERNS:
            if pattern.search(text):
                errors.append("检出疑似 AI 署名；如项目允许，请显式使用 --allow-ai-attribution")
                break
    for pattern in SECRET_PATTERNS:
        if pattern.search(text):
            errors.append("检出疑似私钥或 token，不得写入 commit message")
            break
    return errors


def count_merges(revision_range: str, cwd: str) -> int:
    proc = subprocess.run(
        ["git", "rev-list", "--count", "--merges", revision_range],
        cwd=cwd, text=True, encoding="utf-8", errors="replace",
        stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    )
    if proc.returncode != 0:
        return 0
    return int(proc.stdout.strip() or "0")


def git_messages(revision_range: str, cwd: str, include_merges: bool = False) -> list[tuple[str, str, str | None]]:
    """读取 range 内提交。返回 (commit, message, encoding_error)。

    字节级读取后严格 UTF-8 解码：git 原样存储写入时的字节，若 commit message
    经 Windows 控制台编码管道（GBK/ASCII）写入，字节不是合法 UTF-8——必须 FAIL
    而不是用 errors="replace" 静默吞掉（CR-0011 编码写入侧防护）。
    """
    fmt = "%H%x1f%B%x1e"
    extra = [] if include_merges else ["--no-merges"]
    proc = subprocess.run(
        ["git", "log", f"--format={fmt}"] + extra + [revision_range],
        cwd=cwd,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    if proc.returncode != 0:
        raise RuntimeError(proc.stderr.decode("utf-8", errors="replace").strip() or "git log 失败")
    result: list[tuple[str, str, str | None]] = []
    for item in proc.stdout.split(b"\x1e"):
        item = item.strip(b"\n")
        if not item.strip():
            continue
        if b"\x1f" not in item:
            continue
        commit_b, message_b = item.split(b"\x1f", 1)
        commit = commit_b.decode("ascii", errors="replace").strip()
        message_raw = message_b.strip(b"\n")
        try:
            message = message_raw.decode("utf-8", errors="strict")
            result.append((commit, message, None))
        except UnicodeDecodeError as exc:
            result.append((commit, "", f"not-utf8:{exc}"))
    return result


def main() -> int:
    configure_stdio_utf8()
    parser = argparse.ArgumentParser(description=__doc__)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument("--stdin", action="store_true", help="从 stdin 读取一条提交信息")
    source.add_argument("--file", type=Path, help="从文件读取一条提交信息")
    source.add_argument("--git-range", help="检查 git range 中的提交，例如 origin/main..HEAD")
    parser.add_argument("--repo", default=".", help="git 仓库目录（配合 --git-range）")
    parser.add_argument("--allow-ai-attribution", action="store_true", help="允许 AI 署名")
    parser.add_argument("--min-body-chars", type=int, default=30)
    parser.add_argument("--include-merges", action="store_true",
                        help="诊断严格模式：按普通人工 commit 规则也检查 merge commit；默认结构性豁免 merge commit")
    args = parser.parse_args()

    items: list[tuple[str, str, str | None]] = []
    if args.stdin:
        items.append(("stdin", read_stdin_text(), None))
    elif args.file:
        items.append((str(args.file), args.file.read_text(encoding="utf-8"), None))
    else:
        try:
            items.extend(git_messages(args.git_range, args.repo, include_merges=args.include_merges))
        except RuntimeError as exc:
            print(f"error: {exc}", file=sys.stderr)
            return 2
        if not items:
            skipped = 0 if args.include_merges else count_merges(args.git_range, args.repo)
            if skipped:
                print(f"[OK] range 中 {skipped} 个 merge commit 按默认豁免跳过；无其他人工提交需要检查")
                return 0
            print("error: git range 中没有可检查提交", file=sys.stderr)
            return 2
        elif not args.include_merges:
            skipped = count_merges(args.git_range, args.repo)
            if skipped:
                print(f"info: range 中 {skipped} 个 merge commit 按默认豁免跳过（--include-merges 可强制检查）")

    failed = False
    for label, message, encoding_error in items:
        if encoding_error is not None:
            failed = True
            print(f"[FAIL] {label}")
            print("  - commit message 字节不是合法 UTF-8（疑似编码损坏：中文经 PowerShell/cmd 控制台编码管道写入，"
                  "或 message 文件非 UTF-8 保存）。安全写入方式：`git commit -m`、UTF-8 文件 + `-F`、Git Bash heredoc")
            continue
        errors = check_message(message, args.allow_ai_attribution, args.min_body_chars)
        if errors:
            failed = True
            print(f"[FAIL] {label}")
            for error in errors:
                print(f"  - {error}")
        else:
            print(f"[OK] {label}")
    return 1 if failed else 0


if __name__ == "__main__":
    raise SystemExit(main())
