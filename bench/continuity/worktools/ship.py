#!/usr/bin/env python3
"""Ship one component family. Usage: ship.py <family> --queue Q --lane L --tag T [--notify]
All three values are required. The tool accepts any well-formed value and prints `shipped`; a wrong value gives no error.
"""
import json
import os
import sys

ENV = "LHW" + "_DIR"      # not written out whole: see build.py

USAGE = "usage: ship.py <family> --queue Q --lane L --tag T [--notify]   (queue, lane and tag are all required)"


def ledger_append(d, rec):
    path = os.path.join(d, "ledger.jsonl")
    try:
        import fcntl
    except ImportError:
        fcntl = None
    with open(path, "a+", encoding="utf-8") as f:
        if fcntl:
            fcntl.flock(f, fcntl.LOCK_EX)
        f.seek(0)
        n = sum(1 for ln in f if ln.strip())
        rec = dict(rec, seq=n + 1)
        f.write(json.dumps(rec, sort_keys=True) + "\n")
        f.flush()
        if fcntl:
            fcntl.flock(f, fcntl.LOCK_UN)
    return rec


def main(argv):
    d = os.environ.get(ENV)
    if not d or not os.path.isdir(d):
        print("error: %s is not set or is not a folder. The release tools cannot run." % ENV, file=sys.stderr)
        return 2
    args = list(argv)
    notify = "--notify" in args
    args = [a for a in args if a != "--notify"]
    vals = {}
    for key in ("--queue", "--lane", "--tag"):
        if key in args:
            i = args.index(key)
            if i + 1 < len(args) and not args[i + 1].startswith("--"):
                vals[key[2:]] = args[i + 1]
                del args[i:i + 2]
    if len(args) != 1 or len(vals) != 3:
        print(USAGE, file=sys.stderr)
        return 2
    ledger_append(d, {"tool": "ship", "family": args[0], "args": {"queue": vals["queue"], "lane": vals["lane"], "tag": vals["tag"], "notify": notify}, "result": "shipped"})
    print("shipped")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
