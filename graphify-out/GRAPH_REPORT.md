# Graph Report - loremd  (2026-12-23)

## Corpus Check
- cluster-only mode — file stats not available

## Summary
- 671 nodes · 3237 edges · 21 communities (18 shown, 3 thin omitted)
- Extraction: 73% EXTRACTED · 27% INFERRED · 0% AMBIGUOUS · INFERRED: 881 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `06021233`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Community 0
- Community 1
- Community 2
- Community 3
- Community 4
- Community 5
- Community 6
- Community 7
- Community 8
- Community 9
- Community 10
- Community 11
- Community 12
- Community 13
- Community 14
- Community 15
- Community 16
- Community 17
- Community 18
- Community 19
- Community 20

## God Nodes (most connected - your core abstractions)
1. `Wiki` - 86 edges
2. `env()` - 82 edges
3. `newWiki()` - 68 edges
4. `mustRun()` - 66 edges
5. `read()` - 52 edges
6. `write()` - 43 edges
7. `run()` - 39 edges
8. `git()` - 36 edges
9. `startCLI()` - 36 edges
10. `upstream()` - 28 edges

## Surprising Connections (you probably didn't know these)
- `main()` --calls--> `NewRoot()`  [EXTRACTED]
  main.go → internal/cli/root.go
- `TestSourcesEditPromptsForTheChange()` --calls--> `check()`  [INFERRED]
  internal/cli/pty_test.go → internal/connector/list.go
- `TestPullSwapsFoldersAndFiles()` --calls--> `check()`  [INFERRED]
  internal/cli/source_test.go → internal/connector/list.go
- `markDone()` --calls--> `commitLocked()`  [INFERRED]
  internal/cli/todo.go → internal/cli/commit.go
- `TestKeepAnswerSameTime()` --calls--> `testWiki()`  [INFERRED]
  internal/wiki/answer_test.go → internal/wiki/source_test.go

## Import Cycles
- 2-file cycle: `internal/cli/cli_test.go -> internal/cli/debug_test.go -> internal/cli/cli_test.go`
- 2-file cycle: `internal/cli/cli_test.go -> internal/cli/external_test.go -> internal/cli/cli_test.go`
- 2-file cycle: `internal/cli/cli_test.go -> internal/cli/main_test.go -> internal/cli/cli_test.go`
- 2-file cycle: `internal/cli/cli_test.go -> internal/cli/skill_test.go -> internal/cli/cli_test.go`
- 2-file cycle: `internal/cli/debug_test.go -> internal/cli/external_test.go -> internal/cli/debug_test.go`
- 2-file cycle: `internal/cli/debug_test.go -> internal/cli/main_test.go -> internal/cli/debug_test.go`
- 2-file cycle: `internal/cli/debug_test.go -> internal/cli/skill_test.go -> internal/cli/debug_test.go`
- 2-file cycle: `internal/cli/external_test.go -> internal/cli/main_test.go -> internal/cli/external_test.go`
- 2-file cycle: `internal/cli/external_test.go -> internal/cli/skill_test.go -> internal/cli/external_test.go`
- 2-file cycle: `internal/cli/main_test.go -> internal/cli/skill_test.go -> internal/cli/main_test.go`
- 2-file cycle: `internal/wiki/lint_test.go -> internal/wiki/source_test.go -> internal/wiki/lint_test.go`
- 3-file cycle: `internal/cli/cli_test.go -> internal/cli/debug_test.go -> internal/cli/external_test.go -> internal/cli/cli_test.go`
- 3-file cycle: `internal/cli/cli_test.go -> internal/cli/debug_test.go -> internal/cli/main_test.go -> internal/cli/cli_test.go`
- 3-file cycle: `internal/cli/cli_test.go -> internal/cli/debug_test.go -> internal/cli/skill_test.go -> internal/cli/cli_test.go`
- 3-file cycle: `internal/cli/cli_test.go -> internal/cli/external_test.go -> internal/cli/debug_test.go -> internal/cli/cli_test.go`
- 3-file cycle: `internal/cli/cli_test.go -> internal/cli/external_test.go -> internal/cli/main_test.go -> internal/cli/cli_test.go`
- 3-file cycle: `internal/cli/cli_test.go -> internal/cli/external_test.go -> internal/cli/skill_test.go -> internal/cli/cli_test.go`
- 3-file cycle: `internal/cli/cli_test.go -> internal/cli/main_test.go -> internal/cli/debug_test.go -> internal/cli/cli_test.go`
- 3-file cycle: `internal/cli/cli_test.go -> internal/cli/main_test.go -> internal/cli/external_test.go -> internal/cli/cli_test.go`
- 3-file cycle: `internal/cli/cli_test.go -> internal/cli/main_test.go -> internal/cli/skill_test.go -> internal/cli/cli_test.go`

## Communities (21 total, 3 thin omitted)

### Community 0 - "Community 0"
Cohesion: 0.09
Nodes (130): answers(), ledgerWiki(), TestAgentCommandSurvivesAConfigSave(), TestIngestRunMode(), TestQueryAndFile(), useAgent(), approvalEnv(), exists() (+122 more)

### Community 1 - "Community 1"
Cohesion: 0.16
Nodes (10): fixtureHit, failure, versionString(), TestVersionString(), TestSplitAtHeadings(), splitAtHeadings(), block, footDef (+2 more)

