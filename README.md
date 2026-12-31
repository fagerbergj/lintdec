# lintdec

`lintdec` uses an LLM to review code and Markdown for judgment calls that pattern matchers miss, alongside `lintdec doctor` for zero-LLM deterministic linter and CI audits.

Every rule cites a published primary source (`lintdec --list-rules`). Findings are suggestions to review before editing, not proof.

## What it checks

| Category | Example rules |
| --- | --- |
| **Tests** | `flakey-test`, `tautology-test`, `test-shared-state`, `test-over-mocked`, `test-ignored-no-reason` |
| **Code & comments** | `comment-contradicts-code`, `comment-tautology`, `comment-long`, `todo-no-owner`, `unbounded-retry`, `hand-rolled-stdlib` |
| **Linter hygiene** | `suppression-no-reason`, `lint-config-weakened` |
| **Markdown** | `md-packed-paragraph`, `md-prose-list`, `md-list-not-parallel`, `md-wordy-phrase`, `md-inanimate-actor`, `md-blames-reader`, `md-no-purpose`, `md-no-remediation`, plus ADR/RFC checks |

Default scans cover **Go, TypeScript, JavaScript, Python, Rust, Shell, Java, C/C++, C#, Kotlin, Swift**, common linter configs, and **Markdown**.

Seven rules are off by default: `comment-history`, `file-several-jobs`, `incomplete-assertion`, `md-two-names`, `name-mismatch`, `stub-body`, and `swallowed-error`. Enable one with `--rules <id>` or `- on: <id>` in `lintdec.yaml`; `lintdec --list-rules` marks each rule `on` or `off`.

## Example output

```text
  FINDINGS

  ERROR  auth_test.go:42  test-shared-state  (0.98 confidence)
        · test mutates shared external or global state
        │ os.Setenv("API_KEY", "test")

  WARNING  retry.go:19  unbounded-retry  (0.96 confidence)
        · retry loop lacks cap, backoff, or error classification
        │ for {
```

## Quick start

### 1. Build

Requires Go 1.27.3 or newer, cgo enabled, and a C compiler:

```sh
mkdir -p ~/.local/bin
go build -o ~/.local/bin/lintdec .
```

Ensure `~/.local/bin` is on your `PATH`.

### 2. Connect a model

```sh
lintdec provider add
```

Choose **OpenRouter** → **Quick setup** to sign in via browser and configure Jev, a fast decision model (`systemone` protocol). After the connection test succeeds, pick a model (press `/` to filter).

- **Re-select a model**: `lintdec model openrouter` (or `lintdec model` for saved models).
- **Other providers**: OpenAI uses standard `openai` chat models. Local/custom endpoints work with either `systemone` decision models or standard `openai` chat models.
- **Auth details**: See [docs/authentication.md](docs/authentication.md) for API keys, browser OIDC, workload identity, and credential removal.

### 3. Run

```sh
lintdec .                                     # lint the current project
lintdec --diff origin/main                    # lint only units touched since merge base
lintdec --rules flakey-test,md-prose-list .   # run specific rules
lintdec --out jsonl --quiet . > findings.jsonl
```

- Run `lintdec --list-rules` to inspect all rules, defaults, and citations, and `lintdec -h` for all flags.
- Suppress a specific finding by placing `//lintdec:ignore <rule-id>` (or `<!-- lintdec:ignore <rule-id> -->` in Markdown) within two lines above it. Pass `--no-ignore` to audit suppressions.

## Deterministic linter audit (`lintdec doctor`)

`lintdec doctor` runs locally with **zero model calls** to audit your repository's static linters, typecheckers, inline suppressions, and CI workflows:

```sh
lintdec doctor .
lintdec doctor --exclude 'vendor/**' .
lintdec doctor --fix --dry-run .   # preview LLM-generated fixes
lintdec doctor --fix .             # write hardened configs and diff-gated CI
```

| Stack | Audited tools |
| --- | --- |
| **TypeScript / JS** | ESLint, Oxlint, Biome, and `tsconfig` |
| **Go** | `golangci-lint` |
| **Python** | Ruff and Mypy/Pyright |
| **Shell** | `shellcheck` |
| **Repo-wide** | Inline suppression hygiene and GitHub Actions CI wiring |

With `--fix`, `lintdec doctor` uses a configured chat (`openai`-protocol) model to generate or harden standalone linter configs and diff-gated `.github/workflows/*.y*ml` files after pre-write validation. Shared manifests (`pyproject.toml`, `tsconfig*.json`, `lintdec.yaml`) are never overwritten. `lintdec doctor` exits `0` with no findings, `1` with findings, and `2` on error.

## Test triage (`lintdec test-triage`)

`lintdec test-triage` reads per-test coverage JSON (schema version 1) and reports overlapping tests that add little unique coverage. It classifies each candidate as `delete`, `merge`, or `keep` with a decision model. The report is advisory; it deletes nothing.

```sh
lintdec test-triage --coverage coverage.json
lintdec test-triage --coverage coverage.json --out jsonl --all
```

By default, output lists only `delete` and `merge` decisions. Pass `--all` to include `keep`. See [docs/reference.md](docs/reference.md#test-triage) for thresholds, the coverage format, and exit codes.

## Project policy (`lintdec.yaml`)

Commit a `lintdec.yaml` at the repository root (discovered from the linted paths' common ancestor):

```yaml
severity: warning
rules:
  - on: swallowed-error
  - off: md-prose-list
exclude:
  - '**/fixtures/**'
```

Supported keys are `severity`, `provider`, `model`, `rules`, `include`, and `exclude`. Under `rules`, `- on: <id>` enables a rule (including a default-off rule) and `- off: <id>` disables one; a bare `- <id>` entry also disables the rule.

Settings resolve in this order, highest priority first:

1. CLI flags
2. `LINTDEC_*` environment variables
3. Repository `lintdec.yaml`
4. User config (`~/.config/lintdec/config.json`)

Never store provider URLs or API keys in `lintdec.yaml`.

## CI and exit codes

```sh
lintdec --diff origin/main --budget 100 --severity warning --out jsonl --quiet > findings.jsonl
```

| Exit code | Meaning |
| --- | --- |
| `0` | No findings at the chosen severity |
| `1` | One or more findings reported |
| `2` | Error, fatal auth/billing failure, or budget-limited incomplete run |
| `130` | Interrupted (Ctrl-C flushes findings collected so far) |

See [docs/reference.md](docs/reference.md) for `--diff` semantics, `--budget` and retry limits, confidence floors and veto requests, cost reporting, file scope, and `.gitignore` behavior.

## Editor integration

The VS Code extension displays Markdown findings inline as squiggles and in the Problems panel. See [editors/vscode/README.md](editors/vscode/README.md) to install and configure it.

## Privacy and caching

- **Remote providers**: OpenRouter and OpenAI receive the code and prose units being checked; use a local endpoint if your data policy requires it.
- **Credentials**: New API keys and OIDC tokens are stored in the OS keychain (plaintext keys in older config files are not auto-migrated).
- **Local cache**: Verdicts and reports cached under `~/.cache/lintdec/cache` can contain checked snippets; protect that directory or pass `--no-cache`.

## Adding rules

See [.agents/skills/lintdec-rule-authoring/SKILL.md](.agents/skills/lintdec-rule-authoring/SKILL.md) for rule admission gates, pre-filter and veto authoring, blind recall labs, and multi-repo promotion.
