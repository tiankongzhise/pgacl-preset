#!/usr/bin/env python3
"""检查 git 仓库的 remote transport、SSH alias、token-in-URL 与可选 repo-local identity。"""

from __future__ import annotations

import argparse
import fnmatch
import glob
import os
import re
import shlex
import subprocess
import sys
import urllib.parse
from pathlib import Path
from typing import NamedTuple


class Remote(NamedTuple):
    name: str
    url: str
    direction: str


class ParsedRemote(NamedTuple):
    original: str
    scheme: str
    host: str = ""
    username: str | None = None
    password: str | None = None


class HostBlock:
    def __init__(self, source: Path, patterns: list[str], directives: dict[str, str] | None = None) -> None:
        self.source = source
        self.patterns = patterns
        self.directives = directives or {}


SCHEME_RE = re.compile(r"^[A-Za-z][A-Za-z0-9+.-]*://")
SCP_LIKE_RE = re.compile(r"^(?:(?P<user>[^@/:]+)@)?(?P<host>[^/:]+):(?P<path>.+)$")
SCP_PREFIX_RE = re.compile(r"^(?:[^@/:]+@)?[^/:]+:")
WINDOWS_PATH_RE = re.compile(r"^[A-Za-z]:[\\/]")


def strip_comment(line: str) -> str:
    in_single = False
    in_double = False
    escaped = False
    for index, char in enumerate(line):
        if escaped:
            escaped = False
            continue
        if char == "\\" and in_double:
            escaped = True
            continue
        if char == "'" and not in_double:
            in_single = not in_single
            continue
        if char == '"' and not in_single:
            in_double = not in_double
            continue
        if char == "#" and not in_single and not in_double and (index == 0 or line[index - 1].isspace()):
            return line[:index]
    return line


def split_words(value: str) -> list[str]:
    try:
        words = shlex.split(value, posix=False)
    except ValueError:
        words = value.split()
    result = []
    for word in words:
        if len(word) >= 2 and word[0] == word[-1] and word[0] in {"'", '"'}:
            word = word[1:-1]
        if word:
            result.append(word)
    return result


def parse_directive(line: str) -> tuple[str, str] | None:
    line = strip_comment(line).strip()
    if not line:
        return None
    first = line.split(None, 1)[0]
    if "=" in first:
        key, value = line.split("=", 1)
    else:
        parts = line.split(None, 1)
        if len(parts) != 2:
            return None
        key, value = parts
    return key.strip().lower(), value.strip()


def expand_include(pattern: str, including_file: Path) -> list[Path]:
    paths: list[Path] = []
    for item in split_words(pattern):
        item = os.path.expandvars(os.path.expanduser(item))
        candidate = Path(item)
        if not candidate.is_absolute():
            candidate = including_file.parent / candidate
        for match in glob.glob(str(candidate)):
            paths.append(Path(match))
    return paths


def parse_ssh_config_file(path: Path, seen: set[Path] | None = None) -> list[HostBlock]:
    seen = seen or set()
    try:
        resolved = path.resolve()
    except OSError:
        resolved = path.absolute()
    if resolved in seen or not path.exists():
        return []
    seen.add(resolved)
    try:
        lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
    except OSError:
        return []

    blocks: list[HostBlock] = []
    current: HostBlock | None = None

    def flush() -> None:
        nonlocal current
        if current is not None:
            blocks.append(current)
            current = None

    for raw in lines:
        directive = parse_directive(raw)
        if directive is None:
            continue
        key, value = directive
        if key == "host":
            flush()
            current = HostBlock(source=path, patterns=split_words(value))
        elif key == "include":
            for include_path in expand_include(value, path):
                blocks.extend(parse_ssh_config_file(include_path, seen))
        elif current is not None and key not in current.directives:
            current.directives[key] = value
    flush()
    return blocks


def host_patterns_match(patterns: list[str], host: str) -> bool:
    positive = False
    host = host.lower()
    for raw_pattern in patterns:
        negated = raw_pattern.startswith("!")
        pattern = raw_pattern[1:] if negated else raw_pattern
        if fnmatch.fnmatchcase(host, pattern.lower()):
            if negated:
                return False
            positive = True
    return positive


def hostname_for_alias(blocks: list[HostBlock], host: str) -> str | None:
    for block in blocks:
        if not host_patterns_match(block.patterns, host):
            continue
        hostname = block.directives.get("hostname")
        if hostname:
            return hostname.split()[0]
    return None


