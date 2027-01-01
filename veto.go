package main

// Jev ignores exceptions folded into a rubric ("X, unless Y"), so each rule's exception is asked
// as its own isolated question when the primary rule triggers. Only the System One path asks them.
const vetoConfidence = 0.5

var ruleVetoes = map[string]string{
	"flakey-test":                   "Would this test pass reliably even on a slow, heavily loaded machine: every sleep only simulates a delay or bounds a failure path, every deadline is generous, and no assertion depends on goroutine order or wall-clock speed?",
	"tautology-test":                "Does the test in TARGET exercise a production function, method, or helper (including mutating a local collection, map, buffer, or state passed into it) and make an assertion that would fail if that production code were broken?",
	"incomplete-assertion":          "Does the test assert every behavior its name or doc comment promises, even if it leaves incidental fields or return values unchecked?",
	"swallowed-error":               "Is any ignored or replaced error in TARGET deliberate and harmless: best-effort work, a value that cannot realistically fail, idiomatic cleanup, or a fallback the code or a comment documents?",
	"comment-contradicts-code":      "Is every directly verifiable claim in the comment consistent with the visible code in CONTEXT, OR does the comment only reference adjacent or embedded types, sibling files, general module/schema invariants, or a test assertion checking cumulative counter/state established earlier in the test outside CONTEXT rather than directly contradicting a visible call, branch, flag, or value in CONTEXT?",
	"stub-body":                     "Is the minimal body intentional: a no-op or placeholder its name or comment describes, a generated or dependency-injection stub, or an implementation whose contract is to do nothing?",
	"iface-leaky":                   "Is this interface either a deliberately thin wrapper or test seam over a client or SDK, OR a plain data, state, options, props, or UI-hook contract interface (rather than an abstraction hiding an implementation) that does not expose concrete internal runtime handles such as timers, sockets, DB pools, or private caches?",
	"file-several-jobs":             "Do all the declarations serve one purpose, such as one command, one feature, or one test subject with its helpers?",
	"name-mismatch":                 "Does the body do what its name says, read plainly?",
	"comment-hedge":                 "Does the comment state a known fact or documented limitation rather than leave doubt about whether the code is correct?",
	"comment-history":               "Does the comment explain current behavior, a binding constraint, a live legacy data or schema format the code still handles, or an in-test scenario timeline (such as v1/v2 fixture steps), rather than narrating code or git history?",
	"comment-long":                  "Does every sentence in the comment state a non-obvious constraint, invariant, or design decision that the code cannot express, rather than pad a short note into an essay?",
	"md-inanimate-actor":            "Is the subject of the marked verb in TARGET a person, a role (a PM, the caller, the recipient, the on-call engineer), a team or organization, or an AI model, agent, or assistant (an LLM, Claude, the agent)?",
	"md-wordy-phrase":               "Would replacing the marked phrase in TARGET with a single plain word change the meaning here (for example \"should be able to\", \"for the sole purpose of\", a negation, or a fixed user-story template), or is the marked phrase inside quoted text, a title, or code?",
	"md-two-names":                  "Is each thing called by one name in the document's own prose, with any variants being ticket titles, file paths, code identifiers, or second names introduced as such where they first appear?",
	"md-prose-list":                 "Are the inline items simple, unqualified words or names without parenthetical details or sub-clauses (such as \"Go, Kotlin, and TypeScript\"), or are the clauses one argument building to a conclusion, or is the sentence a fixed template?",
	"md-list-not-parallel":          "Do the items match in grammar and kind well enough that a reader would not notice a mismatch, for example all following the same label-then-detail pattern?",
	"md-blames-reader":              "Does the text describe the problem or the fix without saying the reader was at fault?",
	"md-no-purpose":                 "Does the title or first paragraph tell the reader what the document is for?",
	"md-rfc-no-ask":                 "Is the document something other than a proposal asking reviewers to approve a change, such as an idea, goal, or planning page, a README, guide, reference, notes, or a record of a decision already made?",
	"md-adr-many-decisions":         "Is the document something other than an architecture decision record, or does it record one decision with its parts?",
	"md-adr-no-cost":                "Is the document something other than an architecture decision record, or does it name at least one cost, downside, risk, or piece of follow-up work?",
	"md-one-sided-alternatives":     "Does the document name no rejected alternatives, give at least one of them a real advantage, or is it something other than a decision document, such as a tracking table?",
	"test-ignored-no-reason":        "Is the test in TARGET skipped only conditionally for a runtime environment requirement (such as OS, missing optional credential, or short mode) or tied to a named issue or ticket?",
	"test-over-mocked":              "Do the mocks or fakes in TARGET only replace external boundaries (such as network, filesystem, clock, or third-party services) while exercising real production logic and asserting real outcomes?",
	"test-shared-state":             "Does the test in TARGET isolate every file, port, or environment change (using a temp directory helper, ephemeral port, monkeypatch, or explicit cleanup in TARGET or an afterEach/teardown hook in SURROUNDING CONTEXT), or only pass a loopback URL string to a pure helper without opening a socket or leaking state?",
	"suppression-no-reason":         "Is there a substantive explanatory comment in TARGET (whose leading lines may include the comment directly above the directive) or in SURROUNDING CONTEXT giving a concrete reason, OR is the suppressed line inside a test error-expectation block (such as pytest.raises or toThrow) deliberately triggering a type or expression error to assert that it raises?",
	"md-no-remediation":             "Does the section in TARGET either give concrete steps to fix or work around the failure, include a fenced code block placeholder (such as [sh code block] or [code block]) introduced by prose naming an action or fix the reader applies, link directly to remediation steps, explicitly explain that no user action is required, or serve as an API or architecture reference table enumerating error types or codes rather than a troubleshooting guide?",
	"md-packed-paragraph":           "Does every sentence in TARGET develop one continuous topic, argument, or narrative explanation, rather than packing multiple separate flags, caveats, rules, edge cases, or independent reference items into one prose block?",
	"unbounded-retry":               "Does the retry logic in TARGET cap the number of attempts and back off or delegate to a retry helper, OR is TARGET a user-triggered UI retry callback, a long-lived EventSource/WebSocket stream reconnect timer, or a pagination, polling, worker, or config-builder function rather than an automated request retry loop?",
	"hand-rolled-stdlib":            "Does TARGET delegate the core parsing, encoding, escaping, or formatting to a dedicated standard library primitive (including calling it first with a runtime feature-detection fallback, not low-level string splitting or replacement), OR does a comment in TARGET or CONTEXT explain a constraint or stricter validation behavior why the standard library is not sufficient here (such as rejecting invalid inputs the standard library accepts, a documented minimal subset, a hot-path allocation constraint, or a zero-dependency requirement)?",
	"lint-config-weakened":          "Is every disabled rule, warning-only rule, or excluded path in TARGET either standard build/generated/fixture output (such as dist, build, .next, fixtures, node_modules), scoped to tests or stories, or accompanied by a comment explaining the technical reason?",
	"db-n-plus-one":                 "In TARGET, does the loop iterate only over a small fixed literal list or bounded batch chunks, run schema migrations or DDL statements (such as ALTER TABLE or applying migration files), execute synchronous in-process SQLite prepared statements inside a transaction, run purely in-memory/non-database operations, OR intentionally require strictly sequential per-item transactions that cannot be batched?",
	"tx-side-effect":                "In TARGET, are all external HTTP, payment, email, webhook, or notification calls executed strictly outside (after) the database transaction rather than inside it, OR does the transaction only write to a local database or transactional outbox table without performing external network I/O while holding the transaction open?",
	"tx-outer-handle":               "In TARGET, does every database query or write inside the transaction callback use the transaction handle (with any outer database client call happening strictly outside the transaction or explicitly documented as out-of-band), and does the transaction avoid detached forEach(async ...) callbacks?",
	"tx-check-then-act":             "In TARGET, is the database write protected against concurrent races (by locking the read with FOR UPDATE inside a transaction, repeating the precondition or optimistic version check in the write's WHERE clause, using ON CONFLICT or SERIALIZABLE/advisory locks), is it synchronous single-process embedded SQLite code with no await between read and write, OR is the read only an independent lookup rather than guarding a mutable state transition, balance, quota, or one-time token?",
	"sql-duplicate-fact":            "In the SQL table in TARGET (and any constraints in CONTEXT), is every apparent derived or paired column either a SQL GENERATED ALWAYS AS column, bound by a CHECK constraint that prevents impossible combinations, an explicit point-in-time snapshot copied at event time, or genuinely independent facts that can validly differ?",
	"sql-unconstrained-polymorphic": "In the SQL table in TARGET (and any constraints in CONTEXT), is there already a CHECK constraint enforcing the polymorphic or exclusive-arc invariant, are the nullable *_id columns independent optional attributes rather than mutually exclusive owners/variants, OR is this an audit, activity, or event log table where loose target references are intentional?",
	"sql-dangerous-cascade":         "In the SQL table in TARGET (and any constraints in CONTEXT), does ON DELETE CASCADE only delete subordinate, ephemeral, or tightly owned child data (such as sessions, tokens, cart items, settings, tags, or membership join rows) rather than erasing financial, billing, invoice, payment, order, ledger, compliance, or audit history?",
	"ui-slop-chrome":                "Is the gradient, blur, shadow, or border in TARGET a deliberate single brand mark or logo, a data-visualization/chart scale, a scrim over real imagery, a floating dialog/popover/FAB over dimmed or patterned content, or a single selected-state indicator paired with text rather than decorative chrome repeated on routine cards or headings?",
	"ui-slop-copy":                  "Is the matched phrase in TARGET a domain-functional verb (such as \"Unlock your account\" after a lockout), quoted user text, documentation discussing the term, or a code identifier rather than hollow marketing copy in a heading, subtitle, or CTA?",
	"ui-dead-control":               "Is the empty handler or placeholder in TARGET an intentional click-swallowing backdrop, a preview/story/mockup fixture, or a disabled submit button that becomes enabled once visible form validation passes?",
	"ui-missing-states":             "Is TARGET a pure presentational component whose parent owns loading, empty, and error states, OR does it guard non-finite/missing numeric or profile values before rendering?",
	"compose-hardcoded-color":       "Is the color literal in TARGET inside a theme definition, @Preview function, chart/map data series with a legend, user color picker, or Color.Transparent/Color.Unspecified rather than hardcoding a UI surface, text, or icon color in a production screen?",
	"compose-layout-clipping":       "Is the form in TARGET inside a scrollable parent or dialog that handles scroll and IME insets, does the Scaffold content explicitly apply safeDrawingPadding()/windowInsetsPadding(), OR is the fixed Modifier.width(...) applied to an icon, avatar, divider, or fixed-width chip rather than squeezing a text label?",
	"compose-a11y-target":           "Does the interactive control in TARGET rely on a Material component (such as IconButton) that already pads its hit target to 48dp, is the Icon/Image purely decorative or already labeled by a sibling Text inside the same clickable Button/NavigationBarItem, and does any NavigationBar have up to 5 destinations with distinct icons?",
}