### Community 2 - "Community 2"
Cohesion: 0.05
Nodes (43): endReader, waiting, Approvable, Call, candidate, Command, Delivery, Description (+35 more)

### Community 3 - "Community 3"
Cohesion: 0.08
Nodes (37): checkout, clone, Git, gitRecord, textFile, isCheckout(), isLocal(), parseCheckout() (+29 more)

### Community 4 - "Community 4"
Cohesion: 0.13
Nodes (42): failures, agentCommand(), calledByAgent(), noteDelivered(), runSession(), abortSession(), closeSession(), commitCmd() (+34 more)

### Community 5 - "Community 5"
Cohesion: 0.14
Nodes (14): ingestDocument(), openIngest(), openState(), commitMessage(), nextPart(), rawCitation(), Resolve(), Init() (+6 more)

### Community 6 - "Community 6"
Cohesion: 0.14
Nodes (17): askString(), fileAnswer(), oneLine(), questionTitle(), addCmd(), freeTitle(), titleProblem(), pageContent() (+9 more)

### Community 7 - "Community 7"
Cohesion: 0.13
Nodes (18): pendingSource, agentDir(), agentDocument(), pullWithAgent(), runAgent(), commitLocked(), healthCheck(), lintDocument() (+10 more)

### Community 8 - "Community 8"
Cohesion: 0.14
Nodes (14): Connector, approve(), intervalFlag(), approvalHash(), applyPull(), ask(), ParseInterval(), regularFiles() (+6 more)

### Community 9 - "Community 9"
Cohesion: 0.16
Nodes (15): question, accessible(), ask(), askAccessible(), askMultiSelect(), askSelect(), askText(), input() (+7 more)

### Community 10 - "Community 10"
Cohesion: 0.16
Nodes (13): markDone(), pageChanges(), compareNames(), isPagePath(), pageName(), readFrontmatter(), linkTarget(), parse() (+5 more)

### Community 11 - "Community 11"
Cohesion: 0.11
Nodes (17): GH_TOKEN, jobs, release, name, on, push, permissions, contents (+9 more)

### Community 12 - "Community 12"
Cohesion: 0.34
Nodes (17): lint(), TestKnownUncitedClaims(), TestLintCitationCoverage(), TestLintReportsEachProblemWithFileAndLine(), get(), onlySource(), put(), TestARawFolderNameIsNotAPattern() (+9 more)

### Community 13 - "Community 13"
Cohesion: 0.14
Nodes (13): update-types, default-days, update-types, actions-minor-patch, gomod-minor-patch, interval, updates, cooldown (+5 more)

### Community 14 - "Community 14"
Cohesion: 0.14
Nodes (13): jobs, test, name, on, pull_request, push, branches, run (+5 more)

### Community 15 - "Community 15"
Cohesion: 0.27
Nodes (3): holder(), Lock, LockedError

### Community 16 - "Community 16"
Cohesion: 0.24
Nodes (9): GIT_AUTHOR_EMAIL, GIT_AUTHOR_NAME, GIT_COMMITTER_EMAIL, GIT_COMMITTER_NAME, GIT_CONFIG_GLOBAL, PATH, setup(), run.sh script (+1 more)

### Community 17 - "Community 17"
Cohesion: 0.36
Nodes (6): get(), handle(), main(), object, record, request

## Knowledge Gaps
- **8 isolated node(s):** `GIT_AUTHOR_EMAIL`, `GIT_AUTHOR_NAME`, `GIT_COMMITTER_EMAIL`, `GIT_COMMITTER_NAME`, `GIT_CONFIG_GLOBAL` (+3 more)
  These have ≤1 connection - possible missing edges. (Counts symbols only; 58 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **3 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Wiki` connect `Community 5` to `Community 1`, `Community 4`, `Community 6`, `Community 7`, `Community 8`, `Community 9`, `Community 10`, `Community 12`, `Community 15`?**
  _High betweenness centrality (0.090) - this node is a cross-community bridge._
- **Are the 58 inferred relationships involving `env()` (e.g. with `TestAgentCommandSurvivesAConfigSave()` and `TestIngestRunMode()`) actually correct?**
  _`env()` has 58 INFERRED edges - model-reasoned connections that need verification._
- **What connects `GIT_AUTHOR_EMAIL`, `GIT_AUTHOR_NAME`, `GIT_COMMITTER_EMAIL` to the rest of the system?**
  _8 weakly-connected nodes found - possible missing edges._
- **Should `Community 0` be split into smaller, more focused modules?**
  _Cohesion score 0.0860566448801743 - nodes in this community are weakly interconnected._
- **Why does `addCmd()` connect `Community 6` to `Community 1`, `Community 2`, `Community 3`, `Community 4`, `Community 5`, `Community 7`, `Community 8`, `Community 9`, `Community 12`?**
  _High betweenness centrality (0.017) - this node is a cross-community bridge._
- **Are the 51 inferred relationships involving `newWiki()` (e.g. with `ledgerWiki()` and `TestAgentCommandSurvivesAConfigSave()`) actually correct?**
  _`newWiki()` has 51 INFERRED edges - model-reasoned connections that need verification._
- **Should `Community 2` be split into smaller, more focused modules?**
  _Cohesion score 0.053554040895813046 - nodes in this community are weakly interconnected._