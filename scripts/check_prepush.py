#!/usr/bin/env python3
"""pgacl-preset push 前本地门禁：尽量镜像 CI，失败时不得 push。"""
from __future__ import annotations

import argparse
import os
import subprocess
import sys
from pathlib import Path


def configure_stdio_utf8() -> None:
    os.environ.setdefault("PYTHONIOENCODING", "utf-8")
    for stream in (sys.stdout, sys.stderr):
        reconfigure = getattr(stream, "reconfigure", None)
        if reconfigure is not None:
            try:
                reconfigure(encoding="utf-8", errors="replace")
            except (OSError, ValueError):
                pass


def run(cmd: list[str], cwd: Path) -> tuple[int, str]:
    proc = subprocess.run(
        cmd,
        cwd=str(cwd),
        text=True,
        encoding="utf-8",
        errors="replace",
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
    )
    return proc.returncode, proc.stdout or ""


def resolve_base(repo: Path) -> str | None:
    for ref in ("@{upstream}", "origin/main", "main"):
        code, out = run(["git", "rev-parse", "--verify", ref], repo) if ref != "@{upstream}" else run(
            ["git", "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"], repo
        )
        if code == 0 and out.strip():
            return out.strip()
    return None


def main() -> int:
    configure_stdio_utf8()
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", default=".")
    parser.add_argument("--base")
    parser.add_argument("--skip-tests", action="store_true")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    py = sys.executable
    scripts = repo / "scripts"
    failures: list[str] = []

    def check(name: str, cmd: list[str]) -> None:
        code, out = run(cmd, repo)
        print(f"[{'OK' if code == 0 else 'FAIL'}] {name}")
        if code != 0:
            failures.append(name)
            tail = "\n".join(out.splitlines()[-10:])
            print(f"      输出尾部: {tail}")

    base = args.base or resolve_base(repo)
    rng = f"{base}..HEAD" if base else "HEAD"
    if base:
        code, out = run(["git", "rev-list", "--count", rng], repo)
        count = out.strip() if code == 0 else "?"
    else:
        count = "1"
    print(f"outgoing range: {rng}（{count} 个待 push 提交）")

    if count == "0":
        print("[OK] commit messages（0 个待 push 提交）")
    else:
        check("commit messages", [py, str(scripts / "check_commit_messages.py"), "--git-range", rng, "--repo", str(repo)])
    check("diff whitespace", ["git", "diff", "--check", rng])
    check("docs/secrets/artifacts/governance", ["bash", "scripts/check_docs.sh"])
    if base:
        check("agents mutation guard", [py, str(scripts / "check_agents_mutation.py"), "--repo-root", str(repo), "--base-ref", base])
    if not args.skip_tests:
        check("go tests", ["go", "test", "./..."])
        check("web syntax", ["node", "--check", "web/app.js"])

    if failures:
        print(f"\npre-push 门禁失败 {len(failures)} 项：{', '.join(failures)}。不得 push。")
        return 1
    print("\npre-push 门禁全部通过，可以 push。")
    return 0


if __name__ == "__main__":
    sys.exit(main())
