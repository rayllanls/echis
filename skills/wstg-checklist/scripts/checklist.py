#!/usr/bin/env python3
"""Keeps the OWASP WSTG checklist of a task: what was tested, what was not, what does not apply."""
import argparse
import json
import os
import re
import sys
import tempfile
import time
from pathlib import Path

GUIDE = json.loads((Path(__file__).parent / "wstg-4.2.json").read_text(encoding="utf-8"))
TESTS = {t["id"]: t for c in GUIDE["categories"] for t in c["tests"]}
STATUSES = ("tested", "not-tested", "not-applicable")


def task_dir():
    # A worker runs in <task>/i<intent>; every agent of the task shares the file in <task>.
    here = Path.cwd()
    if re.fullmatch(r"i\d+", here.name) and here.parent.parent.name == "tasks":
        return here.parent
    return here


class Lock:
    """Workers mark at the same time; a lock file keeps them from overwriting each other."""

    def __init__(self, path):
        self.path = Path(str(path) + ".lock")

    def __enter__(self):
        deadline = time.time() + 15
        while True:
            try:
                os.close(os.open(self.path, os.O_CREAT | os.O_EXCL))
                return
            except FileExistsError:
                if time.time() > deadline:
                    sys.exit(f"The checklist is locked. If no other agent is using it, delete {self.path}")
                time.sleep(0.05)

    def __exit__(self, *_):
        self.path.unlink(missing_ok=True)


def load(path):
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except FileNotFoundError:
        return {}


def save(path, marks):
    fd, tmp = tempfile.mkstemp(dir=path.parent, prefix=path.name)
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        json.dump(marks, f, indent=1, ensure_ascii=False, sort_keys=True)
    os.replace(tmp, path)


def select(prefix):
    prefix = (prefix or "").upper()
    if prefix and not prefix.startswith("WSTG-"):
        prefix = "WSTG-" + prefix
    found = [t for t in TESTS if t.startswith(prefix)]
    if not found:
        sys.exit(f"Unknown test or category: {prefix}")
    return found


def status(marks, test):
    return marks.get(test, {}).get("status", "not-tested")


def cmd_mark(args, path):
    test = args.test.upper()
    if test not in TESTS:
        sys.exit(f"Unknown test: {args.test}. Use the full identifier, such as WSTG-INPV-05")
    note = args.note.strip()
    if not note:
        sys.exit("The note cannot be empty: say what was done and the result, or why it was not done")
    with Lock(path):
        marks = load(path)
        marks[test] = {"status": args.status, "note": note, "finding": args.finding, "time": int(time.time())}
        save(path, marks)
    print(f"{test} ({TESTS[test]['name']}): {args.status}")


def cmd_list(args, path):
    marks = load(path)
    for test in select(args.category):
        if args.status and status(marks, test) != args.status:
            continue
        note = marks.get(test, {}).get("note", "")
        print(f"[{status(marks, test)}] {test} {TESTS[test]['name']}" + (f" - {note}" if note else ""))


def cmd_show(args, _):
    for test in select(args.test):
        print(f"{test} {TESTS[test]['name']}\n  {TESTS[test]['reference']}")


def cell(text):
    return re.sub(r"\s+", " ", str(text)).replace("\\", "\\\\").replace("|", "\\|")


def cmd_report(args, path):
    marks = load(path)
    count = {s: sum(status(marks, t) == s for t in TESTS) for s in STATUSES}
    lines = [
        "# OWASP WSTG checklist",
        "",
        f"{count['tested']} tested, {count['not-tested']} not tested, "
        f"{count['not-applicable']} not applicable, of {len(TESTS)}.",
        "",
        "\"Tested\" means that the test was carried out, not that the target is safe.",
    ]
    for category in GUIDE["categories"]:
        lines += ["", f"## {category['name']}", "", "| Test | Status | Finding | Note |", "|---|---|---|---|"]
        for t in category["tests"]:
            m = marks.get(t["id"], {})
            lines.append(
                f"| [{t['id']}]({t['reference']}) {cell(t['name'])} | {status(marks, t['id'])} "
                f"| {cell(m.get('finding') or '')} | {cell(m.get('note', ''))} |"
            )
    lines += ["", GUIDE["source"], ""]
    out = path.with_suffix(".md")
    out.write_text("\n".join(lines), encoding="utf-8")
    print(f"{lines[2]}\n{out}")


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--dir", type=Path, help="folder of the checklist (default: the folder of the task)")
    sub = p.add_subparsers(required=True)
    s = sub.add_parser("mark", help="record the status of one test")
    s.add_argument("test")
    s.add_argument("status", choices=STATUSES)
    s.add_argument("--note", required=True, help="what was done and the result, or why it was not done")
    s.add_argument("--finding", default="", help="identifier of the recorded finding, if there is one")
    s.set_defaults(run=cmd_mark)
    s = sub.add_parser("list", help="list the tests and their status")
    s.add_argument("category", nargs="?", help="such as INPV")
    s.add_argument("--status", choices=STATUSES)
    s.set_defaults(run=cmd_list)
    s = sub.add_parser("show", help="show the name and the guide page of a test or category")
    s.add_argument("test")
    s.set_defaults(run=cmd_show)
    s = sub.add_parser("report", help="write wstg-checklist.md")
    s.set_defaults(run=cmd_report)
    args = p.parse_args()
    args.run(args, (args.dir or task_dir()) / "wstg-checklist.json")


if __name__ == "__main__":
    main()
