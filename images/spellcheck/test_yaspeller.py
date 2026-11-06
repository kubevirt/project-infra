#!/usr/bin/env python3
"""Lightweight tests for images/spellcheck/yaspeller (requires markdown-it-py and cspell)."""

from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path


def test_typo_detected(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        root = Path(td)
        (root / "a.md").write_text("This has a mispelllll token.\n", encoding="utf-8")
        cfg = {
            "byWords": True,
            "ignoreUrls": True,
            "findRepeatWords": False,
            "ignoreDigits": True,
            "lang": "en",
            "fileExtensions": [".md"],
            "excludeFiles": [],
            "dictionary": [],
        }
        ycfg = root / "yaspeller.json"
        ycfg.write_text(json.dumps(cfg), encoding="utf-8")
        proc = subprocess.run(
            [sys.executable, str(script), "-c", str(ycfg), str(root)],
            capture_output=True,
            text=True,
        )
        assert proc.returncode == 1, (proc.stdout, proc.stderr)
        assert "✗" in proc.stdout, proc.stdout


def test_regex_dictionary_allows_vm(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        root = Path(td)
        (root / "a.md").write_text("VirtualMachine is ok.\n", encoding="utf-8")
        cfg = {
            "byWords": True,
            "ignoreUrls": True,
            "findRepeatWords": False,
            "ignoreDigits": True,
            "lang": "en",
            "fileExtensions": [".md"],
            "excludeFiles": [],
            "dictionary": ["(VM|vm)(s|’s|'s)?"],
        }
        ycfg = root / "yaspeller.json"
        ycfg.write_text(json.dumps(cfg), encoding="utf-8")
        proc = subprocess.run(
            [sys.executable, str(script), "-c", str(ycfg), str(root)],
            capture_output=True,
            text=True,
        )
        assert proc.returncode == 0, (proc.stdout, proc.stderr)


def test_exclude_files(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        root = Path(td)
        excl = root / "excluded"
        excl.mkdir()
        (excl / "x.md").write_text("mispelllll here\n", encoding="utf-8")
        (root / "good.md").write_text("Plain.\n", encoding="utf-8")
        cfg = {
            "byWords": True,
            "ignoreUrls": True,
            "findRepeatWords": False,
            "ignoreDigits": True,
            "lang": "en",
            "fileExtensions": [".md"],
            "excludeFiles": [str(excl)],
            "dictionary": [],
        }
        ycfg = root / "yaspeller.json"
        ycfg.write_text(json.dumps(cfg), encoding="utf-8")
        proc = subprocess.run(
            [sys.executable, str(script), "-c", str(ycfg), str(root)],
            capture_output=True,
            text=True,
        )
        assert proc.returncode == 0, (proc.stdout, proc.stderr)


def test_repeat_word(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        root = Path(td)
        (root / "a.md").write_text("The the sentence.\n", encoding="utf-8")
        cfg = {
            "byWords": True,
            "ignoreUrls": True,
            "findRepeatWords": True,
            "ignoreDigits": True,
            "lang": "en",
            "fileExtensions": [".md"],
            "excludeFiles": [],
            "dictionary": [],
        }
        ycfg = root / "yaspeller.json"
        ycfg.write_text(json.dumps(cfg), encoding="utf-8")
        proc = subprocess.run(
            [sys.executable, str(script), "-c", str(ycfg), str(root)],
            capture_output=True,
            text=True,
        )
        assert proc.returncode == 1, (proc.stdout, proc.stderr)
        assert "Repeated word" in proc.stdout, proc.stdout


def run_fixture(script, root, text, env=None, **options):
    (root / "a.md").write_text(text, encoding="utf-8")
    config = root / "yaspeller.json"
    config.write_text(json.dumps(options), encoding="utf-8")
    return subprocess.run([sys.executable, str(script), "-c", str(config), str(root)],
                          capture_output=True, text=True, env=env)


def test_keeps_existing_config(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        root = Path(td)
        existing = root / ".cspell-yaspeller-shim.json"
        existing.write_text("user contents")
        result = run_fixture(script, root, "Hello.")
        assert result.returncode == 0, result.stderr
        assert existing.is_file() and existing.read_text() == "user contents", "user config lost"


def test_regex_word_boundaries(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        root = Path(td)
        options = {"dictionary": ["zqx(?:plugh|snarf)"]}
        result = run_fixture(script, root, "zqxplugh.", **options)
        assert result.returncode == 0, (result.stdout, result.stderr)
        result = run_fixture(script, root, "zqxplughcomputer.", **options)
        assert result.returncode == 1, (result.stdout, result.stderr)


def test_ignored_iframe(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        result = run_fixture(script, Path(td), '<iframe title="thing">mispelllll</iframe>')
        assert result.returncode == 0, (result.stdout, result.stderr)


def test_short_repeats_and_hidden_paths(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        root = Path(td)
        hidden = root / ".jekyll-cache"
        hidden.mkdir()
        (hidden / "cached.md").write_text("word word", encoding="utf-8")
        result = run_fixture(script, root, "to to", findRepeatWords=True,
                             excludeFiles=["/srv/.jekyll-cache/"])
        assert result.returncode == 1 and "Repeated word: to" in result.stdout, result.stdout
        assert "cached.md" not in result.stdout, result.stdout


def test_repeats_skip_ignored_markup(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        result = run_fixture(script, Path(td),
                             "<iframe>to to</iframe>\n```sh\nmake make\n```\nto to\n",
                             findRepeatWords=True)
        lines = [line for line in result.stdout.splitlines() if "Repeated word" in line]
        assert result.returncode == 1 and lines == ["✗ a.md:5 Repeated word: to"], lines


def test_markdown_code_spans(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        result = run_fixture(script, Path(td),
                             "`make make` and ``use `here here` now``.\n"
                             "Across `one\nword word` here.\nto to\n",
                             findRepeatWords=True)
        repeats = [line for line in result.stdout.splitlines() if "Repeated word:" in line]
        assert result.returncode == 1 and repeats == ["✗ a.md:4 Repeated word: to"], (repeats, result.stderr)


def test_repeats_separated_by_markup(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        result = run_fixture(script, Path(td),
                             "the <code>value</code> the\n"
                             "and <iframe>value\nvalue</iframe> and\n"
                             "to to\n", findRepeatWords=True)
        repeats = [line for line in result.stdout.splitlines() if "Repeated word:" in line]
        assert result.returncode == 1 and repeats == ["✗ a.md:4 Repeated word: to"], (repeats, result.stderr)


def test_code_spans_respect_blocks_and_escapes(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        fixture = ("`open\n# Please go go`\n\n"
                   "- `open\n- Stay stay`\n\n"
                   + r"\\`make make`" + "\n"
                   + r"\`read read`" + "\n\n"
                   + "Go go with ![`make make`](icon.png).\n")
        result = run_fixture(script, Path(td), fixture, findRepeatWords=True)
        repeats = [line for line in result.stdout.splitlines() if "Repeated word:" in line]
        assert result.returncode == 1 and repeats == [
            "✗ a.md:2 Repeated word: go", "✗ a.md:5 Repeated word: Stay",
            "✗ a.md:8 Repeated word: read", "✗ a.md:10 Repeated word: Go",
        ], (repeats, result.stderr)


def test_cspell_errors(script: Path) -> None:
    with tempfile.TemporaryDirectory() as td:
        root = Path(td)
        fake = root / "cspell"
        env = dict(os.environ, PATH=td + os.pathsep + os.environ["PATH"])
        for code, lines in ((1, ["configuration error"]), (2, ["a.md:1:1 - Unknown word (zzzz)", "tool failed"])):
            fake.write_text("#!/bin/sh\n" + "".join("echo '" + line + "'\n" for line in lines)
                            + "exit " + str(code) + "\n", encoding="utf-8")
            fake.chmod(0o755)
            result = run_fixture(script, root, "word", env=env)
            assert result.returncode == code and lines[-1] in result.stderr, (result.stdout, result.stderr)


def main() -> int:
    repo_root = Path(__file__).resolve().parents[2]
    script = repo_root / "images" / "spellcheck" / "yaspeller"
    if not script.is_file():
        print(f"missing {script}", file=sys.stderr)
        return 2
    if not shutil.which("cspell"):
        print(
            "cspell not on PATH; install with: npm install -g cspell@10.4.0",
            file=sys.stderr,
        )
        return 2
    tests = [test_typo_detected, test_regex_dictionary_allows_vm, test_exclude_files, test_repeat_word,
             test_keeps_existing_config, test_regex_word_boundaries, test_ignored_iframe,
             test_short_repeats_and_hidden_paths, test_repeats_skip_ignored_markup, test_markdown_code_spans,
             test_repeats_separated_by_markup, test_code_spans_respect_blocks_and_escapes, test_cspell_errors]
    for t in tests:
        try:
            t(script)
        except AssertionError as e:
            print(f"FAIL {t.__name__}: {e}", file=sys.stderr)
            return 1
        print(f"ok {t.__name__}")
    print("all tests passed")
    return 0


if __name__ == "__main__":
    sys.exit(main())
