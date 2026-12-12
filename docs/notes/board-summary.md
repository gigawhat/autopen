# MVP Board Summary — closing review of the planning pass

Reviewer: `t_d831c1dd` (profile `reviewer`) · 2026-12-10 · board `autopen` · branch `feat/mvp`
Inputs reviewed: `docs/PLAN.md` (1525 l), `docs/PRD.md`, `AGENTS.md`, all 4 planning notes +
`docs/notes/board-manifest.md`, and **all 18 live MVP cards re-read** (kanban DB, read-only).

## (a) Task count

- **MVP execution cards: 18** — 14 implementation + 3 end-of-board gates + 1 terminal Phase F.
- Board `autopen` total: **25** tasks = 18 MVP cards + 7 planning-chain cards
  (done: t_7d662bfd, t_a138ea56, t_7de1cc12, t_52c1b823, t_d69e2106 · running: this review
  t_d831c1dd · todo root: t_73ba974f "Project Plan", which waits on all six children).
- Live MVP status at review time: **17 todo, 1 blocked** (`t_d0c97a3d`, see E2). No MVP card
  completed; nothing else dispatched — every other card is transitively gated on `t_d0c97a3d`.

## (b) Dependency graph (edge list, `child ← parents`; live board edges, all re-read)

Implementation (14):

```
t_d0c97a3d  Phase 0 — Scaffold Go module, lint config, CI skeleton (C0+C12)  platform-engineer  ← —
t_1ca626ae  Phase 1 — GitHub API spike on real GitHub (C1)                   backend            ← t_d0c97a3d
t_193590b8  Phase 2 — internal/config: 13-var env contract (C2)              backend            ← t_d0c97a3d
t_e96932ed  Phase 2 — internal/session: AES-GCM cookie, CSRF, state (C3)     backend            ← t_d0c97a3d
t_0b940e9d  Phase 2 — internal/policy: pure decision core (C5)               backend            ← t_d0c97a3d
t_5f503497  Phase 2 — internal/ratelimit: token buckets + HTTP (C7)          backend            ← t_d0c97a3d
t_49c76243  Phase 2 — internal/audit: Event schema + Emit (C6)               backend            ← t_d0c97a3d, t_0b940e9d
t_c6a98521  Phase 3 — internal/githubapp: all GitHub traffic (C4)            backend            ← t_1ca626ae, t_193590b8
t_05c7e95d  Phase 4 — internal/web: handlers + lifecycle + templates (C8)    frontend           ← t_193590b8, t_e96932ed, t_0b940e9d, t_49c76243, t_5f503497, t_c6a98521
t_ee582048  Phase 5a — cmd/autopen: wiring + graceful shutdown (C9)          platform-engineer  ← t_05c7e95d
t_5bc91903  Phase 5b — Dockerfile + k8s manifests (C10)                      platform-engineer  ← t_ee582048
t_02fe7404  Phase 6 — README + docs/runbook (C11)                            platform-engineer  ← t_193590b8, t_e96932ed, t_0b940e9d, t_49c76243, t_5f503497
t_cdee12ee  Phase 7a — full-stack integration suite + gated E2E (C13)        qa                 ← t_1ca626ae, t_05c7e95d, t_ee582048
t_b0d0ddce  Phase 7b — CI gated E2E job wiring (C12)                         qa                 ← t_cdee12ee
```

Gates + terminal (4) — the three gates and Phase F each list **all 14 implementation cards** as
parents (written as `[14 impl]` below; expanded lists verified verbatim on every card):

```
t_be2d97f3  Gate A — End-to-end QA verdict (A1–A11)      qa         ← [14 impl]
t_9f7d5e1b  Gate B — Code review verdict (B1–B9)         reviewer   ← [14 impl]
t_43a32fd4  Gate C — Security review verdict (C1–C12)    security   ← [14 impl]
t_da7b784b  Phase F — verify feat/mvp vs main, SINGLE PR platform-engineer ← [14 impl] + t_be2d97f3 + t_9f7d5e1b + t_43a32fd4
```

Programmatic checks: graph **acyclic** (DFS over all 25 nodes), **no dangling ids**, all edges go
forward in phase order; the only same-phase edges are the three sanctioned intra-phase splits
(audit←policy, 5b←5a, 7b←7a). Setup first: `t_d0c97a3d` is the unique parentless card.

## (c) Critical path

`t_d0c97a3d → t_1ca626ae → t_c6a98521 → t_05c7e95d → t_ee582048 → t_cdee12ee → t_b0d0ddce →
{t_be2d97f3 ∥ t_9f7d5e1b ∥ t_43a32fd4} → t_da7b784b` — 9 levels. Off-path slack: the four other
Phase 2 cards, Phase 5b, Phase 6. (Matches PLAN.md §Critical-path note and the manifest.)

