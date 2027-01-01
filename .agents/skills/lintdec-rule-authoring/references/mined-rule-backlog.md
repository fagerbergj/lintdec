# Mined Candidate Rules Backlog

Candidate rules mined from published software-maintainability, testability, static-analysis, meta-linting, AI-slop, database-modeling, and repository-health primary sources (Google SWE Book Ch. 11 & Ch. 20, TestSmells & TSR Catalog, OpenSSF Scorecard, Google Tricorder, `eslint-comments` / Hu et al. FSE 2025, Stoica et al. SOSP 2024, Go `modernize`, Ruff `FURB`, Refactoring.Guru, Martin Fowler, Diátaxis, Database Deslop), filtered through the 5 admission gates against `lintdec`'s current **40 rules (33 default-on)**.

---

## Shipped Rules

| Rule | Status | Kind | Source |
|---|---|---|---|
| `test-shared-state` | Default-on (`error`) | `TestFunction` | Google SWE Book Ch. 11 (`https://abseil.io/resources/swe-book/html/ch11.html`) |
| `suppression-no-reason` | Default-on (`warning`) | `Directive` | `eslint-comments/require-description` (`https://eslint-community.github.io/eslint-plugin-eslint-comments/rules/require-description.html`) & Hu et al., FSE 2025 (`https://doi.org/10.1145/3715729`) |
| `test-ignored-no-reason` | Default-on (`warning`) | `TestFunction` | TestSmells (`https://testsmells.org/pages/testsmells.html`) & TSR Catalog (`https://tsr-catalog.readthedocs.io/en/latest/smells/ignored-test.html`) |
| `test-over-mocked` | Default-on (`warning`) | `TestFunction` | Google SWE Book Ch. 11 (`https://abseil.io/resources/swe-book/html/ch11.html`) |
| `md-no-remediation` | Default-on (`warning`) | `Section` | Google Tricorder (`https://research.google/pubs/tricorder-building-a-program-analysis-ecosystem/`) & OpenSSF Scorecard (`https://github.com/ossf/scorecard/blob/main/docs/checks.md`) |
| `lint-config-weakened` | Default-on (`warning`) | `LintConfig` | Google SWE Book Ch. 20 (`https://abseil.io/resources/swe-book/html/ch20.html`) & ESLint Rules/Ignore (`https://eslint.org/docs/latest/use/configure/rules`) |
| `hand-rolled-stdlib` | Default-on (`warning`) | `Function` | Go `modernize` (`https://pkg.go.dev/golang.org/x/tools/go/analysis/passes/modernize`) & Ruff `FURB` (`https://docs.astral.sh/ruff/rules/`) |
| `unbounded-retry` | Default-on (`error`) | `Function`, `Script` | Stoica et al., SOSP 2024 (`https://jonathanmace.github.io/papers/stoica2024retry.pdf`) |
| `db-n-plus-one` | Default-on (`warning`) | `Function` | Database Deslop #33 (`https://dbdeslop.com/#rule-33`) |
| `tx-side-effect` | Default-on (`error`) | `Function` | Database Deslop #27 (`https://dbdeslop.com/#rule-27`) |
| `tx-outer-handle` | Default-on (`error`) | `Function` | Database Deslop #21 (`https://dbdeslop.com/#rule-21`) |
| `tx-check-then-act` | Default-on (`error`) | `Function` | Database Deslop #22 (`https://dbdeslop.com/#rule-22`) |
| `sql-duplicate-fact` | Default-on (`warning`) | `SQLTable` | Database Deslop #2 (`https://dbdeslop.com/#rule-2`) |
| `sql-unconstrained-polymorphic` | Default-on (`warning`) | `SQLTable` | Database Deslop #4 (`https://dbdeslop.com/#rule-4`) |
| `sql-dangerous-cascade` | Default-on (`error`) | `SQLTable` | Database Deslop #5 (`https://dbdeslop.com/#rule-5`) |

---

## Tier B — Remaining Candidates (Needs Scope Validation)

| Candidate | Kind | Source | Why Tier B |
|---|---|---|---|
| `md-undocumented-env` | `Document` / `Section` | Twelve-Factor / Dev Containers (`https://containers.dev/`) | Pre-filter on `ENV_VAR=` / `$ENV_VAR` + setup heading; risk of false positives on snippets that intentionally point to `.env.example`. |
| `md-missing-verification` | `Section` | Diátaxis How-to (`https://diataxis.fr/how-to-guides/`) | Pre-filter on setup/install headings with fenced shell blocks; borderline actionability on short 1-command install sections. |
| `error-context-lost` | `Function`, `Script` | Go Code Review Comments (`https://go.dev/wiki/CodeReviewComments#handle-errors`) | Overlaps partially with `swallowed-error` (which already covers rethrows dropping cause); bare `"failed"` messages may be noisy without floor tuning. |

---

## Explicitly Rejected Signals (Do NOT Add to `lintdec`)

Documented here so future rule-mining passes do not re-propose them:

