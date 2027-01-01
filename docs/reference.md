# Reference

Operational details for running `lintdec` in local workflows and CI. See [README.md](../README.md) for quick start and [authentication.md](authentication.md) for provider setup.

## Models, confidence floors, and vetoes

`lintdec` supports two provider protocols:

- **Decision models (`systemone`)**: Specialized binary-decision endpoints such as Jev on OpenRouter or a local Clef server. They return a confidence score rather than a line-level explanation, so `lintdec` displays the rule summary and the start of the checked unit. High/med labels reflect confidence, not an independent severity judgment.
- **Chat models (`openai`)**: Standard OpenAI-compatible chat endpoints. Used for linting on confidence floors alone, and required by `lintdec doctor --fix`.

Each rule has a fixed severity (`error`, `warning`, or `info`) and a tuned confidence floor. On `systemone` runs, a rule's exception ("veto") is sent as a separate isolated request only after the primary rule triggers.

- Passing `--threshold` explicitly overrides per-rule floors while keeping vetoes active.
- Lowering `--threshold` below `0.50` can trigger additional veto requests.
- Passing `--severity warning` reports warnings and errors while hiding `info` findings.

## Providers and models

| Command | Effect |
| --- | --- |
| `lintdec provider` | Interactive provider picker; lists providers when stdin or stdout is not a terminal |
| `lintdec provider list` | List providers and saved models; `*` marks the active provider and model |
| `lintdec provider add [name]` | Add a provider with the setup wizard |
| `lintdec provider use <name> [model]` | Set the active provider, and the active model when given |
| `lintdec provider rm <name> [--force]` | Remove a provider; `--force` is required to remove the active provider |
| `lintdec provider test [name] [model]` | Test a provider connection; defaults to the active provider and model |
| `lintdec provider login [name]` | Browser sign-in for an OIDC provider; defaults to the active provider |
| `lintdec model` | Pick a saved model, or a model from the active provider when none is saved |
| `lintdec model <provider>` | Pick a model from that provider's catalog |
| `lintdec model list` | List saved models by provider |
| `lintdec model use <provider> <model>` | Set the active provider and model; `lintdec model use <model>` resolves the model on its unique provider, or on the active provider |
| `lintdec model add <provider> <model>...` | Save one or more models for a provider |
| `lintdec model rm <provider> <model>...` | Remove saved models from a provider |

`providers` and `models` are aliases for `provider` and `model`. `lint` is an alias for the default lint command, and `lintdec version` (or `-v`, `--version`) prints the build version.

## Environment variables

| Variable | Effect |
| --- | --- |
| `LINTDEC_PROVIDER` | Provider name for a run; flags override it |
| `LINTDEC_MODEL` | Model ID for a run; flags override it |
| `LINTDEC_BASE_URL` | API base URL for a run; `--base-url` overrides it |
| `LINTDEC_API_KEY` | API key for a run; `--api-key` overrides it |
| `LINTDEC_ACCESSIBLE` | Set to `1` for plain prompts instead of interactive forms |
| `LINTDEC_SENTRY_DSN` | Opt-in Sentry or GlitchTip DSN for crash reporting (falls back to `SENTRY_DSN`; disabled when unset) |
| `LINTDEC_SENTRY_ENVIRONMENT` | Sentry environment tag when crash reporting is enabled (default `cli`) |
| `OPENROUTER_OIDC_TOKEN_FILE` | Subject-token file for OpenRouter workload identity when no file is saved |
| `OPENROUTER_FEDERATION_POLICY_ID` | Federation policy ID for OpenRouter workload identity when no policy is saved |
| `XDG_CONFIG_HOME` | Config directory; the config file is `$XDG_CONFIG_HOME/lintdec/config.json` when set, otherwise `~/.config/lintdec/config.json` |

## Lint flags

- **Scope**: `--include` and `--exclude` take comma-separated globs. `--include` replaces the default supported-file set; `--exclude` replaces `exclude:` in `lintdec.yaml`. Explicitly named files bypass both filters.
- **Endpoint**: `--provider`, `--base-url`, `--protocol` (`openai` or `systemone`), `--model`, and `--api-key` override the saved provider for one run.
- **Run shape**: `--workers` sets parallel model calls (default `8`); `--temperature` sets sampling temperature.
- **Ledger**: `--ledger FILE` appends each finding as JSONL to `FILE` as it is decided.
- **Retry**: `--retry-errors` re-runs only the checks recorded in `.lintdec/errored.json` by a previous run, then removes that file.
- **Inspection**: `--dump-units` prints the split units, batches, and active rules, then exits without model calls.

