#!/usr/bin/env python3
"""校验 VERSION 文件、SemVer 格式与 release tag 一致性。"""

from __future__ import annotations

import argparse
import os
import re
import sys
from pathlib import Path

SEMVER_RE = re.compile(
    r"^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)"
    r"(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)"
    r"(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?"
    r"(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$"
)


def split_version(value: str) -> tuple[str, str | None, str | None]:
    without_build, sep, build = value.partition("+")
    core, dash, prerelease = without_build.partition("-")
    return core, prerelease if dash else None, build if sep else None


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo-root", default=".", help="git 仓库根目录，默认当前目录")
    parser.add_argument("--version-file", default="VERSION")
    parser.add_argument("--tag", help="release tag；默认读取 GitHub tag context")
    parser.add_argument("--require-release", action="store_true", help="要求 VERSION 不带 prerelease 后缀")
    args = parser.parse_args()

    repo_root = Path(args.repo_root).resolve()
    version_path = repo_root / args.version_file
    failures: list[str] = []
    try:
        raw = version_path.read_text(encoding="utf-8")
    except OSError as exc:
        print(f"version check 失败：无法读取 {version_path}: {exc}")
        return 1

    lines = raw.splitlines()
    if len(lines) != 1 or not raw.endswith("\n") or lines[0] != lines[0].strip():
        failures.append("VERSION 必须且只能包含一行以换行结尾的版本号")
    version = raw.strip()
    if not SEMVER_RE.fullmatch(version):
        failures.append(f"VERSION 不是合法 Semantic Versioning 2.0.0：{version!r}")

    _core, prerelease, _build = split_version(version)
    if args.require_release and prerelease:
        failures.append(f"release 构建不得使用 prerelease VERSION：{version}")
    is_dev = bool(prerelease and prerelease.split(".")[0] == "dev")

    tag = args.tag
    if not tag and os.environ.get("GITHUB_REF_TYPE") == "tag":
        tag = os.environ.get("GITHUB_REF_NAME", "")
    if tag:
        if not tag.startswith("v"):
            failures.append(f"release tag 必须使用 v 前缀：{tag}")
        tag_version = tag[1:] if tag.startswith("v") else tag
        if not SEMVER_RE.fullmatch(tag_version):
            failures.append(f"release tag 不是合法 v 前缀 SemVer：{tag}")
        elif tag_version != version:
            failures.append(f"release tag {tag} 与 VERSION {version} 不一致")
        if is_dev:
            failures.append(f"开发版本 {version} 不得作为 release tag")

    if failures:
        print("version check 失败：")
        for failure in failures:
            print(f"- {failure}")
        return 1
    print(f"version check 通过：{version}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