| Research Signal | Why Rejected for `lintdec` | Where It Belongs |
|---|---|---|
| `flag-argument` — boolean parameters (Martin Fowler: `https://martinfowler.com/bliki/FlagArgument.html`, Refactoring.Guru: `https://refactoring.guru/smells/primitive-obsession`) | Passed synthetic lab (2/2, 0/2) but produced 66 false positives across 4 repos on normal single-boolean domain parameters (`isSoft`, `isSplitHand`, `dealerHitsSoft17`, `allowPort`, `reveal`); dropped before merge (`tuning-fps.md`). | API design review (or excluded) |
| `thin-wrapper` — short pass-through functions (Go fix `newexpr`: `https://go.dev/blog/gofix`, AI-slop catalogues: `https://scanaislop.com/patterns/`) | Failed both cost (`2,279` decisions across 4 repos) and precision (false positive at `0.955` on an `io.Closer` interface method in synthetic lab; `tuning-fps.md`). | `go fix modernize` (`newexpr`) / code review |
| `data-clump` — repeated parameters on `Interface` (Refactoring.Guru: `https://refactoring.guru/smells/data-clumps`) | Passed synthetic lab (1/1 `0.980`, 0/1 quiet) but hit 0/2 real precision in 4-repo dogfood on a 2-param keyring store and an already-bundled object store port (`tuning-fps.md`). | API design review |
| Deterministic meta-linting & AST modernizers: unused suppressions (`https://eslint.org/docs/latest/use/suppressions`), unpruned baselines, dead ignore globs (`https://eslint.org/docs/latest/use/configure/ignore`), deprecated rules (`https://docs.astral.sh/ruff/rules/`), 1-line stdlib modernizers (`go fix modernize`, Ruff `UP`/`FURB`, `eslint-plugin-unicorn`, Clippy `manual_*`, ShellCheck `SC2012`/`SC2181`), ban-lists (`no-restricted-imports`, `TID251`, Clippy `disallowed-*`) | 100% deterministic AST/config checks with auto-fixes in native linters. | ESLint, Ruff, `go fix`, Clippy, ShellCheck, `sloplint` |
| Unused vars/params/exports/files, unreachable code, empty functions, self-compare/assign (`tsc`, ESLint, `knip`: `https://knip.dev/`) | 100% deterministic AST/type/graph facts. | `tsc`, `eslint`, `knip`, `go vet` |
| Cyclomatic/cognitive complexity, duplication (`jscpd`: `https://github.com/kucherenko/jscpd`), import cycles & layers (`ArchUnit`: `https://www.archunit.org/userguide/html/000_Index.html`) | Deterministic/metric-based; `complex-method` was already removed (`tuning-fps.md:91`). | `sloplint`, `jscpd`, `madge`, `dependency-cruiser`, `ArchUnit` |
| Hardcoded ambient I/O / wall-clock / RNG in domain code (ESLint `no-restricted-imports`: `https://eslint.org/docs/latest/rules/no-restricted-imports`) | Without a declared domain-vs-adapter path map, single-function LLM checks false-positive on every CLI/entrypoint. | `no-restricted-imports`, `no-restricted-globals`, `ArchUnit` |
| Stale feature flags / deprecation age / TODO age (Uber Piranha: `https://github.com/uber/piranha`) | Requires git blame / wall clock / rollout metadata; `comment-stale` had 0/17 precision (`tuning-fps.md:92`). | Repo scorecard / Piranha / blame script |
| Coverage %, mutation score (`https://arxiv.org/abs/2102.11378`), flaky retry rate, PR size, bus factor (`https://homepages.dcc.ufmg.br/~mtov/pub/2019-sqj.pdf`), churn bursts, OSV CVEs (`https://google.github.io/osv.dev/api/`), branch protection | Runtime, git-history, or Git-host API signals; several are also gameable proxies (Google SWE Book Ch. 11: coverage targets become ceilings). | Repo scorecard / CI gates / `osv-scanner` |
| Magic numbers (`https://eslint.org/docs/latest/rules/no-magic-numbers`), short identifier names, comment-to-code ratio | High documented false-positive rates or gameable text ratios. | Language linter with allowlists (or excluded) |
| Database Deslop deterministic SQL/code checks: #3 (`CHECK`/nullable `UNIQUE`), #8 (missing PK, numbered columns), #10 (dialect types/naming), #12–#13 (Postgres lock/rewrite/concurrent-index DDL), #17 (discarded `.where()` / `strictUndefinedChecks`), #18 (tainted raw SQL), #20 (RLS `FORCE` / `security_invoker` / `SECURITY DEFINER`), #28 (`rejectUnauthorized: false`, missing `finally`), #29 (`NOT IN` / `BETWEEN`), #30 (`WHERE fn(col)` / `LIKE` escaping), #31 (missing `LIMIT` / `OFFSET`), #32 (unindexed FK columns) (`https://dbdeslop.com/`) | 100% deterministic SQL AST, schema-graph, or taint checks already handled by dedicated static analyzers. | Squawk, `sqlfluff`, Semgrep/CodeQL, ESLint, `sloplint` |
| Database Deslop cross-file / runtime-config rules: #1 (TS vs SQL invariants), #6 (soft-delete query leaks), #7 (driver decoding vs DB column type), #9 (ORM hooks vs DB primitives), #11 (ORM vs custom SQL migrations), #14 (deploy/`db push` workflow), #15 (dev/CI DB engine parity), #16 (authz & tenant resolution), #19 (composite tenant FKs), #23 (domain quotas), #24 (backing `UNIQUE` index for upserts), #26 (queue claim/lease fencing across workers) (`https://dbdeslop.com/`) | Fail Gate 2 (Local Visibility): require cross-file schema + handler correlation, deployment/CI config, or multi-handler architecture beyond a single unit. | PR/architecture review, Database Deslop audit skill, CI checks |
| Database Deslop #25 (retry safety & commit-drop idempotency) (`https://dbdeslop.com/#rule-25`) | Fails Gate 5 (partial overlap with `unbounded-retry` for attempt caps, backoff, and error classification) and Gate 2 (commit-drop idempotency keys require schema + caller correlation). | `unbounded-retry` + code/schema review |
