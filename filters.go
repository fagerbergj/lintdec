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
	loopIterRe         = regexp.MustCompile(`\b(?:for|while)\b|\.(?:map|forEach|flatMap)\s*\(`)
	dbCallRe           = regexp.MustCompile(`(?i)\b(?:prisma|drizzle|kysely|knex|sequelize|typeorm|sqlalchemy|psycopg|pgx|gorm|sqlx)\b|\b(?:db|tx|trx|txn|conn|pool|client|cursor|repo|repository|store|dao|session|entityManager|queryRunner)\.(?:query|queryRow|queryContext|exec|execContext|execute|find\w*|create|insert|update|upsert|delete|save|select|selectFrom|insertInto|updateTable|deleteFrom|raw|get|first|one|many|all)\s*\(|\.(?:findUnique|findFirst|findMany|findOneBy|findByPk|selectFrom|insertInto|updateTable|deleteFrom|queryRow|queryContext|execContext)\s*\(`)
	sqlSelectRe        = regexp.MustCompile(`(?i)\bSELECT\b`)
	sqlFromRe          = regexp.MustCompile(`(?i)\bFROM\b`)
	sqlWriteRe         = regexp.MustCompile(`(?i)\b(?:INSERT\s+INTO|UPDATE\s+[A-Za-z0-9_."` + "`" + `]+\s+SET|DELETE\s+FROM)\b`)
	dbTxRe             = regexp.MustCompile(`(?i)\b(?:\$?transaction|begin(?:Tx)?|beginTransaction|withTransaction|inTransaction|startTransaction)\s*\(`)
	txSideEffectRe     = regexp.MustCompile(`(?i)\b(?:fetch|axios|http\.(?:Post|Get|Do|Client)|got\.|ky\.|undici|sendMail|sendEmail|mailer|resend|sendgrid|postmark|ses\.|stripe\.|twilio|slack|webhook|publish|enqueue|openai|anthropic|llm|notify|emitEvent)\b`)
	forEachAsyncRe     = regexp.MustCompile(`\.forEach\s*\(\s*async\b`)
	dbOuterClientRe    = regexp.MustCompile(`\b(?:db|prisma|pool|conn|client|knex|em|manager|dataSource|pg)\s*\.`)
	dbTxVarRe          = regexp.MustCompile(`\b(?:tx|trx|txn|txClient|txConn)\b`)
	dbReadCallRe       = regexp.MustCompile(`(?i)\b(?:find\w*|QueryRow(?:Context)?|selectFrom|getById)\s*\(`)
	dbWriteCallRe      = regexp.MustCompile(`(?i)\.(?:update|updateMany|create|createMany|upsert|delete|deleteMany|save|exec|execContext|execute|insert|insertInto|updateTable|deleteFrom)\s*\(`)
	condBranchRe       = regexp.MustCompile(`\bif\s*[\(\s]`)
	sqlBoolColRe       = regexp.MustCompile(`(?i)\b(?:is|has|was)_[a-z0-9_]+\b|\bbool(?:ean)?\b`)
	sqlTimeStatusColRe = regexp.MustCompile(`(?i)\b[a-z0-9_]+_at\b|\btimestamp(?:tz)?\b|\bdatetime\b|\bstatus\b`)
	sqlDerivedColRe    = regexp.MustCompile(`(?i)\b(?:(?:total|subtotal|line_total|order_total|item_count|items_count|sum|balance)_[a-z0-9_]*|total_cents|total_amount|total_price|item_count|items_count|full_name)\b`)
	sqlPolyTypeRe      = regexp.MustCompile(`(?i)\b(?:target|entity|owner|parent|subject|resource|object|record|item|commentable|attachable|taggable|notifiable|auditable|polymorphic|source)_(?:type|kind)\b`)
	sqlIDColRe         = regexp.MustCompile(`(?i)\b[a-z0-9_]+_(?:id|uuid)\b|\breferences\b`)
	sqlNotNullOrPKRe   = regexp.MustCompile(`(?i)\b(?:not\s+null|primary\s+key)\b`)
	sqlTableClauseRe   = regexp.MustCompile(`(?i)^\s*(?:constraint|check|unique|primary\s+key|foreign\s+key|index|key)\b`)
	sqlCascadeRe       = regexp.MustCompile(`(?i)\bon\s+delete\s+cascade\b`)
	uiLeftStripeRe     = regexp.MustCompile(`(?i)\bborder-l-(?:[24]\b|\[[234]px\])|border-left\s*:\s*[234]px\s+solid`)
	uiGlassRe          = regexp.MustCompile(`\bbackdrop-blur(?:-\w+)?\b`)
	uiGlassBgRe        = regexp.MustCompile(`\bbg-(?:white|black|slate|zinc|neutral)(?:-\d+)?(?:/\d+)?\b`)
	uiGradTextRe       = regexp.MustCompile(`\bbg-clip-text\b`)
	uiPurpleGradRe     = regexp.MustCompile(`\bfrom-(?:indigo|violet|purple|fuchsia)-\d+\b[\s\S]{0,80}\bto-(?:cyan|pink|violet|indigo|fuchsia|purple)-\d+\b`)
	composeGradRe      = regexp.MustCompile(`\bBrush\.(?:linear|radial|sweep)Gradient\s*\(`)
	composeShadowRe    = regexp.MustCompile(`(?:shadowElevation\s*=\s*|\.shadow\s*\(\s*)(?:[89]|\d{2,})(?:\.\d+)?\.dp\b`)
	uiBuzzwordRe       = regexp.MustCompile(`(?i)\b(?:supercharg\w*|seamless(?:ly)?|elevat\w*\s+your|unleash\w*|harness\w*\s+the\s+power|next-generation|cutting-edge|revolutioni[sz]\w*|transform\w*\s+your|10x\s+your|unlock\w*\s+the\s+power)\b`)
	uiDeadControlRe    = regexp.MustCompile(`onClick\s*=\s*\{\s*(?:\(\s*\)\s*=>\s*\{\s*\})?\s*\}|href\s*=\s*\{?\s*["']#["']\s*\}?|(?i)["'<>][^"'<>]{0,20}\bcoming\s+soon\b|<[^>]*\bdisabled(?:\s*=\s*(?:true|\{\s*true\s*\}))?(?:\s|>|/)|\benabled\s*=\s*false\b`)
	uiAsyncStateRe     = regexp.MustCompile(`\b(?:useQuery|useSWR|collectAsState|collectAsStateWithLifecycle)\s*\(|\buseEffect\s*\([\s\S]{0,200}\bfetch\s*\(`)
	uiStateGuardCueRe  = regexp.MustCompile(`\b(?:isLoading|isPending|isError|isEmpty|Loading|ErrorState|EmptyState|UiState|skeleton|Skeleton)\b`)
	composeFloatFmtRe  = regexp.MustCompile(`Text\s*\([^)]*(?:\.toString\(\)|%\.\d*f)`)
	composeFiniteRe    = regexp.MustCompile(`\b(?:isFinite|isNaN|isInfinite)\b`)
	composeColorLitRe  = regexp.MustCompile(`\bColor\s*\(\s*0x[0-9A-Fa-f]{6,8}\b|\bColor\.(?:White|Black|Red|Green|Blue|Cyan|Magenta|Yellow|Gray|DarkGray|LightGray)\b`)
	composeUICueRe     = regexp.MustCompile(`@Composable\b|\b(?:Surface|Card|Text|Box|Row|Column|Scaffold|TopAppBar|NavigationBar|Icon|Button|Modifier)\b`)
	composeTextFieldRe = regexp.MustCompile(`\b(?:Outlined|Basic)?TextField\s*\(`)
	composeScrollRe    = regexp.MustCompile(`\b(?:verticalScroll|LazyColumn|LazyVerticalGrid|imePadding)\b`)
	composeScaffoldRe  = regexp.MustCompile(`\bScaffold\s*[({]`)
	composePadUseRe    = regexp.MustCompile(`\b(?:innerPadding|paddingValues|contentPadding|consumeWindowInsets|safeDrawingPadding)\b|\.padding\s*\(\s*it\s*\)`)
	composeFixedWRe    = regexp.MustCompile(`\.width\s*\(\s*\d+(?:\.\d+)?\.dp\s*\)`)
	composeTextRe      = regexp.MustCompile(`\bText\s*\(`)
	composeSmallSizeRe = regexp.MustCompile(`\.size\s*\(\s*(?:[1-3]?\d|4[0-7])(?:\.\d+)?\.dp\b`)
	composeClickRe     = regexp.MustCompile(`\.(?:clickable|combinedClickable)\b`)
	composeMinTouchRe  = regexp.MustCompile(`\b(?:minimumInteractiveComponentSize|sizeIn)\b`)
	composeNavItemRe   = regexp.MustCompile(`\b(?:NavigationBarItem|ShortNavigationBarItem)\s*\(`)
	composeNullDescRe  = regexp.MustCompile(`(?s)\b(?:Icon|Image)\s*\(.*?(?:,\s*null\b|contentDescription\s*=\s*null)`)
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
	"md-adr-many-decisions":         isADRDoc,
	"md-adr-no-cost":                isADRDoc,
	"md-rfc-no-ask":                 isRFCDoc,
	"test-ignored-no-reason":        func(u Unit) bool { return testSkipRe.MatchString(u.Text) },
	"test-over-mocked":              func(u Unit) bool { return isOverMockCandidate(u.Text) },
	"test-shared-state":             func(u Unit) bool { return testSharedStateRe.MatchString(u.Text) },
	"md-no-remediation":             func(u Unit) bool { return remediationHeadRe.MatchString(firstNonEmptyLine(u.Text)) },
	"md-packed-paragraph":           func(u Unit) bool { return isPackedParagraphCandidate(u.Text) },
	"unbounded-retry":               func(u Unit) bool { return retryRe.MatchString(u.Text) },
	"hand-rolled-stdlib":            func(u Unit) bool { return u.End-u.Start+1 >= 8 && handRolledStdlibRe.MatchString(u.Text) },
	"lint-config-weakened":          func(u Unit) bool { return lintConfigWeakRe.MatchString(u.Text) },
	"db-n-plus-one":                 func(u Unit) bool { return !isTestFilePath(u.File) && isDBNPlusOneCandidate(u.Text) },
	"tx-side-effect":                func(u Unit) bool { return dbTxRe.MatchString(u.Text) && txSideEffectRe.MatchString(u.Text) },
	"tx-outer-handle":               func(u Unit) bool { return isTxOuterHandleCandidate(u.Text) },
	"tx-check-then-act":             func(u Unit) bool { return isTxCheckThenActCandidate(u.Text) },
	"sql-duplicate-fact":            func(u Unit) bool { return isSQLDuplicateFactCandidate(u.Text) },
	"sql-unconstrained-polymorphic": func(u Unit) bool { return isSQLPolymorphicCandidate(u.Text) },
	"sql-dangerous-cascade":         func(u Unit) bool { return sqlCascadeRe.MatchString(u.Text + "\n" + u.Context) },
	"ui-slop-chrome":                isUISlopChromeCandidate,
	"ui-slop-copy":                  func(u Unit) bool { return !isTestFilePath(u.File) && isUIFilePath(u.File) && uiBuzzwordRe.MatchString(u.Text) },
	"ui-dead-control":               func(u Unit) bool { return !isTestFilePath(u.File) && !isStoryOrMockupPath(u.File) && isUIFilePath(u.File) && uiDeadControlRe.MatchString(u.Text) },
	"ui-missing-states":             isUIMissingStatesCandidate,
	"compose-hardcoded-color":       isComposeHardcodedColorCandidate,
	"compose-layout-clipping":       isComposeLayoutClippingCandidate,
	"compose-a11y-target":           isComposeA11yTargetCandidate,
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