// ruleFloors: tuned per rule on labeled findings, with 30% of files held out; unlisted rules need 0.75.
var ruleFloors = map[string]float64{
	"todo-no-owner": 0.9, "comment-history": 0.85, "comment-contradicts-code": 0.85, "flakey-test": 0.8, "comment-long": 0.8,
	"comment-tautology": 0.7, "tautology-test": 0.7,
	"md-inanimate-actor":   0.6,
	"md-prose-list":        0.85,
	"md-list-not-parallel": 0.9,
	"md-no-purpose":        0.85,
	"md-packed-paragraph":  0.9,
}

var ruleVetoCuts = map[string]float64{"flakey-test": 0.3}

// defaultOff: opt-in rules (unfiltered high-cost code checks or repo-specific style checks).
var defaultOff = map[string]bool{
	"file-several-jobs": true, "incomplete-assertion": true, "name-mismatch": true,
	"stub-body": true, "swallowed-error": true, "comment-history": true, "md-two-names": true,
}

func ruleFloor(id string) float64 {
	if f, ok := ruleFloors[id]; ok {
		return f
	}
	return 0.75
}

func vetoID(id string) string { return id + "~veto" }

// vetoRule returns the exception question rule for r, if one is configured.
func vetoRule(r Rule) (Rule, bool) {
	q, ok := ruleVetoes[r.ID]
	if !ok {
		return Rule{}, false
	}
	return Rule{ID: vetoID(r.ID), Kinds: r.Kinds, Scope: "question", Rubric: q}, true
}

// reportable applies the effective confidence floor and exception after the cache,
// so threshold and floor tuning needs no new model calls.
func reportable(r Rule, v Verdict, floor float64, calibrate bool) bool {
	if !v.Lint || calibrate {
		return v.Lint
	}
	cut, ok := ruleVetoCuts[r.ID]
	if !ok {
		cut = vetoConfidence
	}
	return v.Confidence >= floor && (v.Veto == nil || *v.Veto < cut)
}
