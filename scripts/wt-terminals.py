#!/usr/bin/env python3
"""Inspect or retire only the current supervisor's labeled worktree children."""

import json
import os
import re
import subprocess
import sys


class SafetyError(Exception):
    pass


def run_json(args, cwd=None):
    try:
        result = subprocess.run(args, cwd=cwd, check=True, text=True, capture_output=True)
        return json.loads(result.stdout)
    except (OSError, subprocess.CalledProcessError, json.JSONDecodeError) as exc:
        raise SafetyError(f"cannot read {' '.join(args)}: {exc}") from exc


def terminals(args):
    result = run_json(["hc", "ls", "--all", "--json", *args])
    if not isinstance(result, dict) or not isinstance(result.get("terminals"), list):
        raise SafetyError("unexpected hc ls response")
    return result["terminals"]


def get_terminal(address):
    result = run_json(["hc", "get", "--json", address])
    if not isinstance(result, dict) or result.get("address") != address:
        raise SafetyError(f"unexpected hc get response for {address}")
    return result


def valid_child(term, owner, issue, path):
    labels = term.get("labels")
    return (
        isinstance(labels, dict)
        and labels.get("owner") == owner
        and labels.get("issue") == issue
        and labels.get("role") in ("implementer", "reviewer")
        and term.get("parent") == owner
        and term.get("cwd") == path
        and term.get("state") in ("live", "finished")
    )


def discover(owner, issue, path):
    # The filtered list finds claimed children even if their cwd or parent is
    # inconsistent. The full list also finds unlabeled or partially labeled
    # terminals in this worktree, which must not be silently claimed.
    claimed = terminals(["--label", f"owner={owner}", "--label", f"issue={issue}"])
    all_terms = terminals([])
    records = {}
    for term in claimed + all_terms:
        if not isinstance(term, dict):
            raise SafetyError("unexpected terminal entry")
        address = term.get("address")
        if not isinstance(address, str) or not re.fullmatch(r"t[0-9a-z]+", address):
            raise SafetyError("unexpected non-local terminal address")
        if term in claimed or term.get("cwd") == path or term.get("parent") == owner:
            records[address] = get_terminal(address)

    matches = []
    for address, term in records.items():
        labels = term.get("labels")
        if not isinstance(labels, dict):
            raise SafetyError(f"missing labels for {address}; resolve ownership manually")
        if valid_child(term, owner, issue, path):
            matches.append(term)
            continue
        # Other supervisors' explicitly owned terminals are never candidates.
        # But a claim involving our identity, or an unowned record for this
        # issue in this worktree, makes automatic ownership ambiguous.
        if ((labels.get("owner") == owner and labels.get("issue") == issue)
                or (term.get("cwd") == path and labels.get("owner") == owner)
                or (term.get("parent") == owner and labels.get("issue") == issue)
                or (term.get("cwd") == path and term.get("parent") == owner)
                or (term.get("cwd") == path and labels.get("issue") == issue
                    and not labels.get("owner"))):
            raise SafetyError(f"ambiguous ownership or metadata for {address}; inspect with hc get")
    return sorted(matches, key=lambda term: term["address"])


def pr_status(main_dir, branch):
    prs = run_json(["gh", "pr", "list", "--head", branch, "--state", "all", "--limit", "1000",
                    "--json", "headRefName,isCrossRepository,state,number,url"], cwd=main_dir)
    if not isinstance(prs, list):
        raise SafetyError("unexpected gh pr list response")
    relevant = []
    for pr in prs:
        if not isinstance(pr, dict) or not all(key in pr for key in
                ("headRefName", "isCrossRepository", "state", "number", "url")):
            raise SafetyError("unexpected pull request entry")
        if pr["headRefName"] == branch and pr["isCrossRepository"] is False:
            if pr["state"] not in ("OPEN", "CLOSED", "MERGED"):
                raise SafetyError("unexpected pull request state")
            relevant.append(pr)
    if any(pr["state"] == "OPEN" for pr in relevant):
        return None
    return next((pr for pr in relevant if pr["state"] in ("CLOSED", "MERGED")), None)


def main():
    if len(sys.argv) != 5 or sys.argv[1] not in ("clean", "terminals", "stale"):
        raise SafetyError("invoke through scripts/wt-clean.sh")
    mode, name, path, main_dir = sys.argv[1:]
    match = re.fullmatch(r"([a-z][a-z0-9]*)-([1-9][0-9]*)-([a-z0-9]+(?:-[a-z0-9]+)*)", name)
    owner = os.environ.get("HC_TERMINAL_ID", "")
    if not match:
        raise SafetyError("discovery requires a name like feat-123-example; use explicit names otherwise")
    if not re.fullmatch(r"t[0-9a-z]+", owner):
        raise SafetyError("HC_TERMINAL_ID must identify the local supervisor; use explicit names otherwise")
    issue = match[2]
    candidates = discover(owner, issue, path)
    if mode == "stale":
        pr = pr_status(main_dir, f"{match[1]}/{issue}-{match[3]}") if candidates else None
        print("ADDRESS\tROLE\tSTATE\tREASON")
        for term in candidates:
            reasons = []
            if term["state"] == "finished":
                reasons.append("finished")
            if pr:
                reasons.append(f"PR #{pr['number']} {pr['state'].lower()} {pr['url']}")
            if reasons:
                print(f"{term['address']}\t{term['labels']['role']}\t{term['state']}\t{'; '.join(reasons)}")
        return

    for term in candidates:
        address = term["address"]
        current = get_terminal(address)
        if not valid_child(current, owner, issue, path):
            raise SafetyError(f"{address} changed since discovery; no further cleanup performed")
        print(f"Stopping hc terminal: {address}", flush=True)
        if current["state"] == "live":
            result = subprocess.run(["hc", "kill", address], check=False)
            if result.returncode != 0 and get_terminal(address).get("state") != "finished":
                raise SafetyError(f"hc kill failed for {address}")
        subprocess.run(["hc", "rm", address], check=True)


if __name__ == "__main__":
    try:
        main()
    except (SafetyError, OSError, subprocess.CalledProcessError) as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        sys.exit(1)