def exact_aliases(blocks: list[HostBlock]) -> list[str]:
    aliases: set[str] = set()
    for block in blocks:
        for pattern in block.patterns:
            if pattern.startswith("!") or "*" in pattern or "?" in pattern:
                continue
            aliases.add(pattern)
    return sorted(aliases)


def alias_summaries(blocks: list[HostBlock]) -> list[tuple[str, str | None]]:
    aliases: dict[str, str | None] = {}
    for block in blocks:
        for pattern in block.patterns:
            if pattern.startswith("!") or "*" in pattern or "?" in pattern:
                continue
            hostname = block.directives.get("hostname")
            hostname = hostname.split()[0] if hostname else None
            if pattern not in aliases or (not aliases[pattern] and hostname):
                aliases[pattern] = hostname
    return sorted(aliases.items())


def parse_remote_url(url: str) -> ParsedRemote:
    if SCHEME_RE.match(url):
        parsed = urllib.parse.urlsplit(url)
        scheme = parsed.scheme.lower()
        if scheme in {"http", "https", "ssh"}:
            return ParsedRemote(
                original=url,
                scheme=scheme,
                host=(parsed.hostname or "").lower(),
                username=parsed.username,
                password=parsed.password,
            )
        return ParsedRemote(original=url, scheme=scheme, host=(parsed.hostname or "").lower())
    if WINDOWS_PATH_RE.match(url) or url.startswith(("/", "./", "../", "~")):
        return ParsedRemote(original=url, scheme="local")
    scp = SCP_LIKE_RE.match(url)
    if scp:
        return ParsedRemote(
            original=url,
            scheme="ssh",
            host=scp.group("host").lower(),
            username=scp.group("user"),
        )
    return ParsedRemote(original=url, scheme="local")


def is_alias_like_host(host: str) -> bool:
    host = host.strip("[]").lower()
    return bool(host) and host != "localhost" and "." not in host and ":" not in host


def git_result(repo_root: Path, *args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        ["git", *args],
        cwd=repo_root,
        text=True,
        encoding="utf-8",
        errors="replace",
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )


def list_remotes(repo_root: Path) -> list[Remote]:
    result = git_result(repo_root, "remote", "-v")
    if result.returncode != 0:
        raise RuntimeError(result.stderr.strip() or "git remote -v failed")
    remotes: list[Remote] = []
    for line in result.stdout.splitlines():
        match = re.match(r"^(\S+)\s+(\S+)\s+\((fetch|push)\)\s*$", line)
        if match:
            remotes.append(Remote(name=match.group(1), url=match.group(2), direction=match.group(3)))
    return remotes


def local_config_value(repo_root: Path, key: str) -> str | None:
    result = git_result(repo_root, "config", "--local", "--get", key)
    if result.returncode != 0:
        return None
    value = result.stdout.strip()
    return value or None


def url_rewrite_rules(repo_root: Path) -> list[tuple[str, str, str]]:
    result = git_result(repo_root, "config", "--get-regexp", r"^url\..*insteadof$")
    if result.returncode == 1:
        return []
    if result.returncode != 0:
        raise RuntimeError(result.stderr.strip() or "git config --get-regexp insteadOf failed")
    rules: list[tuple[str, str, str]] = []
    for line in result.stdout.splitlines():
        if not line.strip():
            continue
        parts = line.split(None, 1)
        if len(parts) != 2:
            continue
        key, value = parts
        lower = key.lower()
        if not lower.startswith("url."):
            continue
        if lower.endswith(".pushinsteadof"):
            suffix = ".pushinsteadof"
            kind = "pushInsteadOf"
        elif lower.endswith(".insteadof"):
            suffix = ".insteadof"
            kind = "insteadOf"
        else:
            continue
        base = key[len("url.") : -len(suffix)]
        rules.append((base, value.strip(), kind))
    return rules


def is_http_text(value: str) -> bool:
    return value.lower().startswith(("http://", "https://"))


def is_ssh_text(value: str) -> bool:
    if SCHEME_RE.match(value):
        return value.lower().startswith("ssh://")
    return not WINDOWS_PATH_RE.match(value) and bool(SCP_PREFIX_RE.match(value))


def redact_url(url: str) -> str:
    if not SCHEME_RE.match(url):
        return url
    parsed = urllib.parse.urlsplit(url)
    if "@" not in parsed.netloc:
        return url
    hostpart = parsed.netloc.rsplit("@", 1)[1]
    netloc = f"<redacted>@{hostpart}"
    return urllib.parse.urlunsplit((parsed.scheme, netloc, parsed.path, parsed.query, parsed.fragment))


