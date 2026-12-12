# MVP Board Manifest — Hermes Kanban cards materialized from `docs/PLAN.md`

Created 2026-12-10 by planning task `t_d69e2106` (planner). One row per card.
Parents = real board dependency edges (`parents=[...]` at creation), all verified by
re-reading each card via `kanban_show`. Board: `autopen`. Every card carries the six
labeled fields: **Component & REQs / Goal & Scope / Branch (`feat/mvp`) / Dependencies /
Acceptance Criteria / Verification**, plus the two mandatory coding standards.

## Cards

| Card ID | Title | Assignee | Parents |
|---|---|---|---|
| t_d0c97a3d | Phase 0 — Scaffold Go module, lint config, CI skeleton (C0 + C12 skeleton) | platform-engineer | — |
| t_1ca626ae | Phase 1 — GitHub API spike on real GitHub (C1) | backend | t_d0c97a3d |
| t_193590b8 | Phase 2 — internal/config: 13-var env contract (C2) | backend | t_d0c97a3d |
| t_e96932ed | Phase 2 — internal/session: AES-GCM cookie, CSRF, OAuth state (C3) | backend | t_d0c97a3d |
| t_0b940e9d | Phase 2 — internal/policy: pure decision core (C5) | backend | t_d0c97a3d |
| t_5f503497 | Phase 2 — internal/ratelimit: token buckets + HTTP limiter (C7) | backend | t_d0c97a3d |
| t_49c76243 | Phase 2 — internal/audit: Event schema + Emit (C6) | backend | t_d0c97a3d, t_0b940e9d |
| t_c6a98521 | Phase 3 — internal/githubapp: all GitHub traffic (C4) | backend | t_1ca626ae, t_193590b8 |
| t_05c7e95d | Phase 4 — internal/web: HTTP handlers + lifecycle + templates (C8) | frontend | t_193590b8, t_e96932ed, t_0b940e9d, t_49c76243, t_5f503497, t_c6a98521 |
| t_ee582048 | Phase 5a — cmd/autopen: wiring + graceful shutdown (C9) | platform-engineer | t_05c7e95d |
| t_5bc91903 | Phase 5b — Dockerfile + k8s manifests (C10) | platform-engineer | t_ee582048 |
| t_02fe7404 | Phase 6 — README + docs/runbook (C11) | platform-engineer | t_193590b8, t_e96932ed, t_0b940e9d, t_49c76243, t_5f503497 |
| t_cdee12ee | Phase 7a — full-stack integration suite + gated E2E (C13) | qa | t_1ca626ae, t_05c7e95d, t_ee582048 |
| t_b0d0ddce | Phase 7b — CI gated E2E job wiring (C12) | qa | t_cdee12ee |
| t_be2d97f3 | Gate A — End-to-end QA verdict (A1–A11) | qa | ALL 14 implementation cards (t_d0c97a3d, t_1ca626ae, t_193590b8, t_e96932ed, t_0b940e9d, t_49c76243, t_5f503497, t_c6a98521, t_05c7e95d, t_ee582048, t_5bc91903, t_02fe7404, t_cdee12ee, t_b0d0ddce) |
| t_9f7d5e1b | Gate B — Code review verdict (B1–B9) | reviewer | ALL 14 implementation cards (same list) |
| t_43a32fd4 | Gate C — Security review verdict (C1–C12) | security | ALL 14 implementation cards (same list) |
| t_da7b784b | Phase F — verify feat/mvp vs main and open the SINGLE PR | platform-engineer | ALL 14 implementation cards + t_be2d97f3 + t_9f7d5e1b + t_43a32fd4 |

## Phase / component coverage