func hasSQLRead(text string) bool {
	return dbReadCallRe.MatchString(text) || (sqlSelectRe.MatchString(text) && sqlFromRe.MatchString(text))
}

func hasSQLWrite(text string) bool {
	return dbWriteCallRe.MatchString(text) || sqlWriteRe.MatchString(text)
}

func isTestFilePath(filePath string) bool {
	origNorm := strings.ReplaceAll(filePath, "\\", "/")
	origBase := origNorm
	if _, after, ok := strings.CutLast(origNorm, "/"); ok {
		origBase = after
	}
	p := strings.ToLower(origNorm)
	base := strings.ToLower(origBase)
	dirPath := "/" + strings.TrimPrefix(p, "/")
	return strings.HasSuffix(base, "_test.go") ||
		strings.Contains(base, ".test.") ||
		strings.Contains(base, ".spec.") ||
		strings.HasPrefix(base, "test_") ||
		strings.HasSuffix(origBase, "Test.kt") ||
		strings.HasSuffix(origBase, "Tests.kt") ||
		strings.HasSuffix(base, "_test.kt") ||
		base == "test.kt" ||
		strings.Contains(dirPath, "/test/") ||
		strings.Contains(dirPath, "/tests/") ||
		strings.Contains(dirPath, "/androidtest/") ||
		strings.Contains(dirPath, "/__tests__/")
}

