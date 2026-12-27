package main

import (
	"regexp"
	"strings"
)

// Deterministic pre-filters skip model calls when a rule's trigger is absent;
// each proxy is chosen to preserve that trigger without altering batching or cache keys.
var (
	todoTagRe          = regexp.MustCompile(`(?i)(?:^|[^-\w])(?:TODO|FIXME|HACK|XXX)(?:[^-\w]|$)`)
	listConjRe         = regexp.MustCompile(`(?i)\b(?:and|or)\b`)
	readerRefRe        = regexp.MustCompile(`(?i)\b(?:you|your|you['’]re|you['’]ve|yourself|user|users|reader|readers)\b`)
	blameCueRe         = regexp.MustCompile(`(?i)\b(?:fail(?:ed|s|ing|ure)?|forgot(?:ten)?|forget|mistake[sn]?|wrong(?:ly)?|invalid|incorrect(?:ly)?|fault|misconfigur\w*|misus\w*|misspell\w*|misunderstand\w*|neglect\w*|omit(?:ted|s)?|miss(?:ed|ing)|ignor(?:ed|ing)|should\s+have|shouldn['’]t|must\s+not|improper\w*|violat\w*|broke|broken|corrupt\w*|illegal|malformed|didn['’]t|did\s+not|left\s+out)\b`)
	altRefRe           = regexp.MustCompile(`(?i)\b(?:alternatives?|options?|considered|rejected|instead of|vs\.?|versus|trade-?offs?)\b`)
	altHeadingRe       = regexp.MustCompile(`(?im)^\s*#{1,6}\s+.*(?:alternatives?|options considered|trade-?offs?)`)
	adrPathTitleRe     = regexp.MustCompile(`(?i)\b(?:adrs?|decisions?)\b`)
	adrHeadingRe       = regexp.MustCompile(`(?im)^#{1,3}\s+(?:status|context|decision|consequences|trade-?offs?)\b`)
	rfcPathTitleRe     = regexp.MustCompile(`(?i)\b(?:rfcs?|rfds?|proposals?|design)\b`)
	rfcHeadingRe       = regexp.MustCompile(`(?im)^#{1,3}\s+(?:proposal|motivation|proposed change|detailed design|design)\b`)
	testSkipRe         = regexp.MustCompile(`(?i)(?:^|[^-\w])(?:t\.Skip\w*|test\.skip|it\.skip|describe\.skip|xit|xtest|@Disabled|@Ignore|@pytest\.mark\.skip(?:if)?|pytest\.skip|unittest\.skip(?:If|Unless)?)(?:[^-\w]|$)`)
	testMockRe         = regexp.MustCompile(`(?i)\b(?:vi\.fn|vi\.mock|vi\.spyOn|jest\.fn|jest\.mock|jest\.spyOn|MagicMock|create_autospec|sinon\.|gomock|mockk|Mockito|unittest\.mock)\b|\bpatch\s*\(`)
	mockAssertRe       = regexp.MustCompile(`(?i)\b(?:toHaveBeen\w*Called\w*|toHaveReturned\w*|assert_\w*called\w*|assert_any_call|assert_has_calls|calledWith|calledOnce|calledTwice|call_?count)\b|\b(?-i:EXPECT(?:_CALL)?)\(`)
	testSharedStateRe  = regexp.MustCompile(`(?i)(?:os\.(?:Set|Unset)env|process\.env\.\w+\s*=\s*[^=\s]|process\.env\[[^\]]+\]\s*=\s*[^=\s]|delete\s+process\.env|os\.environ\[[^\]]+\]\s*\+?=[^=]|del\s+os\.environ|os\.Chdir|process\.chdir|(?:/tmp/|localhost:\d|127\.0\.0\.1:\d)|(?:os\.)?writeFile(?:Sync)?\s*\(\s*["'` + "`" + `])`)
	remediationHeadRe  = regexp.MustCompile(`(?i)^#{1,6}\s+.*(?:troubleshoot|error|warning|failure|debug|known issues|faq|caveat)`)
	retryRe            = regexp.MustCompile(`(?i)\b(?:retry|retries|retried|backoff|maxRetries|maxAttempts|retryCount|retryDelay)\b|\bfor\s*\{|\bfor\s*\(\s*;\s*;\s*\)|\bwhile\s*\(\s*(?:true|1)\s*\)|\bwhile\s+True\s*:|\bloop\s*\{`)
	handRolledStdlibRe = regexp.MustCompile(`(?i)(?:base64|uuid|guid|csv|urlencode|querystring|query_?string|parse_?query|escape_?html|unescape_?html|html_?escape|parse_?iso|iso_?8601|deep_?equal|parse_?args|parse_?flags|os\.Args|process\.argv|sys\.argv|0123456789abcdef|ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789|&amp;|&lt;|&gt;)`)
	lintConfigWeakRe   = regexp.MustCompile(`(?i)(?:\boff\b|\bwarn(?:ing)?\b|\bdisabl(?:e|ed)\b|\bignore[sd]?\b|\bexclude|no-?check|[:,]\s*[01]\b)`)
	loopCueRe          = regexp.MustCompile(`\b(?:for|while|loop)\b|\.(?:forEach|map|flatMap|reduce|filter)\s*\(`)
	loopIORe           = regexp.MustCompile(`(?i)(?:\.(?:query|queryRow|queryContext|exec|execContext|prepare|prepareContext|execute|executemany|fetchone|fetchall|findOne|findUnique|findMany|findFirst|create|update|upsert|delete|get|post|put|patch|fetch|do|send|call|invoke|stat|lstat|readFile|readFileSync|open|readdir|access)\s*\(|\b(?:fetch|axios|http\.Get|http\.Post|http\.Do|requests\.(?:get|post|put|patch|delete|request)|httpx\.|urllib\.|os\.(?:Stat|Lstat|ReadFile|Open|ReadDir)|fs\.(?:promises\.)?(?:stat|lstat|readFile|readFileSync|readdir|access|open)|pathlib\.Path|SELECT\s+|INSERT\s+INTO|UPDATE\s+\w+\s+SET|DELETE\s+FROM)\b)`)
	hotReallocRe       = regexp.MustCompile(`(?i)(?:\bregexp\.(?:Must)?Compile(?:POSIX)?\s*\(|\bregexp\.Match(?:String|Reader)?\s*\(|\bnew\s+(?:RegExp|Intl\.(?:DateTimeFormat|NumberFormat|Collator|RelativeTimeFormat|PluralRules|ListFormat|Segmenter)|Ajv|TextEncoder|TextDecoder)\s*\(|\bre\.compile\s*\(|\bRegex::new\s*\(|\bPattern\.compile\s*\(|\bnew\s+Regex\s*\(|\btemplate\.(?:Must|New)\s*\(|\b(?:ajv|zod|yup)\.compile\s*\(|\bjsonschema\.(?:Draft\w*Validator|Validator)\s*\(|\bDateTimeFormatter\.ofPattern\s*\(|\bSimpleDateFormat\s*\()`)
	cacheStoreRe       = regexp.MustCompile(`(?i)\b\w*(?:cache|memo|store|registry|sessions?|tokens?|jobs?|clients?|conns?|connections?|buckets?|limiters?|seen|visited|pending|inflight|in_flight|active|entries|records|by_?id|lookup|index|map|table|pool)\w*\b`)
	cacheWriteRe       = regexp.MustCompile(`(?:\.(?:set|add|put|insert|Store|LoadOrStore|setdefault|push|append)\s*\(|\[[^\]\n]+\]\s*=[^=])`)
	overFetchQueryRe   = regexp.MustCompile(`(?i)(?:\bSELECT\s+\*\s+FROM\b|\bSELECT\s+[^\n;]{0,200}\b(?:body|content|payload|raw_?json|blob|embedding|transcript|html|markdown|document|metadata|snapshot|diff|log|text|data)\b|\.(?:findMany|findAll|find|select|all|list|query|queryAll|scan)\s*\()`)
	overFetchListCueRe = regexp.MustCompile(`(?i)(?:\b(?:list|summaries|summary|search|feed|browse|preview|index|paginate|entries|items|rows|records|results|all)\b|\.(?:map|forEach)\s*\(|\bfor\b)`)
)