## (d) Assumptions

**Planning-pass assumption register (carried by PLAN.md, IDs stable):**
- A-1..A-5 **BLOCKING**, none silently resolved: A-2 (App approval satisfies required reviews —
  product premise) and A-3/A-4/A-5 are spike-gated into Phase 1 (REQ-55); A-1 (OAuth web flow +
  `GITHUB_CLIENT_ID`/`SECRET`) is pinned as the config contract but **needs PRD-owner ack**.
- Owner acks still pending at review time: **A-1, A-2, A-11** (`INVALID_REQUEST` code) — carried
  into the PR body per Phase F.
- A-6..A-36 NON-BLOCKING defaults (each with rationale), A-37..A-52 pinned by the architecture —
  all adopted verbatim; the five pre-fan-out decisions (A-1, A-11, A-14, A-16, A-19) are pinned in
  PLAN and cards may not re-decide them.

**Assumptions made by THIS review:**
- R-1: "every board card" in checklist items 5–7 means the **18 MVP cards**; the 7 planning-chain
  cards are upstream bookkeeping, not implementation assignments (they do pass the spirit of the
  checks anyway — all have Goal/Acceptance/Verification).
- R-2: the literal verification `git diff main...feat/mvp --stat` was evaluated at two points:
  at planning-pass end (`40da798`) and now. See item 8.
- R-3: Phase 0's `doc.go`/`doc_test.go` are scaffold-integrity tooling, not application logic —
  ratified (D1) rather than reverted.
- R-4: the P3 edge narrowing (spike+config only) and P7a's lack of a 5b parent are correct
  readings of PLAN's dependency rule (githubapp imports only config + GitHub libs; C13 needs the
  binary, not the image), not omissions — PLAN wording for P3 was aligned by this review.
- R-5: `golangci-lint`/runner facts asserted by the P0 worker were taken from its recorded
  evidence (commands table in the card comment), not re-run here (this is a planning review).

**Recorded implementation deviations now ratified:** D1 (root `doc.go`/`doc_test.go` added —
P0 gate unsatisfiable on a zero-package tree), D2 (`feat/mvp` may be fast-forward-pushed to
`origin` for CI verification; still zero PRs). P0 also recorded `shurcooL/githubv4` has no
tagged release (pseudo-version used per A-36 — recorded, not a swap) and confirmed
`x/time v0.16.0` exposes `rate.Limiter.Tokens()` (A-38: no delta).

## (e) Checklist results

