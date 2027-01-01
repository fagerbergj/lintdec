package main

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
)

// Rule is one decision the model makes per unit. Scope "local" rules may run
// on chunks of an oversized unit; "whole" rules get a line-numbered digest.
type Rule struct {
	ID      string
	Summary string
	Kinds   []string
	Scope   string // "local" | "whole" | "question" (an exception asked as written)
	Rubric  string
	Source  string // source, quote or gloss, URL: the published rule this one enforces; doc rules prefix a catalogue id
}

// allRulesVersion hashes the full catalogue for batched chat prompts;
// ruleVersions hashes one rule + its veto for single-rule systemone calls.
var (
	allRulesVersion string
	ruleVersions    map[string]string
)

func init() {
	all := sha256.New()
	all.Write([]byte(systemPrompt))
	ruleVersions = make(map[string]string, len(rules))
	for _, r := range rules {
		entry := r.ID + "\x00" + r.Summary + "\x00" + r.Rubric + "\x00" + r.Scope + "\x00" + ruleVetoes[r.ID]
		all.Write([]byte(entry))
		one := sha256.New()
		one.Write([]byte(systemPrompt + "\x00" + entry))
		ruleVersions[r.ID] = hex.EncodeToString(one.Sum(nil))
	}
	allRulesVersion = hex.EncodeToString(all.Sum(nil))
}

func ruleVersion(id string) string {
	if v, ok := ruleVersions[id]; ok {
		return v
	}
	h := sha256.New()
	h.Write([]byte(systemPrompt + "\x00" + id))
	return hex.EncodeToString(h.Sum(nil))
}