// ruleFilters maps rule IDs to deterministic pre-filters; suppression-no-reason filters by construction via Directive kind.
var ruleFilters = map[string]func(Unit) bool{
	"todo-no-owner":    func(u Unit) bool { return todoTagRe.MatchString(u.Text) },
	"comment-long":     func(u Unit) bool { return u.End-u.Start+1 >= 3 || len(strings.Fields(u.Text)) >= 50 },
	"md-prose-list":    func(u Unit) bool { return hasInlineListPunct(u.Text) },
	"md-no-purpose":    func(u Unit) bool { return nonEmptyLines(u.Text) >= 3 },
	"md-blames-reader": func(u Unit) bool { return readerRefRe.MatchString(u.Text) && blameCueRe.MatchString(u.Text) },
	"md-one-sided-alternatives": func(u Unit) bool {
		return altRefRe.MatchString(u.Text) && (isADRDoc(u) || isRFCDoc(u) || altHeadingRe.MatchString(u.Text))
	},
	"md-adr-many-decisions":     isADRDoc,
	"md-adr-no-cost":            isADRDoc,
	"md-rfc-no-ask":             isRFCDoc,
	"test-ignored-no-reason":    func(u Unit) bool { return testSkipRe.MatchString(u.Text) },
	"test-over-mocked":          func(u Unit) bool { return isOverMockCandidate(u.Text) },
	"test-shared-state":         func(u Unit) bool { return testSharedStateRe.MatchString(u.Text) },
	"md-no-remediation":         func(u Unit) bool { return remediationHeadRe.MatchString(firstNonEmptyLine(u.Text)) },
	"md-packed-paragraph":       func(u Unit) bool { return isPackedParagraphCandidate(u.Text) },
	"unbounded-retry":           func(u Unit) bool { return retryRe.MatchString(u.Text) },
	"hand-rolled-stdlib":        func(u Unit) bool { return u.End-u.Start+1 >= 8 && handRolledStdlibRe.MatchString(u.Text) },
	"lint-config-weakened":      func(u Unit) bool { return lintConfigWeakRe.MatchString(u.Text) },
	"n-plus-one-in-loop":        func(u Unit) bool { return loopCueRe.MatchString(u.Text) && loopIORe.MatchString(u.Text) },
	"hot-path-reallocation":     func(u Unit) bool { return hotReallocRe.MatchString(u.Text) },
	"unbounded-in-memory-cache": func(u Unit) bool { return cacheStoreRe.MatchString(u.Text) && cacheWriteRe.MatchString(u.Text) },
	"over-fetching-in-list": func(u Unit) bool {
		return overFetchQueryRe.MatchString(u.Text) && overFetchListCueRe.MatchString(u.Text)
	},
}