def check_url_rewrites(repo_root: Path) -> list[str]:
    failures: list[str] = []
    for base, original, kind in url_rewrite_rules(repo_root):
        if is_http_text(base) and is_ssh_text(original):
            failures.append(f"url rewrite 把 SSH 改写为 HTTP(S)：{redact_url(base)} {kind} {redact_url(original)}")
    return failures


def check_remotes(
    remotes: list[Remote],
    blocks: list[HostBlock],
    allow_https_remote: set[str],
    allow_https_url: set[str],
) -> tuple[list[str], list[str]]:
    failures: list[str] = []
    notes: list[str] = []
    unique: set[tuple[str, str]] = set()
    for remote in remotes:
        key = (remote.name, remote.url)
        if key in unique:
            continue
        unique.add(key)
        parsed = parse_remote_url(remote.url)
        label = f"remote {remote.name} ({redact_url(remote.url)})"
        if parsed.scheme in {"http", "https"}:
            if parsed.username is not None or parsed.password is not None:
                failures.append(f"{label}: HTTP(S) URL 含 userinfo，可能泄露 token/凭据；不得写入 remote URL")
            elif remote.name not in allow_https_remote and remote.url not in allow_https_url:
                failures.append(f"{label}: HTTP(S) Git remote 默认不允许；请改用 SSH，或显式记录并传入 HTTP(S) 例外")
            else:
                notes.append(f"{label}: 使用已声明的 HTTP(S) 例外")
        elif parsed.scheme == "ssh":
            if parsed.password is not None:
                failures.append(f"{label}: SSH URL 不得包含密码")
            if parsed.host and is_alias_like_host(parsed.host):
                hostname = hostname_for_alias(blocks, parsed.host)
                if not hostname:
                    failures.append(f"{label}: SSH host alias `{parsed.host}` 未在 OpenSSH config 中解析到 HostName")
                else:
                    notes.append(f"{label}: SSH alias `{parsed.host}` -> `{hostname}`")
        elif parsed.scheme in {"local", "file"}:
            notes.append(f"{label}: local/file remote，不参与远端 transport 检查")
        else:
            failures.append(f"{label}: 非 SSH transport `{parsed.scheme}` 不符合 SSH-first 政策")
    return failures, notes


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo-root", default=".", help="git 仓库根目录，默认当前目录")
    parser.add_argument("--ssh-config", default=str(Path.home() / ".ssh" / "config"), help="OpenSSH config 路径")
    parser.add_argument("--require-local-identity", action="store_true", help="要求仓库本地 config 设置 user.name/user.email")
    parser.add_argument("--allow-https-remote", action="append", default=[], help="显式允许 HTTP(S) transport 的 remote 名，可重复")
    parser.add_argument("--allow-https-url", action="append", default=[], help="显式允许的完整 HTTP(S) remote URL，可重复")
    parser.add_argument("--list-ssh-aliases", action="store_true", help="只列出 OpenSSH config 中的精确 Host alias，不检查仓库")
    args = parser.parse_args()

    ssh_config = Path(args.ssh_config).expanduser()
    blocks = parse_ssh_config_file(ssh_config)

    if args.list_ssh_aliases:
        aliases = alias_summaries(blocks)
        if aliases:
            print("OpenSSH config 精确 Host alias：")
            for alias, hostname in aliases:
                suffix = f" -> {hostname}" if hostname else " -> <no HostName>"
                print(f"- {alias}{suffix}")
        else:
            print("OpenSSH config 中未发现精确 Host alias（或 config 不存在）")
        return 0

    repo_root = Path(args.repo_root).resolve()
    try:
        remotes = list_remotes(repo_root)
        rewrite_failures = check_url_rewrites(repo_root)
    except (RuntimeError, OSError) as exc:
        print(f"git policy 检查失败：无法读取 git remote/config：{exc}")
        return 1

    failures, notes = check_remotes(
        remotes,
        blocks,
        set(args.allow_https_remote),
        set(args.allow_https_url),
    )
    failures = rewrite_failures + failures

    if args.require_local_identity:
        missing = [key for key in ("user.name", "user.email") if not local_config_value(repo_root, key)]
        if missing:
            failures.append("仓库本地 config 缺少显式身份：" + ", ".join(missing))

    if failures:
        print("git policy 检查失败：")
        for failure in failures:
            print(f"- {failure}")
        return 1

    if not remotes:
        notes.append("未配置 git remote；远端 transport 检查通过")
    print("git policy 检查通过")
    for note in notes:
        print(f"- {note}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