var rules = []Rule{
	// xunitpatterns.com answers nothing on 443 (TLS refused direct and via proxy), so
	// this stays http; the guard tests "://" for exactly this citation.
	{"flakey-test", "test relies on timing or scheduling", []string{"TestFunction"}, "local",
		"The test can pass or fail depending on machine speed or scheduling: time.Sleep used to settle state, polling loops against real deadlines, comparisons involving time.Now() or elapsed durations, map or set iteration order assumed stable, or goroutines assumed to have finished.",
		"Gerard Meszaros, xUnit Test Patterns (Erratic Test): \"One or more tests are behaving erratically; sometimes they pass and sometimes they fail.\" http://xunitpatterns.com/Erratic%20Test.html"},
	{"tautology-test", "test that cannot fail", []string{"TestFunction"}, "whole",
		"The test cannot distinguish a correct implementation from a broken one: it only checks that nothing panics, asserts only on literal values it constructed without passing them through production code, asserts a property that holds regardless of the code under test, or every assertion is true by construction. A test that creates a local collection, object, or fixture, passes it to a production function or helper, and asserts on the resulting return value or state mutation is not a tautology.",
		"Google Engineering Practices, Code Review (Tests): \"Will the tests actually fail when the code is broken?\" https://google.github.io/eng-practices/review/reviewer/looking-for.html#tests"},
	{"incomplete-assertion", "important result goes unasserted", []string{"TestFunction"}, "whole",
		"An important part of the result is not asserted: a (value, error) return where only one is checked, a struct where only some fields are compared after the operation, or an error case asserted without asserting the behavior the test name promises.",
		"Google Engineering Practices, Code Review (Tests): \"Does each test make simple and useful assertions?\" https://google.github.io/eng-practices/review/reviewer/looking-for.html#tests"},
	{"test-ignored-no-reason", "skipped test without ticket or guard", []string{"TestFunction"}, "whole",
		"The test is unconditionally skipped or disabled without naming a tracking ticket, owner, or concrete re-enable condition, leaving dead test coverage behind.",
		"TSR Test Smell Catalog, Ignored Test: skipped or disabled tests rot permanently when left untracked https://tsr-catalog.readthedocs.io/en/latest/smells/ignored-test.html"},
	{"test-over-mocked", "test mocks away the behavior it claims to verify", []string{"TestFunction"}, "whole",
		"The test mocks out the production logic it claims to test, or asserts only internal mock call choreography instead of exercising real behavior and asserting observable outputs or state.",
		"Google SWE Book, Ch. 11 Testing Overview: test via public APIs and verify state rather than brittle mock interactions https://abseil.io/resources/swe-book/html/ch11.html"},
	{"test-shared-state", "test mutates shared external or global state", []string{"TestFunction"}, "whole",
		"The test writes to a fixed shared filesystem path, binds a fixed port, or mutates shared global or environment state without isolating or restoring it, allowing sibling or parallel tests to interfere. Passing a loopback URL string to a pure parser without binding a port, or restoring mutations in a teardown hook (such as afterEach, defer, or monkeypatch), is not a finding.",
		"Google SWE Book, Ch. 11 Testing Overview: \"Tests should assume as little as possible about the outside environment\" https://abseil.io/resources/swe-book/html/ch11.html"},
	{"suppression-no-reason", "linter or type suppression without rationale", []string{"Directive"}, "whole",
		"The linter, compiler, or type-checker suppression disables a check without stating a concrete technical reason why the suppressed code is safe or intentional. A suppression inside a test error-expectation block (such as pytest.raises or toThrow) where the test intentionally triggers a type or expression check to assert that it raises is not a finding.",
		"eslint-comments/require-description & Hu et al., FSE 2025 (DOI 10.1145/3715729): unexplained suppressions accumulate obsolete bypasses and mask real defects https://eslint-community.github.io/eslint-plugin-eslint-comments/rules/require-description.html"},
	{"comment-long", "comment longer than it earns", []string{"Comment"}, "whole",
		"The comment runs into a multi-paragraph essay, or turns a short note into a long passage, where a decision record, a doc link, or nothing would do.",
		"Google C++ Style Guide, Function Comments: \"However, do not be unnecessarily verbose or state the completely obvious.\" https://google.github.io/styleguide/cppguide.html#Function_Comments"},
	{"comment-tautology", "comment restates the code", []string{"Comment"}, "whole",
		"The comment merely repeats what the adjacent declaration's name or code already states directly, adding no reason, constraint, or non-obvious behavior. If any clause states a mechanism, constraint, or behavior the name and code do not state directly, it is not tautological.",
		"Google Testing Blog, To Comment or Not to Comment? (2017): \"avoid comments that just repeat what the code does. These are just noise\" https://testing.googleblog.com/2017/07/code-health-to-comment-or-not-to-comment.html"},
	{"comment-contradicts-code", "comment contradicts the code it describes", []string{"Comment"}, "whole",
		"A specific, directly verifiable claim in the comment (such as an identifier, value, error-handling behavior, order of steps, or return/error outcome) is directly contradicted by code visibly shown in TARGET or CONTEXT (for example claiming errors are ignored when an unguarded call throws, or claiming foreground execution when a command runs in the background with &). Code not shown in TARGET or CONTEXT is never evidence: do not flag comments that reference adjacent or embedded types, sibling files, or general module/schema invariants (even when legacy compatibility fields exist).",
		"Wen, Nagy, Bavota & Lanza, Code-Comment Inconsistencies (ICPC 2019): comments out of step with the code they describe are a widespread, measured failure mode https://doi.org/10.1109/ICPC.2019.00019"},
	{"comment-history", "comment narrates history instead of current behavior", []string{"Comment"}, "whole",
		"The comment describes past versions or changes (what the code used to do, what was changed or fixed, or which bug led here) rather than what the code does now or the constraint that binds it.",
		"Kevlin Henney, Comment Only What the Code Cannot Say (ACCU Overload 157): \"Version-related comments and commented-out code try to address questions of versioning and history. These questions have already been answered (far more effectively) by version control tools.\" https://accu.org/journals/overload/28/157/henney_2796/"},
	{"comment-hedge", "uncertainty left as a comment", []string{"Comment"}, "whole",
		"The comment hedges about the code's correctness or behavior, leaving an open question in the source instead of resolving it or tracking it.",
		"Google C++ Style Guide, TODO Comments: deferred work must name \"a very specific date\" or \"a very specific event\", so an open question is tracked rather than left as doubt https://google.github.io/styleguide/cppguide.html#TODO_Comments"},
	{"todo-no-owner", "TODO without an owner or ticket", []string{"Comment"}, "whole",
		"A TODO, FIXME, HACK, or XXX with no owner name, ticket reference (such as #123 or PROJ-123), or date, so nobody can tell who acts on it or whether it is still live.",
		"Google C++ Style Guide, TODO Comments: \"Use TODO comments for code that is temporary, a short-term solution, or good-enough but not perfect\" with a reference to a bug or owner https://google.github.io/styleguide/cppguide.html#TODO_Comments"},
	{"iface-leaky", "interface leaks its implementation", []string{"Interface"}, "whole",
		"The interface exposes implementation internals that callers should not see: storage, ORM, transport, or framework types on an abstraction boundary, methods that only make sense inside one implementation, or concrete runtime handles (such as timers, raw sockets, DB pools, or private caches). Plain TypeScript data, state, options, props, or UI-hook contract interfaces that do not expose internal runtime handles are not findings.",
		"David L. Parnas, On the Criteria To Be Used in Decomposing Systems into Modules (CACM 1972): split modules on the design decisions likely to change; \"Each module is then designed to hide such a decision from the others.\" https://doi.org/10.1145/361598.361623"},
	{"file-several-jobs", "file doing more than one job", []string{"File"}, "whole",
		"The declaration list shows two or more groups of declarations whose names serve unrelated purposes, each of which would stand alone as its own file. Size alone is not a finding.",
		"Google Engineering Practices, Code Review (Design): \"Do the interactions of various pieces of code in the CL make sense?\" https://google.github.io/eng-practices/review/reviewer/looking-for.html#design"},
	{"name-mismatch", "name promises the opposite of the behavior", []string{"Function"}, "whole",
		"The name contradicts what the body actually does: a predicate name (is/has/contains) returning a non-boolean, a count returning a collection, a getter with a visible side effect, a parser or normalizer that mutates its input, a validation function that returns data instead of an error. Flag only when the name promises the opposite of the behavior; an imprecise or vague name that is not contradicted is not a finding.",
		"Google Engineering Practices, Code Review (Naming): \"A good name is long enough to fully communicate what the item is or does, without being so long that it becomes hard to read.\" https://google.github.io/eng-practices/review/reviewer/looking-for.html#naming"},
	{"swallowed-error", "catch drops an error the caller needs", []string{"Function", "Script"}, "whole",
		"A failure is handled in a way that loses what the caller needs: a recoverable error logged without the context needed to act on it and then dropped, a catch that swallows a real failure and reports success, or a rethrow that discards the original error and its cause. Ignoring an error in an idiomatic cleanup (deferred close, best-effort teardown), a deliberate documented fallback, or a test double under a test path that fakes or injects failures is not a finding.",
		"Go Code Review Comments, Handle Errors: \"Do not discard errors using _ variables. If a function returns an error, check it to make sure the function succeeded.\" https://go.dev/wiki/CodeReviewComments#handle-errors"},
	{"stub-body", "body is a placeholder for promised behavior", []string{"Function"}, "whole",
		"The body does not do what the name promises: empty, only a comment, throws not-implemented, or returns a zero value while the name promises computed work. Interface implementations whose contract says unimplemented, scaffolding explicitly marked as a stub, and test doubles (fakes or no-op implementations under a test path) that return empty values or fail on calls the test never makes are not findings.",
		"Google Engineering Practices, Code Review (Functionality): \"Does this CL do what the developer intended?\" https://google.github.io/eng-practices/review/reviewer/looking-for.html#functionality"},
	{"md-two-names", "one thing called by two names", []string{"Document"}, "whole",
		"The document calls the same thing (a component, service, field, step, team, or concept) by two or more different names without saying they are the same, so a reader could think they are different things.",
		"T-01 · Microsoft style, Writing tips: \"Use one word for a concept, and use it consistently.\" https://learn.microsoft.com/en-us/style-guide/global-communications/writing-tips"},
	{"md-inanimate-actor", "thing described doing what only a person can", []string{"ActorVerb"}, "local",
		"The marked verb in the TARGET sentence has a thing (a program, file, process, document, idea, or situation) as its subject, not a person or animal, and the verb describes something only a person or animal can literally do (eat, swallow, bite, want, know, decide, hide, refuse, complain, lie), so the reader must translate a figure of speech into what actually happens.",
		"V-11 · Clark, Martin & Mahowald, Why is AI-generated language so hard to understand? (2026): inanimate subjects with animate verbs \"violate a selectional restriction\" and are overused by frontier models https://arxiv.org/abs/2610.29162"},
	{"md-wordy-phrase", "several words where one will do", []string{"WordyPhrase"}, "local",
		"The marked phrase in the TARGET sentence is a stock wordy phrase that one short word replaces with no change of meaning (in order to: to; due to the fact that: because; is able to: can; in the event that: if; prior to: before; for the purpose of: to or for; make use of: use).",
		"C-01 · Google Technical Writing One, Short sentences: table of wordy phrases, \"at this point in time | now\", \"is able to | can\" https://developers.google.com/tech-writing/one/short-sentences"},
	{"md-prose-list", "list buried in a sentence", []string{"Paragraph"}, "local",
		"A sentence packs three or more parallel items, options, or steps inline (\"create, update, publish, and delete\"; \"first X, then Y, then Z\") where a bulleted or numbered list would be easier to scan.",
		"C-10 · Google Technical Writing One, Lists and tables: \"Generally speaking, embedded lists are a poor way to present technical information.\" https://developers.google.com/tech-writing/one/lists-and-tables"},
	{"md-list-not-parallel", "list items do not match each other", []string{"MixedList"}, "local",
		"The items of one list do not match in grammar or kind: some are commands and others noun phrases or full sentences, some active and others passive, or one item belongs to a different category from the rest.",
		"S-11 · Google Technical Writing One, Lists and tables: \"Effective lists are parallel; defective lists tend to be nonparallel.\" https://developers.google.com/tech-writing/one/lists-and-tables"},
	{"md-blames-reader", "text blames the reader", []string{"Paragraph", "Bullet", "Steps"}, "local",
		"A sentence tells the reader they made a mistake or did something wrong (\"you failed to\", \"you forgot\", \"your invalid input\", \"you should have\") instead of stating the problem and how to fix it.",
		"V-07 · Write the Docs, Style guides (error messages): \"Don't blame the user – be humble.\" https://www.writethedocs.org/guide/writing/style-guides/"},
	{"md-no-purpose", "opening does not say what the document is for", []string{"Document"}, "whole",
		"The opening paragraphs, after the title, do not tell the reader what the document is for or what it covers, so a reader who reads only the first paragraph cannot tell whether the document is relevant to them.",
		"D-02 · Google Technical Writing One, Documents: \"Imagine that your peers might only read the first paragraph of your document.\" https://developers.google.com/tech-writing/one/documents"},
	{"md-rfc-no-ask", "proposal never states the decision it asks for", []string{"Document"}, "whole",
		"The document proposes a change for review (an RFC or design proposal), and never states the specific decision it asks reviewers to make or what approval would mean.",
		"D-05 · Go proposal template: a proposal must carry \"A precise statement of the proposed change\" for reviewers to accept or decline https://go.googlesource.com/proposal/+/refs/heads/master/design/TEMPLATE.md"},
	{"md-adr-many-decisions", "decision record makes more than one decision", []string{"Document"}, "whole",
		"The document is an architecture decision record, and it records two or more independent decisions that could each be accepted or reversed on its own.",
		"D-06 · Martin Fowler, Architecture Decision Record: \"a short document that captures and explains a single decision\" https://martinfowler.com/bliki/ArchitectureDecisionRecord.html"},
	{"md-adr-no-cost", "decision record lists only benefits", []string{"Document"}, "whole",
		"The document is an architecture decision record, and its consequences name only benefits: no cost, downside, risk, or follow-up work the decision creates.",
		"D-08 · Martin Fowler, Architecture Decision Record: the rationale must summarize \"the trade-offs that were taken into account\" https://martinfowler.com/bliki/ArchitectureDecisionRecord.html"},
	{"md-one-sided-alternatives", "rejected alternatives get no fair hearing", []string{"Document"}, "whole",
		"The document records or proposes a decision, names alternatives it did not choose, and gives none of them a real advantage: each is listed only to be dismissed.",
		"D-09 · Martin Fowler, Architecture Decision Record: \"explicitly list all the serious alternatives that were considered, together with their pros and cons\" https://martinfowler.com/bliki/ArchitectureDecisionRecord.html"},
	{"md-no-remediation", "error or troubleshooting section omits how to fix it", []string{"Section"}, "whole",
		"The troubleshooting, warning, or error section describes a failure or symptom without stating a concrete remediation step, workaround, or diagnostic action the reader can take. An API or architecture reference table that only enumerates error types or status codes is not a finding.",
		"OpenSSF Scorecard Check Docs & Google Tricorder: error and check docs must pair each failure with actionable remediation steps https://github.com/ossf/scorecard/blob/main/docs/checks.md"},
	{"md-packed-paragraph", "paragraph packs unrelated facts or options into one block", []string{"Paragraph"}, "local",
		"The paragraph crams several distinct flags, rules, edge cases, caveats, or unrelated subtopics into one dense prose block where a bulleted list, table, or separate single-topic paragraphs would let the reader scan each item. A focused paragraph that develops one continuous topic, argument, or step-by-step explanation is not a finding.",
		"S-02 · Google Technical Writing One, Paragraphs: \"Focus each paragraph on a single topic.\" https://developers.google.com/tech-writing/one/paragraphs"},
	{"unbounded-retry", "retry loop lacks cap, backoff, or error classification", []string{"Function", "Script"}, "whole",
		"The function or script runs an automated retry loop or recursive retry on a failed operation without bounding the number of attempts, without backing off between retries, or without distinguishing transient failures from permanent ones. A user-triggered UI retry callback (such as returning a retry() click handler), a long-lived stream or socket reconnect timer (such as EventSource or WebSocket reopen), or a loop that paginates, polls for state, drains a work queue, or builds a config is not an automated request retry loop and is not a finding.",
		"Stoica et al., SOSP 2024, Analyzing Retry Incidents in Cloud Systems: unbounded or unclassified retries cause retry storms and cascading failures https://jonathanmace.github.io/papers/stoica2024retry.pdf"},
	{"hand-rolled-stdlib", "function hand-rolls a standard library primitive", []string{"Function"}, "whole",
		"The function reimplements standard parsing, encoding, escaping, formatting, or utility logic (such as CSV, URL/query strings, Base64, UUID, HTML escaping, ISO-8601 dates, CLI flags, or deep equality) that this file's language and runtime standard library already provides safely. Implementing something absent from that language and runtime standard library (such as HTML escaping in JavaScript/TypeScript) or delegating the core work to the standard library (including calling it first with a runtime feature-detection fallback) is not a finding; neither is a deviation explicitly explained by a comment in TARGET or CONTEXT (such as stricter validation, a minimal subset, a hot-path constraint, or a zero-dependency requirement).",
		"Go modernize & Ruff FURB: hand-rolled reimplementations of standard library primitives miss edge cases and add maintenance burden https://pkg.go.dev/golang.org/x/tools/go/analysis/passes/modernize"},
	{"lint-config-weakened", "linter config weakens rules or excludes code without rationale", []string{"LintConfig"}, "whole",
		"The linter configuration disables or downgrades correctness or maintainability rules globally, or excludes production source directories, without scoping the relaxation to tests or generated output or stating a concrete technical rationale.",
		"Google SWE Book, Ch. 20 Static Analysis & ESLint Rules Docs: permanent warning downgrades and unexplained exclusions silently hide defects https://abseil.io/resources/swe-book/html/ch20.html"},
	{"db-n-plus-one", "database query or write issued inside a per-item loop", []string{"Function"}, "whole",
		"The function executes a database query or per-row database write inside a loop or Promise.all(items.map(...)) over a collection of inputs, scaling network database round trips linearly with collection size instead of using a set-based query (IN/ANY/eager load/join) or batched write. Executing one query per bounded batch chunk, iterating over a small fixed literal list, applying schema migrations or DDL statements (such as ALTER TABLE or migration files), running synchronous in-process SQLite prepared statements inside a transaction, or running purely in-memory operations is not a finding.",
		"Database Deslop, Rule #33 (Avoid N+1 loops and Cartesian multi-joins): replace queries and per-row writes inside loops or Promise.all(ids.map(...)) with set-based queries or batched writes https://dbdeslop.com/#rule-33"},
	{"tx-side-effect", "external network side effect runs inside an open database transaction", []string{"Function"}, "whole",
		"The function performs an external network call or irreversible side effect (such as an HTTP request, payment gateway charge, email, SMS, webhook, or LLM call) inside an open database transaction before the transaction commits, holding database locks across network I/O and risking side effects that persist if the transaction rolls back. Running side effects after commit, writing a transactional outbox row inside the transaction, or calling only local database statements is not a finding.",
		"Database Deslop, Rule #27 (Keep side effects after the durable write): keep external HTTP calls, emails, and webhooks out of database transactions https://dbdeslop.com/#rule-27"},
	{"tx-outer-handle", "transaction uses outer database handle or detached forEach(async)", []string{"Function"}, "whole",
		"Inside a database transaction block or callback that binds a transaction handle (such as tx, trx, or txn), the function either issues a related query or write through the outer non-transactional database client (such as db, prisma, pool, or client) so that statement runs outside the transaction and commits even on rollback, or uses forEach(async ...) inside the transaction so async queries run detached. Calls on the outer handle strictly outside the transaction block or explicitly documented as out-of-band are not findings.",
		"Database Deslop, Rule #21 (Run each unit of work in one transaction on one connection): route every query inside a transaction through its tx handle and never use forEach(async ...) https://dbdeslop.com/#rule-21"},
	{"tx-check-then-act", "unlocked database read guards an unconditional write", []string{"Function"}, "whole",
		"The function reads a database row's mutable state (such as balance, status, stock, quota, or whether a one-time token is unused), checks a precondition in application code, and then performs an unconditional write without repeating the precondition or version check in WHERE and without locking the row via SELECT ... FOR UPDATE, leaving a race under concurrent requests. Writes guarded by FOR UPDATE, conditional WHERE predicates (such as WHERE used_at IS NULL or WHERE version = ...) with row-count checks, ON CONFLICT upserts, or synchronous single-process embedded SQLite calls with no await between read and write are not findings.",
		"Database Deslop, Rule #22 (Run guards and preconditions inside the write's transaction): put state-change preconditions in UPDATE ... WHERE, an optimistic version check, or SELECT ... FOR UPDATE https://dbdeslop.com/#rule-22"},
	{"sql-duplicate-fact", "SQL table stores the same fact in multiple mutable columns", []string{"SQLTable"}, "whole",
		"The table stores the same fact in two mutable columns that can drift out of sync: an app-maintained derived total or count alongside the inputs it is computed from (such as total_cents beside unit_price_cents and quantity without GENERATED ALWAYS AS), or a boolean flag paired with a timestamp or status for the same state (such as is_verified beside verified_at without a CHECK binding them). GENERATED ALWAYS AS columns, paired columns bound by a CHECK constraint in TARGET or CONTEXT, and named point-in-time snapshots are not findings.",
		"Database Deslop, Rule #2 (Keep each fact in one place): do not maintain derived totals or contradicting flag pairs without generated columns or CHECK constraints https://dbdeslop.com/#rule-2"},
	{"sql-unconstrained-polymorphic", "SQL table models polymorphic owners without a constraint", []string{"SQLTable"}, "whole",
		"The table models a polymorphic or multi-owner relationship without database enforcement: either an unconstrained *_type and *_id pair with no foreign keys (outside an audit or event log table), or multiple nullable parent/owner foreign-key columns without a CHECK constraint enforcing the exclusive-arc combination. Independent optional foreign keys (such as created_by_id and assigned_to_id), tables with a CHECK constraint in TARGET or CONTEXT, and audit/activity log tables are not findings.",
		"Database Deslop, Rule #4 (Constrain polymorphic rows): enforce exclusive-arc nullable owners with CHECK and avoid FK-less target_type/target_id pairs outside audit logs https://dbdeslop.com/#rule-4"},
	{"sql-dangerous-cascade", "ON DELETE CASCADE can erase financial or audit history", []string{"SQLTable"}, "whole",
		"The table (in TARGET or a related ALTER TABLE statement in CONTEXT) declares ON DELETE CASCADE on a foreign key in a financial, billing, payment, invoice, order, ledger, subscription, compliance, or audit-history table (or from a user, account, product, plan, or config parent into a historical record), so deleting a parent row silently erases history instead of using RESTRICT or SET NULL. Cascading deletes into ephemeral or tightly owned child records (such as sessions, tokens, cart items, preferences, or join rows) is not a finding.",
		"Database Deslop, Rule #5 (Choose every ON DELETE deliberately): never cascade deletes from users, catalog, or config tables into payments, invoices, ledgers, or audit records https://dbdeslop.com/#rule-5"},
	{"ui-slop-chrome", "decorative AI-slop chrome replaces layout hierarchy or platform depth", []string{"Function"}, "whole",
		"The UI component uses generic decorative chrome instead of layout hierarchy or platform-native surfaces: 2-4px colored left-border accent stripes on cards/list items with no semantic state, frosted backdrop-blur over a solid page background, purple/indigo-to-cyan/pink gradient headlines (bg-clip-text) or CTAs outside a brand token, or web-style Brush gradients and heavy drop shadows (>=8dp shadowElevation) on routine Material 3 cards/buttons where tonal surfaceContainer roles belong.",
		"Android Developers, Material 3 Surface API (shadow creep & tonal elevation): \"To prevent shadow creep, only apply shadow elevation when absolutely necessary\" https://developer.android.com/reference/kotlin/androidx/compose/material3/Surface.composable"},
	{"ui-slop-copy", "UI text uses hollow AI marketing buzzwords", []string{"Function"}, "whole",
		"A user-facing UI heading, subtitle, button, or helper string uses hollow marketing buzzwords (such as supercharge, seamless, elevate your, unleash, harness the power, next-generation, cutting-edge, revolutionize, transform your, 10x your, or unlock the power) instead of naming the concrete user task.",
		"Lab Twelve, Why AI-Generated Websites All Look the Same: ban stock marketing buzzwords in UI copy and describe the specific job to be done https://labtwelve.dev/blog/why-ai-generated-websites-look-the-same"},
	{"ui-dead-control", "interactive UI control is a dead no-op or placeholder", []string{"Function"}, "whole",
		"A rendered button, link, or clickable control does nothing when activated (empty onClick handler, href=\"#\", or a \"Coming soon\" placeholder) or is permanently disabled with no path to enable it.",
		"prg.sh, Why Your AI Keeps Building the Same Purple Gradient Website: generated UIs often ship non-functional controls that look interactive without working behavior https://prg.sh/ramblings/Why-Your-AI-Keeps-Building-the-Same-Purple-Gradient-Website"},
	{"ui-missing-states", "stateful UI renders only the happy path or unguarded numeric state", []string{"Function"}, "whole",
		"A data-fetching web component or stateful Compose screen renders only the success branch without handling loading, empty, or error states — or formats a potentially non-finite/missing numeric or profile value directly so users see NaN or fake zeros as if they were real data.",
		"Nielsen Norman Group, Designing Empty States in Complex Applications: distinguish loading, error, and genuinely empty states and never display inaccurate status during load https://www.nngroup.com/articles/empty-state-interface-design/"},
	{"compose-hardcoded-color", "Compose screen hardcodes literal colors instead of MaterialTheme.colorScheme", []string{"Function"}, "whole",
		"A non-theme Jetpack Compose screen or component sets surface, card, text, or icon colors with hardcoded Color(0x...) or Color.White/Black/Gray/Red/Blue literals instead of MaterialTheme.colorScheme.* tonal roles and paired on* content colors, breaking dark mode and contrast pairing.",
		"Android Developers, Material Design 3 in Compose: access colors through MaterialTheme.colorScheme and paired on* roles so dark mode and accessible contrast hold across screens https://developer.android.com/develop/ui/compose/designsystems/material3"},
	{"compose-layout-clipping", "Compose layout risks clipping form fields, Scaffold bars, or wrapped text", []string{"Function"}, "whole",
		"A Compose layout can clip or obscure interactive content on compact screens or when the keyboard opens: a multi-field form Column with 3+ text inputs lacking verticalScroll/LazyColumn and imePadding, a Scaffold content lambda ignoring its innerPadding, or a fixed Modifier.width(...) squeezing a text label.",
		"Android Developers, Set up window insets in Jetpack Compose: apply Scaffold innerPadding and pair scrollable forms with imePadding so bars and the keyboard never obscure content https://developer.android.com/develop/ui/compose/system/insets-ui"},
	{"compose-a11y-target", "Compose control violates 48dp touch target, icon semantics, or NavigationBar limits", []string{"Function"}, "whole",
		"A Compose UI violates platform accessibility or navigation defaults: a clickable element is explicitly sized under 48dp without minimumInteractiveComponentSize()/sizeIn, a clickable Icon/Image omits a meaningful contentDescription, or a NavigationBar defines more than 5 destinations or duplicates icons across items.",
		"Android Developers, Accessibility API defaults in Jetpack Compose: interactive elements require at least 48dp touch targets and meaningful contentDescription semantics https://developer.android.com/develop/ui/compose/accessibility/api-defaults"},
}

