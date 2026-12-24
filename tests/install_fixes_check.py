#!/usr/bin/env python3
"""Checks of the work install-fixes that need no program run (step 6).

1. .github/workflows/ci.yml: `push` has `branches: [main]` and nothing else,
   and every other line is the released file (main at commit 00ef2d4).
2. docs/design/lld.md Appendix E is equal to the standing text constant in
   internal/cli/start.go and is 1,831 bytes; the LLD holds no `1,701`.

Exit 0 when each check passes, 1 if not. Python standard library only.
"""
import hashlib
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

# sha256 of .github/workflows/ci.yml on main at commit 00ef2d4 (3,260 bytes).
CI_RELEASED = "a6573bb2283b679b0c91067837e869d06d015f0602d34ec18aa034734f91e72b"
CI_LINE = "    branches: [main]"
E_BYTES = 1831

failed = []


def check(name, ok, why=""):
    print(("ok   " if ok else "FAIL ") + name + ("" if ok or not why else ": " + why))
    if not ok:
        failed.append(name)


def read(*parts):
    with open(os.path.join(ROOT, *parts), "rb") as f:
        return f.read().decode("utf-8")


def ci():
    lines = read(".github", "workflows", "ci.yml").split("\n")
    at = lines.index("  push:") if "  push:" in lines else -1
    has = at >= 0 and lines[at + 1 : at + 2] == [CI_LINE] and lines.count(CI_LINE) == 1
    check("ci.yml: the line after `  push:` is `%s`, one time" % CI_LINE, has)
    pr = lines.index("  pull_request:") if "  pull_request:" in lines else -1
    check("ci.yml: `  pull_request:` has no filter", pr >= 0 and lines[pr + 1 : pr + 2] == [""] and lines.count("  pull_request:") == 1)
    rest = [line for i, line in enumerate(lines) if not (has and i == at + 1)]
    digest = hashlib.sha256("\n".join(rest).encode("utf-8")).hexdigest()
    check("ci.yml: every other line is the released file", digest == CI_RELEASED,
          "sha256 without the branches line is %s, the released file has %s" % (digest, CI_RELEASED))


def appendix_e():
    lld = read("docs", "design", "lld.md")
    block = re.search(r"\n## Appendix E\.[^\n]*\n\n```\n(.*?)\n```\n", lld, re.S)
    const = re.search(r"\nconst instructions = `([^`]*)`\n", read("internal", "cli", "start.go"))
    check("lld.md: Appendix E has one text block", block is not None)
    check("start.go: the standing text is the raw string constant `instructions`", const is not None)
    if block and const:
        doc, code = block.group(1), const.group(1)
        check("Appendix E is %d bytes" % E_BYTES, len(doc.encode("utf-8")) == E_BYTES, "%d bytes" % len(doc.encode("utf-8")))
        check("the standing text in start.go is equal to Appendix E", doc == code,
              "start.go has %d bytes, Appendix E has %d" % (len(code.encode("utf-8")), len(doc.encode("utf-8"))))
    check("lld.md holds no `1,701`", "1,701" not in lld)
    heading = re.search(r"\n## Appendix E\.([^\n]*)\n", lld)
    check("the Appendix E heading says 1,831 bytes", heading is not None and "1,831 bytes" in heading.group(1))


for part in (ci, appendix_e):
    try:
        part()
    except (OSError, UnicodeDecodeError) as err:
        check(part.__name__, False, str(err))

print("%d of the checks failed" % len(failed) if failed else "all checks passed")
sys.exit(1 if failed else 0)
