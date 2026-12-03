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

## `lintdec doctor` rules and `--fix` safety

- **Fixture handling**: Standalone linter configs under `docs/`, `examples/`, `example/`, `testdata/`, or `fixtures/` are ignored as fixtures unless that subtree declares its own stack manifest (`package.json`, `go.mod`, `pyproject.toml`, etc.) and contains source files for that stack.
- **Exclusions**: `lintdec doctor` honors both `--exclude` flags and `lintdec.yaml` excludes.
- **Pre-write validation (`--fix`)**: Uses a configured chat (`openai`-protocol) model to write or harden standalone linter/typechecker configs and diff-gated `.github/workflows/*.y*ml` files after validating syntax. It refuses to overwrite shared manifests (`pyproject.toml`, `tsconfig*.json`, and `lintdec.yaml`). Use `--dry-run` to preview changes without writing.