## Output, budgets, and cost

- **Interactive vs. piped output**: Interactive runs show the top five findings and save the full report to a private temporary file when more exist. Findings write to `stdout`; progress and cost write to `stderr`. Set `LINTDEC_ACCESSIBLE=1` for plain prompts.
- **Request budgets (`--budget`)**: Caps total inference requests (including retries and veto follow-ups), not dollar spend. A budget-limited incomplete run exits `2`.
- **Auth and billing failures**: Fatal HTTP `401`, `402`, and `403` responses cancel remaining checks and exit `2`. Fix credentials or account balance and re-run to resume from the cache.
- **Partial failures and interrupts**: Individual check failures can occur even when the run exits `0` or `1`; inspect `stderr` for warnings. Pressing Ctrl-C flushes findings collected so far and exits `130`.
- **Cost reporting**: Displayed as provider-reported cost, a known subtotal, or `unknown`. OpenRouter may omit separate BYOK charges. Cached checks make no model calls.

## Diff mode (`--diff`)

`lintdec --diff <ref>` compares the working tree against the merge base with `<ref>`:

- Untracked files not ignored by Git are included.
- Whole touched units (functions, sections, paragraphs) are checked, so findings can land on unchanged lines within a modified unit.
- Deletions can select adjacent units.
- Deleted files and symlinks are skipped; an invalid or empty `<ref>` fails the run.

## File discovery and scope

- **Directory scans ignore `.gitignore`**: Use `--exclude` or `exclude:` in `lintdec.yaml` to skip paths. Explicitly named file arguments bypass include/exclude filters.
- **Supported files**: Only supported source languages, linter config files, and Markdown are scanned by default.
- **Size and worktree guards**: Files larger than 1 MiB and nested Git worktree directories are skipped automatically. Pass explicit file paths to lint inside a worktree.
- **Markdown**: YAML front matter and fenced code blocks are not checked as prose.
- **Cache**: Verdicts and reports cached under `~/.cache/lintdec/cache` may contain snippets of checked code or prose. Protect that directory, or pass `--no-cache` to bypass it.

## Test triage

`lintdec test-triage --coverage <path> [flags]` reads per-test coverage JSON and classifies overlapping, low-unique-coverage tests as `delete`, `merge`, or `keep`.

- **Input**: schema version 1 JSON with `root` and `tests[]`; each test carries `file`, `name`, `line`, and a `covered` map of covered lines and branches per file. `--root` overrides the report's `root`.
- **Candidate**: a test whose covered units overlap a peer by at least `--min-overlap` (default `0.90`) and add at most `--max-unique` unique units (default `0`). `--cross-file` matches peers across files; by default, peers share a file. `--diff <ref>` limits targets to tests touched since the merge base with `<ref>`.
- **Decision**: `delete` and `merge` verdicts below `--min-confidence` (default `0.65`) become `keep`, except verdicts that omit confidence. Output hides `keep` decisions unless `--all` is passed. `--out` accepts `text`, `jsonl`, or `json`.
- **Exit codes**: `0` for advisory completion, `2` for an error or incomplete run, and `130` when interrupted.

## `lintdec doctor` rules and `--fix` safety

- **Fixture handling**: Standalone linter configs under `docs/`, `examples/`, `example/`, `testdata/`, or `fixtures/` are ignored as fixtures unless that subtree declares its own stack manifest (`package.json`, `go.mod`, `pyproject.toml`, etc.) and contains source files for that stack.
- **Exclusions**: `lintdec doctor` honors both `--exclude` flags and `lintdec.yaml` excludes.
- **Output and `--fix` provider**: `--out` accepts `text` (default) or `json`. With `--fix`, `--provider`, `--base-url`, `--protocol`, `--model`, `--api-key`, and `--temperature` select the chat model for that run.
- **Pre-write validation (`--fix`)**: Uses a configured chat (`openai`-protocol) model to write or harden standalone linter/typechecker configs and diff-gated `.github/workflows/*.y*ml` files after validating syntax. It refuses to overwrite shared manifests (`pyproject.toml`, `tsconfig*.json`, and `lintdec.yaml`). Use `--dry-run` to preview changes without writing.