| # | Item | Verdict | Evidence |
|---|---|---|---|
| 1 | Scope | **PASS** | PLAN §MVP Scope: REQ-1..55 traced to PRD sections (§1.7 coverage table); OOS-1..25 + Scope-Guard cross-check ("no component, file, signature, route, dependency, or assumption implements any OOS item"); Key-Dependencies anti-scope list (no DB/OTel/webhook/Helm). All 55 REQ ids cited across the 18 cards (REQ-12/34/35 on `t_05c7e95d`, verified despite regex false-negative); 15/18 cards cite OOS guards, all 14 impl cards carry "no OOS items". No speculative features: metrics/probes/logout = REQ-42/44/45; Makefile optional per A-48; `test/`,`e2e/` dirs justified by A-45. |
| 2 | Ambiguities | **PASS** | All 5 BLOCKING (A-1..A-5) listed with recommended defaults + BLOCKING tags carried verbatim from the audit; routed to spike/acks, never hidden; planner pinned exactly the 5 decisions the audit assigned to it ("carried-forward declaration: changed no assumption"). Non-silent: the one real plan conflict (D2) was surfaced by the P0 worker on the card and is now explicitly ratified in PLAN rule 5. |
| 3 | Architecture | **PASS** | Contracts implementable without further design decisions: exact Go signatures per component, 13-var config table, `Code` enum incl. `INVALID_REQUEST`, A-19 audit schema + 3 byte-level JSON examples, verbatim message strings (A-52), HTTP/status/lifecycle tables, dependency rule with no-cycles assertion. File Ownership Map is per-file; parallel siblings own disjoint paths (P2 = five dirs; P4 vs P7a split by collision rule 3; `ci.yml` touched only sequentially P0→P7b). Fixed here: `doc.go`/`doc_test.go` ownership rows added (map was non-exhaustive after P0). |
| 4 | Dependencies | **PASS** (after 2 word-level fixes) | Acyclic (DFS), real ids only, no dangling; P0 unique root; edges forward-in-phase; intra-phase edges exactly the 3 sanctioned splits. P3 parents = spike+config matches PLAN's dependency rule; PLAN's "Phases 1 + 2" wording now aligned to the board (edit). Gate/F fan-in edges match spec (all 14 explicit, not transitive-leaves-only). |
| 5 | Card completeness | **PASS** (one documented allowance) | All 18: six labeled fields ✓ (incl. Branch `feat/mvp`), all 14 coding cards verbatim carry BOTH mandatory rules (comments-only-when-necessary; no completion with failing tests/lint/build — commands 2/4/5/7 green + 3 silent). Allowance: gate A/C + Phase F state the tests/lint rule in their applicable form ("no completion while any command is red"; F: full verification block green; C: commands green as precondition) but omit the *comments* clause — correct, since they write no code. No card-body edit tool exists; documented rather than churned. |
| 6 | Workflow | **PASS** | PR-permission scan over all 25 bodies: only `t_da7b784b` instructs opening a PR ("the ONE pull request", "only card permitted"); the other 17 MVP cards each state "NO individual pull requests — only the final Phase F card opens one". F blocked by 14 impl + Gate A + Gate B + Gate C ✓ (17 parents). Zero intermediate/draft PR cards anywhere. |
| 7 | Gates | **PASS** | `t_be2d97f3` A1–A11, `t_9f7d5e1b` B1–B9, `t_43a32fd4` C1–C12 — every item binary with named evidence and exact commands (command numbers 2/3/4/5/7/8/9, verbatim `git log … awk 'length($0)>72'` for B1, `go list -deps` for B3, ingress file for C12); verdict rules "PASS iff all pass", C1 secret-in-logs = automatic blocking FAIL; failing items route rework cards, gate never patches. Assignees qa/reviewer/security exist as profiles. |
| 8 | Boundary | **PASS in substance / FAIL in letter — escalated** | Planning-pass commits are docs-only, proven commit-by-commit: `00844c8`, `1918d60`, `a830b2a`, `a7f00fd`, `40da798` (all `docs/`+AGENTS). But at review time `git diff main...feat/mvp --stat` = 13 files incl. 8 scaffold files (`go.mod`, `doc.go`, `Makefile`, `.forgejo/…`, …): the dispatcher spawned parentless `t_d0c97a3d` at 21:00:12 (created `ready` 20:55), ~24 min **before this review started** (21:24), and it ff-merged `857c45d`+`eefc5c5`. That is execution-phase output, not planning-pass output; reverting it would destroy gate-conforming work. Kept, ratified (D1/D2), and escalated as process finding E1. No PR exists (local-only branch; `origin` never received the MVP work — see E2). |

## Fix-forward applied in this pass (commit `docs: plan/board review fixes`)

1. PLAN §Components C0 Files + §Phase 0 target files: added `doc.go`/`doc_test.go` (D1 ratification).
2. PLAN §File Ownership Map: `doc.go`, `doc_test.go` → C0 rows (map exhaustive again).
3. PLAN §Phase 3 entry-dependency wording aligned to the board edges (spike + config; C4 never imports policy).
4. PLAN §Git rule 5: single ratified exception — `feat/mvp` may be ff-pushed to origin for CI-green evidence; still no PRs, no other branches (D2 ratification).
5. PLAN §Git rule 6: recorded the `origin/main` gap (E3).

## Escalations (structural — for the orchestrator / human owner)

- **E1 (process):** the closing review was not a dependency of any implementation card, so the
  dispatcher promoted and ran Phase 0 during the planning pass hand-off window. For future passes:
  create implementation cards only after the closing review completes, or parent the first card on
  the review. Contained here: the board's fan-in still gates everything else behind the blocked P0.
- **E2 (human action, blocking the whole board):** `t_d0c97a3d` blocked on repo ACL —
  `bot-platform-engineer` has no access to private `gigawhat/autopen` (push denied).
  Unblock: grant the bot collaborator (write) access; the card then pushes `feat/mvp`, confirms a
  green Actions run (runner liveness already evidenced via `knaive/knaive` runs), and completes.
- **E3 (human action):** `origin/main` is at `2909725` and lacks the local `f4ab809 prd` commit;
  push `main` once alongside E2 so Phase F's `origin/main...feat/mvp` range matches plan intent.

## Verification block

- `git diff main...feat/mvp --stat` after this commit: 14 files — 6 docs + the 8 P0 scaffold files
  (item 8 nuance above; planning-pass commits remain docs-only).
- `git status --porcelain`: empty in `wt/t_d831c1dd` and the `feat/mvp` worktree after the ff-merge.
- All 18 cards re-read from `~/.hermes/kanban/boards/autopen/kanban.db` (read-only) against items
  1–7; edge list above matches `task_links` exactly; manifest (`40da798`) matches the live board.
- No PR opened; no application code written by this review (docs-only commits).