func isKotlinFilePath(filePath string) bool {
	return strings.HasSuffix(strings.ToLower(filePath), ".kt")
}

func isWebUIFilePath(filePath string) bool {
	p := strings.ToLower(filePath)
	return strings.HasSuffix(p, ".tsx") || strings.HasSuffix(p, ".jsx")
}

func isUIFilePath(filePath string) bool {
	return isWebUIFilePath(filePath) || isKotlinFilePath(filePath)
}

func isThemeOrPreviewPath(filePath string) bool {
	p := strings.ToLower(strings.ReplaceAll(filePath, "\\", "/"))
	return strings.Contains(p, "/theme/") || strings.HasSuffix(p, "theme.kt") || strings.HasSuffix(p, "color.kt") || strings.HasSuffix(p, "colors.kt") || strings.Contains(p, "preview")
}

func isStoryOrMockupPath(filePath string) bool {
	p := strings.ToLower(strings.ReplaceAll(filePath, "\\", "/"))
	return strings.Contains(p, ".stories.") || strings.Contains(p, "/stories/") || strings.Contains(p, "mockup")
}

func isUISlopChromeCandidate(u Unit) bool {
	if isTestFilePath(u.File) || isThemeOrPreviewPath(u.File) || !isUIFilePath(u.File) {
		return false
	}
	if isKotlinFilePath(u.File) {
		return composeGradRe.MatchString(u.Text) || composeShadowRe.MatchString(u.Text)
	}
	return uiLeftStripeRe.MatchString(u.Text) ||
		uiGradTextRe.MatchString(u.Text) ||
		uiPurpleGradRe.MatchString(u.Text) ||
		(uiGlassRe.MatchString(u.Text) && uiGlassBgRe.MatchString(u.Text))
}