// ruleLevel: each rule's fixed severity. Jev's score only decides whether a finding is reported.
var ruleLevel = map[string]string{
	"swallowed-error": "error", "flakey-test": "error",
	"tautology-test": "error", "test-shared-state": "error", "unbounded-retry": "error",
	"comment-contradicts-code": "warning", "name-mismatch": "warning", "stub-body": "warning", "incomplete-assertion": "warning", "iface-leaky": "warning",
	"test-ignored-no-reason": "warning", "test-over-mocked": "warning", "suppression-no-reason": "warning",
	"hand-rolled-stdlib": "warning", "lint-config-weakened": "warning",
	"file-several-jobs": "warning",
	"comment-long":      "info", "comment-tautology": "info", "comment-hedge": "info",
	"comment-history": "info", "todo-no-owner": "info",
	"md-two-names":                  "warning",
	"md-wordy-phrase":               "info",
	"md-prose-list":                 "info",
	"md-list-not-parallel":          "info",
	"md-blames-reader":              "warning",
	"md-inanimate-actor":            "info",
	"md-no-purpose":                 "warning",
	"md-rfc-no-ask":                 "warning",
	"md-adr-many-decisions":         "warning",
	"md-adr-no-cost":                "warning",
	"md-one-sided-alternatives":     "info",
	"md-no-remediation":             "warning",
	"md-packed-paragraph":           "info",
	"db-n-plus-one":                 "warning",
	"tx-side-effect":                "error",
	"tx-outer-handle":               "error",
	"tx-check-then-act":             "error",
	"sql-duplicate-fact":            "warning",
	"sql-unconstrained-polymorphic": "warning",
	"sql-dangerous-cascade":         "error",
	"ui-slop-chrome":                "warning",
	"ui-slop-copy":                  "info",
	"ui-dead-control":               "warning",
	"ui-missing-states":             "warning",
	"compose-hardcoded-color":       "warning",
	"compose-layout-clipping":       "warning",
	"compose-a11y-target":           "warning",
}

func init() {
	for _, r := range rules {
		if severityRank(ruleLevel[r.ID]) < 0 {
			panic("rule " + r.ID + " has no level in ruleLevel")
		}
	}
}

func findRule(id string) (Rule, bool) {
	for _, r := range rules {
		if r.ID == id {
			return r, true
		}
	}
	return Rule{}, false
}

func ruleApplies(r Rule, kind string) bool {
	return slices.Contains(r.Kinds, kind)
}