Phase 0 → t_d0c97a3d (C0 + C12 skeleton) · Phase 1 → t_1ca626ae (C1) · Phase 2 →
t_193590b8 (C2), t_e96932ed (C3), t_0b940e9d (C5), t_49c76243 (C6), t_5f503497 (C7) ·
Phase 3 → t_c6a98521 (C4) · Phase 4 → t_05c7e95d (C8) · Phase 5 → t_ee582048 (C9) +
t_5bc91903 (C10) · Phase 6 → t_02fe7404 (C11) · Phase 7 → t_cdee12ee (C13) +
t_b0d0ddce (C12 E2E job) · Gates A/B/C → t_be2d97f3 / t_9f7d5e1b / t_43a32fd4 ·
Phase F → t_da7b784b. All components C0–C13 owned by exactly one card (C12 split
Phase-0/Phase-7b, sequentially on the same file, never parallel). All 55 REQs map to
phases per PLAN.md §Requirement → phase coverage; each card cites its REQ IDs.

## Critical path

t_d0c97a3d → t_1ca626ae → t_c6a98521 → t_05c7e95d → t_ee582048 → t_cdee12ee →
t_b0d0ddce → gates (t_be2d97f3, t_9f7d5e1b, t_43a32fd4) → t_da7b784b.
Off-path slack: the four other Phase 2 cards, Phase 6 (t_02fe7404), Phase 5b
(t_5bc91903). Matches PLAN.md §Critical-path note.

## Edge interpretations (deliberate, PLAN.md-grounded)

1. **P3 parents = spike + config only** (`t_1ca626ae`, `t_193590b8`), not all of Phase 2:
   the dependency rule (PLAN.md §Architecture) says `githubapp` imports `config` + the
   two GitHub libs only; PLAN.md's own critical-path claim (P0→P1→P3→P4 with Phase 2 as
   slack) holds only with these edges. Rationale recorded on the card.
2. **Audit chained after policy** (`t_49c76243` ← `t_0b940e9d`): `audit` imports `policy`
   for `Code` — the one sanctioned Phase 2-internal edge; the other four P2 cards stay
   parallel (disjoint dirs, no cross-imports).
3. **Phase 6 parents = all of Phase 2**: PLAN.md gate P6 header "Depends P2 (runbook
   content needs the pinned contracts)"; still fully parallel with Phases 3–5.
4. **Phase 5 split** C9 → C10 (disjoint files, same profile): `docker build` (command 10)
   compiles `./cmd/autopen`, so C10 is a child of C9. **Phase 7 split** C13 → C12-E2E:
   the CI job runs `./e2e/`, which must exist first; both under `qa` per PLAN.md owner.
5. Gates/F list all 14 implementation cards as parents explicitly (task spec: "blocked
   by all implementation cards"), not just transitive leaves.

## File-ownership & workflow guarantees

- Parallel siblings never share a file (checked against PLAN.md §File Ownership Map:
  P2 = five disjoint package dirs; P1 = spike note + fixtures; P6 = README + runbook;
  P4 vs P7a = `internal/web` split by collision rule 3; C12 file touched by t_d0c97a3d
  and t_b0d0ddce only, sequentially).
- Branch `feat/mvp` on every card; per-card `wt/<task-id>` + rebase + `merge --ff-only`
  integration; `main` frozen; NO intermediate PRs anywhere.
- Exactly one card opens a PR: **t_da7b784b** (Phase F). Every other card states PRs are
  forbidden for it.
- Gate cards carry no implementation work; failing items route rework cards to owning
  profiles (Gate B4 rule).

## SOURCES

- `/Users/jkeife/go/src/forgejo.tailf3731.ts.net/gigawhat/autopen/docs/PLAN.md`
  (`feat/mvp` @ a7f00fd) — authoritative phases, gates P0–P7, Gate A/B/C checklists,
  command set, File Ownership Map, §Git & Single-PR Workflow.
- Hermes Kanban board `autopen` (`~/.hermes/kanban.db`) — live card state; all 18 rows
  and every parent edge re-read via `kanban_show` after creation (2026-12-10).
- Task `t_d69e2106` — this materialization pass (cards + manifest only; no application
  code written).
