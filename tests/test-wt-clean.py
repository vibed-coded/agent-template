#!/usr/bin/env python3
"""Local-only lifecycle fixtures; hc and gh are replaced by this file's mocks."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest


ROOT = Path(__file__).resolve().parent.parent


def mock():
    data_path = Path(os.environ["MOCK_DATA"])
    data = json.loads(data_path.read_text())
    args = sys.argv[1:]
    with Path(os.environ["MOCK_LOG"]).open("a") as log:
        log.write(json.dumps([Path(sys.argv[0]).name, *args]) + "\n")
    if Path(sys.argv[0]).name == "gh":
        if data.get("gh_error"):
            sys.exit(1)
        print(json.dumps(data.get("prs", [])))
        return
    if args[0] == "ls":
        terms = data["terminals"]
        for index, arg in enumerate(args):
            if arg == "--label":
                key, value = args[index + 1].split("=", 1)
                terms = [term for term in terms if term.get("labels", {}).get(key) == value]
        # Match hc ls: labels live in hc get, not necessarily in ls.
        print(json.dumps({"terminals": [{k: v for k, v in term.items() if k != "labels"} for term in terms]}))
    elif args[0] == "get":
        term = next((t for t in data["terminals"] if t["address"] == args[-1]), None)
        if term is None:
            sys.exit(3)
        print(json.dumps(term))
    elif args[0] in ("kill", "rm"):
        term = next((t for t in data["terminals"] if t["address"] == args[1]), None)
        if term is None:
            sys.exit(3)
        if args[0] == "kill":
            term["state"] = "finished"
        else:
            data["terminals"].remove(term)
        data_path.write_text(json.dumps(data))
    else:
        sys.exit(2)


class LifecycleTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(dir=ROOT, prefix=".tmp-lifecycle-")
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        (self.root / "scripts").mkdir()
        (self.root / "worktrees").mkdir()
        (self.root / "bin").mkdir()
        for name in ("wt-clean.sh", "wt-terminals.py", "check-main-clean.sh"):
            shutil.copy(ROOT / "scripts" / name, self.root / "scripts" / name)
        for name in ("hc", "gh"):
            shutil.copy(__file__, self.root / "bin" / name)
            (self.root / "bin" / name).chmod(0o755)
        self.env = os.environ.copy()
        for key in list(self.env):
            if key.startswith("GIT_"):
                self.env.pop(key)
        self.env.update(PATH=f"{self.root / 'bin'}:{os.environ['PATH']}",
                        HC_TERMINAL_ID="t1", MOCK_DATA=str(self.root / "data.json"),
                        MOCK_LOG=str(self.root / "calls.log"), GIT_CONFIG_NOSYSTEM="1",
                        GIT_CONFIG_GLOBAL="/dev/null")
        self.git("init", "-q", "--initial-branch=main", str(self.root / "main"), cwd=self.root)
        self.git("config", "user.name", "Fixture")
        self.git("config", "user.email", "fixture@example.invalid")
        (self.root / "main" / "file").write_text("fixture\n")
        self.git("add", "file")
        self.git("commit", "-qm", "fixture")
        self.git("checkout", "-q", "--detach")
        self.git("worktree", "add", "-q", "-b", "feat/123-example", str(self.worktree))
        self.save([])

    @property
    def worktree(self):
        return self.root / "worktrees" / "feat-123-example"

    def git(self, *args, cwd=None):
        return subprocess.run(["git", *args], cwd=cwd or self.root / "main", env=self.env,
                              check=True, text=True, capture_output=True)

    def term(self, address="t2", **changes):
        term = {"address": address, "cwd": str(self.worktree), "parent": "t1", "state": "live",
                "labels": {"owner": "t1", "issue": "123", "role": "implementer"}}
        term.update(changes)
        return term

    def save(self, terminals, **extra):
        (self.root / "data.json").write_text(json.dumps({"terminals": terminals, **extra}))

    def calls(self):
        path = self.root / "calls.log"
        return [json.loads(line) for line in path.read_text().splitlines()] if path.exists() else []

    def clean(self, *args):
        return subprocess.run([str(self.root / "scripts" / "wt-clean.sh"), *args], cwd=self.root,
                              env=self.env, text=True, capture_output=True)

    def mutations(self):
        return [call for call in self.calls() if call[0] == "hc" and call[1] in ("kill", "rm")]

    def test_scoped_discovery_and_closed_unmerged_preserves_worktree(self):
        (self.worktree / "unmerged-work").write_text("preserve me")
        self.save([self.term(), self.term("t3", state="finished", labels={"owner": "t1", "issue": "123", "role": "reviewer"}),
                   self.term("t4", parent="t9", labels={"owner": "t9", "issue": "123", "role": "reviewer"}),
                   self.term("t5", cwd="/another/project/worktrees/feat-123-example", parent="t9",
                             labels={"owner": "t9", "issue": "123", "role": "implementer"})])
        result = self.clean("--terminals-only", "feat-123-example")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.mutations(), [["hc", "kill", "t2"], ["hc", "rm", "t2"], ["hc", "rm", "t3"]])
        self.assertEqual((self.worktree / "unmerged-work").read_text(), "preserve me")

    def test_ambiguous_metadata_fails_before_any_mutation(self):
        for changes in (
            {"labels": {"issue": "123", "role": "reviewer"}},
            {"labels": {"owner": "t1", "issue": "123"}},
            {"parent": "t9"},
            {"cwd": "/other/project/worktrees/feat-123-example"},
        ):
            with self.subTest(changes=changes):
                self.save([self.term(), self.term("t3", **changes)])
                result = self.clean("--terminals-only", "feat-123-example")
                self.assertNotEqual(result.returncode, 0, result.stdout)
                self.assertIn("ambiguous", result.stderr)
                self.assertEqual(self.mutations(), [])

    def test_stale_inspection_no_mutations_and_pr_state(self):
        terms = [self.term(), self.term("t3", state="finished")]
        closed = {"headRefName": "feat/123-example", "isCrossRepository": False,
                  "state": "CLOSED", "number": 12, "url": "https://example.invalid/12"}
        self.save(terms, prs=[closed])
        result = self.clean("--stale", "feat-123-example")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("t2\timplementer\tlive\tPR #12 closed", result.stdout)
        self.assertIn("t3\timplementer\tfinished\tfinished; PR #12 closed", result.stdout)
        self.assertEqual(self.mutations(), [])
        self.save(terms, prs=[closed, {**closed, "state": "OPEN"}])
        result = self.clean("--stale", "feat-123-example")
        self.assertNotIn("t2\t", result.stdout)
        self.assertIn("t3\t", result.stdout)
        self.save(terms, prs=[{**closed, "state": "MERGED"}])
        self.assertIn("PR #12 merged", self.clean("--stale", "feat-123-example").stdout)
        self.save(terms, prs=[{**closed, "isCrossRepository": True}])
        self.assertNotIn("t2\t", self.clean("--stale", "feat-123-example").stdout)
        self.save(terms, gh_error=True)
        self.assertNotEqual(self.clean("--stale", "feat-123-example").returncode, 0)
        self.assertEqual(self.mutations(), [])

    def test_dirty_worktree_never_stops_or_removes(self):
        self.save([self.term()])
        (self.worktree / "untracked").write_text("save me")
        result = self.clean("feat-123-example")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("uncommitted or untracked", result.stderr)
        self.assertEqual(self.mutations(), [])
        self.assertTrue(self.worktree.exists())

    def test_clean_removes_discovered_terminals_and_clean_worktree(self):
        self.save([self.term()])
        result = self.clean("feat-123-example")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.worktree.exists())
        self.assertEqual(self.mutations(), [["hc", "kill", "t2"], ["hc", "rm", "t2"]])

    def test_clean_removes_worktree_and_explicit_legacy_names(self):
        self.save([self.term(labels={})])
        self.env.pop("HC_TERMINAL_ID")
        (self.root / "scripts" / "wt-terminals.py").unlink()
        result = self.clean("feat-123-example", "t2")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.worktree.exists())
        self.assertEqual(self.mutations(), [["hc", "kill", "t2"], ["hc", "rm", "t2"]])

    def test_missing_identity_and_path_traversal_fail(self):
        self.save([self.term()])
        self.env.pop("HC_TERMINAL_ID")
        self.assertNotEqual(self.clean("--terminals-only", "feat-123-example").returncode, 0)
        self.assertNotEqual(self.clean("../main", "t2").returncode, 0)
        self.assertEqual(self.mutations(), [])

    def test_missing_helper_fails_with_actionable_message(self):
        self.save([self.term()])
        (self.root / "scripts" / "wt-terminals.py").unlink()
        result = self.clean("--terminals-only", "feat-123-example")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("install them or use explicit terminal names", result.stderr)
        self.assertEqual(self.mutations(), [])

    def test_symlink_worktree_is_never_followed(self):
        self.save([self.term()])
        self.git("worktree", "remove", str(self.worktree))
        self.worktree.symlink_to(self.root / "main", target_is_directory=True)
        result = self.clean("--terminals-only", "feat-123-example")
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(self.mutations(), [])

    def test_project_init_installs_and_backfills_helper_without_clobbering(self):
        target = self.root / "initialized"
        init = ROOT / "scripts" / "project-init.sh"
        command = [str(init), str(self.root / "main"), str(target)]
        first = subprocess.run(command, cwd=self.root, env=self.env, text=True, capture_output=True)
        self.assertEqual(first.returncode, 0, first.stderr)
        helper = target / "scripts" / "wt-terminals.py"
        self.assertEqual(helper.read_bytes(), (ROOT / "scripts" / "wt-terminals.py").read_bytes())
        helper.unlink()
        second = subprocess.run(command, cwd=self.root, env=self.env, text=True, capture_output=True)
        self.assertEqual(second.returncode, 0, second.stderr)
        self.assertTrue(helper.exists())
        helper.write_text("local customization")
        third = subprocess.run(command, cwd=self.root, env=self.env, text=True, capture_output=True)
        self.assertEqual(third.returncode, 0, third.stderr)
        self.assertEqual(helper.read_text(), "local customization")


if __name__ == "__main__":
    if Path(sys.argv[0]).name in ("hc", "gh"):
        mock()
    else:
        unittest.main()
