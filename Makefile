.PHONY: help check-baseline check-main hc-install status wt-list

help:
	@echo "Targets:"
	@echo "  make hc-install    Symlink hc/templates/*.md into ~/.config/herdr-core/templates/"
	@echo "  make check-baseline  Fail if baseline documents are deleted or renamed"
	@echo "  make check-main    Verify main/ is clean and on detached HEAD"
	@echo "  make wt-list       List active git worktrees"
	@echo "  make status        Show main/ status, worktrees, and live hc terminals"
	@echo ""
	@echo "Scripts:"
	@echo "  ./scripts/project-init.sh <repo-url> [project-dir]"
	@echo "  ./scripts/wt-new.sh <type> <issue-num> <slug> [base-ref]"
	@echo "  ./scripts/wt-clean.sh <worktree-name> [hc-terminal ...]"

hc-install:
	@./hc/install-templates.sh

check-baseline:
	@./scripts/check-baseline.sh

check-main:
	@./scripts/check-main-clean.sh

wt-list:
	@git -C main worktree list

status: check-main wt-list
	@echo "--- hc terminals ---"
	@hc ls --table 2>/dev/null || echo "(hc not running)"