func isUIMissingStatesCandidate(u Unit) bool {
	if isTestFilePath(u.File) || !isUIFilePath(u.File) {
		return false
	}
	if uiAsyncStateRe.MatchString(u.Text) && !uiStateGuardCueRe.MatchString(u.Text) {
		return true
	}
	return isKotlinFilePath(u.File) && composeFloatFmtRe.MatchString(u.Text) && !composeFiniteRe.MatchString(u.Text)
}

func isComposeHardcodedColorCandidate(u Unit) bool {
	if isTestFilePath(u.File) || isThemeOrPreviewPath(u.File) || !isKotlinFilePath(u.File) {
		return false
	}
	if strings.Contains(u.Text, "@Preview") {
		return false
	}
	return composeUICueRe.MatchString(u.Text) && composeColorLitRe.MatchString(u.Text)
}

func isComposeLayoutClippingCandidate(u Unit) bool {
	if isTestFilePath(u.File) || !isKotlinFilePath(u.File) {
		return false
	}
	if strings.Contains(u.Text, "Column") && len(composeTextFieldRe.FindAllStringIndex(u.Text, 3)) >= 3 && !composeScrollRe.MatchString(u.Text) {
		return true
	}
	if composeScaffoldRe.MatchString(u.Text) && !composePadUseRe.MatchString(u.Text) {
		return true
	}
	return composeFixedWRe.MatchString(u.Text) && composeTextRe.MatchString(u.Text)
}

func isComposeA11yTargetCandidate(u Unit) bool {
	if isTestFilePath(u.File) || !isKotlinFilePath(u.File) {
		return false
	}
	if composeClickRe.MatchString(u.Text) && composeSmallSizeRe.MatchString(u.Text) && !composeMinTouchRe.MatchString(u.Text) {
		return true
	}
	if len(composeNavItemRe.FindAllStringIndex(u.Text, 2)) >= 2 {
		return true
	}
	return composeClickRe.MatchString(u.Text) && composeNullDescRe.MatchString(u.Text)
}

func isDBNPlusOneCandidate(text string) bool {
	if !loopIterRe.MatchString(text) {
		return false
	}
	return dbCallRe.MatchString(text) || (sqlSelectRe.MatchString(text) && sqlFromRe.MatchString(text)) || sqlWriteRe.MatchString(text)
}

func isTxOuterHandleCandidate(text string) bool {
	if !dbTxRe.MatchString(text) {
		return false
	}
	return forEachAsyncRe.MatchString(text) || (dbOuterClientRe.MatchString(text) && dbTxVarRe.MatchString(text))
}

func isTxCheckThenActCandidate(text string) bool {
	return condBranchRe.MatchString(text) && hasSQLRead(text) && hasSQLWrite(text)
}

func isSQLDuplicateFactCandidate(text string) bool {
	return sqlDerivedColRe.MatchString(text) || (sqlBoolColRe.MatchString(text) && sqlTimeStatusColRe.MatchString(text))
}

func isSQLPolymorphicCandidate(text string) bool {
	if sqlPolyTypeRe.MatchString(text) && sqlIDColRe.MatchString(text) {
		return true
	}
	return countNullableFKCols(text) >= 2
}

func countNullableFKCols(stmt string) int {
	open := strings.IndexByte(stmt, '(')
	close := strings.LastIndexByte(stmt, ')')
	if open < 0 || close <= open {
		return 0
	}
	body := stmt[open+1 : close]
	count := 0
	for _, clause := range splitTopLevelCommas(body) {
		if sqlTableClauseRe.MatchString(clause) {
			continue
		}
		if sqlIDColRe.MatchString(clause) && !sqlNotNullOrPKRe.MatchString(clause) {
			count++
		}
	}
	return count
}

func splitTopLevelCommas(s string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	if start < len(s) {
		parts = append(parts, s[start:])
	}
	return parts
}
