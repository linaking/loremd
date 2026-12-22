# AGENTS.md

## Implementing an issue

Unless Lina says otherwise:

1. **Branch** from `main` as `issue/<number>-<slug>` and commit the work there.
2. **Validate** every acceptance criterion by running it: a command, a test, or a probe. When all pass, edit the issue body to check off each box (`gh issue edit <number> --body-file ...`). A criterion that fails, or that can only be checked by a human, stays unchecked.
3. **Push** the branch to `origin`.
4. **Report** to Lina which criteria you checked and how, and list what Lina should verify by hand before merging: unchecked criteria, anything you checked only by eye, and risks the tests don't cover. Say "nothing" when nothing needs her.

## Agent skills

### Issue tracker

Issues live in GitHub Issues on `linaking/loremd`, managed with the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

The five default roles, applied as GitHub labels. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