func ruleEligible(r Rule, u Unit) bool {
	if fn, ok := ruleFilters[r.ID]; ok {
		return fn(u)
	}
	return true
}

func hasInlineListPunct(text string) bool {
	for _, s := range blockSentences(text) {
		commas := strings.Count(s.text, ",")
		semis := strings.Count(s.text, ";")
		conj := len(listConjRe.FindAllStringIndex(s.text, 2))
		if commas >= 2 || semis >= 2 || conj >= 2 || (commas >= 1 && conj >= 1) {
			return true
		}
	}
	return false
}

func nonEmptyLines(text string) int {
	n := 0
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

func firstHeadingLine(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "# ") {
			return t
		}
	}
	return ""
}

func isADRDoc(u Unit) bool {
	if adrPathTitleRe.MatchString(u.File) || adrPathTitleRe.MatchString(firstHeadingLine(u.Text)) {
		return true
	}
	return len(adrHeadingRe.FindAllStringIndex(u.Text, 2)) >= 2
}

func isRFCDoc(u Unit) bool {
	if rfcPathTitleRe.MatchString(u.File) || rfcPathTitleRe.MatchString(firstHeadingLine(u.Text)) {
		return true
	}
	return rfcHeadingRe.MatchString(u.Text)
}

func isOverMockCandidate(text string) bool {
	n := len(testMockRe.FindAllStringIndex(text, 3))
	return n >= 3 || (n >= 1 && mockAssertRe.MatchString(text))
}

func firstNonEmptyLine(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}

func isPackedParagraphCandidate(text string) bool {
	return len(strings.Fields(text)) >= 55 && len(blockSentences(text)) >= 2
}
