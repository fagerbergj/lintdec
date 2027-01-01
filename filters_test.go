package main

import (
	"slices"
	"strings"
	"testing"
)

func TestRuleEligibleDeterministicFilters(t *testing.T) {
	longSingleLine := "// " + strings.Repeat("word ", 50)
	cases := []struct {
		rule string
		unit Unit
		want bool
	}{
		{"todo-no-owner", Unit{Kind: "Comment", Text: "// TODO: fix this"}, true},
		{"todo-no-owner", Unit{Kind: "Comment", Text: "// TODO."}, true},
		{"todo-no-owner", Unit{Kind: "Comment", Text: "// TODO! revisit"}, true},
		{"todo-no-owner", Unit{Kind: "Comment", Text: "// TODO, fix later"}, true},
		{"todo-no-owner", Unit{Kind: "Comment", Text: "// (fixme) later"}, true},
		{"todo-no-owner", Unit{Kind: "Comment", Text: "// FIXME(ENG-123) tighten"}, true},
		{"todo-no-owner", Unit{Kind: "Comment", Text: "// Omit todo-no-owner on first call."}, false},
		{"todo-no-owner", Unit{Kind: "Comment", Text: "// no-todo marker and todolist."}, false},
		{"todo-no-owner", Unit{Kind: "Comment", Text: "// Normal explanation comment."}, false},

		{"comment-long", Unit{Kind: "Comment", Start: 1, End: 2, Text: "// one\n// two"}, false},
		{"comment-long", Unit{Kind: "Comment", Start: 1, End: 3, Text: "// one\n// two\n// three"}, true},
		{"comment-long", Unit{Kind: "Comment", Start: 1, End: 1, Text: longSingleLine}, true},

		{"md-prose-list", Unit{Kind: "Paragraph", Text: "A single clear sentence with no list."}, false},
		{"md-prose-list", Unit{Kind: "Paragraph", Text: "Items are alpha, beta, and gamma."}, true},
		{"md-prose-list", Unit{Kind: "Paragraph", Text: "Items are alpha, beta and gamma."}, true},
		{"md-prose-list", Unit{Kind: "Paragraph", Text: "First do X; then do Y; finally do Z."}, true},
		{"md-prose-list", Unit{Kind: "Paragraph", Text: "Run make test and make lint and make docs."}, true},

		{"md-no-purpose", Unit{Kind: "Document", Text: "@AGENTS.md\n"}, false},
		{"md-no-purpose", Unit{Kind: "Document", Text: "# Title\n\nFirst paragraph.\n\nSecond paragraph."}, true},

		{"md-blames-reader", Unit{Kind: "Paragraph", Text: "The parser rejects malformed input."}, false},
		{"md-blames-reader", Unit{Kind: "Paragraph", Text: "You can run the CLI with --help to list commands."}, false},
		{"md-blames-reader", Unit{Kind: "Paragraph", Text: "You passed an invalid flag."}, true},
		{"md-blames-reader", Unit{Kind: "Paragraph", Text: "You forgot to set the token before starting."}, true},
		{"md-blames-reader", Unit{Kind: "Paragraph", Text: "You didn’t configure the host."}, true},
		{"md-blames-reader", Unit{Kind: "Paragraph", Text: "You should\nhave set the token."}, true},

		{"md-one-sided-alternatives", Unit{Kind: "Document", Text: "# Guide\n\nRun the command."}, false},
		{"md-one-sided-alternatives", Unit{Kind: "Document", File: "README.md", Text: "# CLI\n\nUse --json instead of --text for scripting options."}, false},
		{"md-one-sided-alternatives", Unit{Kind: "Document", Text: "# ADR\n\n## Alternatives considered\n\nSQLite."}, true},
		{"md-one-sided-alternatives", Unit{Kind: "Document", File: "docs/notes.md", Text: "# Cache\n\n  #### Alternatives considered\n\nSQLite."}, true},
		{"md-one-sided-alternatives", Unit{Kind: "Document", File: "docs/rfc-004.md", Text: "# Cache\n\nWe chose LRU instead of LFU."}, true},

		{"md-adr-no-cost", Unit{Kind: "Document", File: "README.md", Text: "# App\n\n## Install\n\nRun it."}, false},
		{"md-adr-no-cost", Unit{Kind: "Document", File: "docs/adr/001-db.md", Text: "# Use Postgres\n\nBody."}, true},
		{"md-adr-no-cost", Unit{Kind: "Document", File: "docs/001.md", Text: "# Use Postgres\n\n## Status\nAccepted\n\n## Consequences\nFast."}, true},

		{"md-rfc-no-ask", Unit{Kind: "Document", File: "README.md", Text: "# App\n\n## Usage\n\nRun it."}, false},
		{"md-rfc-no-ask", Unit{Kind: "Document", File: "docs/rfcs/004-cache.md", Text: "# Cache\n\nDetails."}, true},
		{"md-rfc-no-ask", Unit{Kind: "Document", File: "docs/cache.md", Text: "# Cache\n\n## Proposal\n\nAdd LRU."}, true},
		{"md-rfc-no-ask", Unit{Kind: "Document", File: "docs/cache.md", Text: "# Cache Eviction\n\n## Summary\n\n## Detailed design\n\nLRU."}, true},

		{"test-ignored-no-reason", Unit{Kind: "TestFunction", Text: "func TestA(t *testing.T) { t.Skip(\"x\") }"}, true},
		{"test-ignored-no-reason", Unit{Kind: "TestFunction", Text: "@Disabled\nfun check() {}"}, true},
		{"test-ignored-no-reason", Unit{Kind: "TestFunction", Text: "@pytest.mark.skipif(True, reason='x')\ndef test_a(): pass"}, true},
		{"test-ignored-no-reason", Unit{Kind: "TestFunction", Text: "def test_a():\n    pytest.skip('later')"}, true},
		{"test-ignored-no-reason", Unit{Kind: "TestFunction", Text: "@unittest.skipIf(True, 'x')\ndef test_a(self): pass"}, true},
		{"test-ignored-no-reason", Unit{Kind: "TestFunction", Text: "func TestExit(t *testing.T) { exit(0) }"}, false},

		{"test-over-mocked", Unit{Kind: "TestFunction", Text: "it('x', () => { const f = vi.fn(); expect(run(f)).toBe(2); })"}, false},
		{"test-over-mocked", Unit{Kind: "TestFunction", Text: "it('x', () => { const f = vi.fn(); run(f); expect(f).toHaveBeenCalled(); })"}, true},
		{"test-over-mocked", Unit{Kind: "TestFunction", Text: "it('x', () => { const f = vi.fn(); run(f); expect(f).toHaveBeenLastCalledWith('a'); })"}, true},
		{"test-over-mocked", Unit{Kind: "TestFunction", Text: "func TestGet(t *testing.T) { ctrl := gomock.NewController(t); m.EXPECT().Get(gomock.Any()).Return(\"v\", nil) }"}, true},
		{"test-over-mocked", Unit{Kind: "TestFunction", Text: "def test_x():\n    m = MagicMock()\n    m.assert_not_called()"}, true},
		{"test-over-mocked", Unit{Kind: "TestFunction", Text: "it('x', () => { const a = vi.fn(); const b = vi.fn(); const c = vi.spyOn(o, 'm'); })"}, true},
		{"test-over-mocked", Unit{Kind: "TestFunction", Text: "it('x', () => { expect(1+1).toBe(2); })"}, false},

		{"test-shared-state", Unit{Kind: "TestFunction", Text: "os.WriteFile(\"/tmp/a\", b, 0644)"}, true},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "os.WriteFile(\"testdata/handoff.json\", b, 0644)"}, true},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "fs.writeFileSync(\"./out.log\", data)"}, true},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "fs.writeFile(`./out.log`, data)"}, true},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "process.env.API_KEY = 'x'"}, true},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "process.env[\"FEATURE_X\"] = \"1\""}, true},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "delete process.env.API_KEY"}, true},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "os.environ[\"HOME\"] = \"/tmp/x\""}, true},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "os.environ[\"PATH\"] += \":/opt/bin\""}, true},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "del os.environ[\"HOME\"]"}, true},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "monkeypatch.setenv('A', '1')"}, false},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "const key = process.env.API_KEY"}, false},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "if (process.env.CI === 'true') return;"}, false},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "home = os.environ[\"HOME\"]"}, false},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "os.WriteFile(filepath.Join(t.TempDir(), \"a\"), b, 0644)"}, false},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "fs.writeFile(tmpdir, data)"}, false},
		{"test-shared-state", Unit{Kind: "TestFunction", Text: "if got := add(1, 2); got != 3 { t.Fatal(got) }"}, false},

		{"md-no-remediation", Unit{Kind: "Section", Text: "## Error 503 on startup\n\nLogs error."}, true},
		{"md-no-remediation", Unit{Kind: "Section", Text: "##### Known issues\n\nFails on arm64."}, true},
		{"md-no-remediation", Unit{Kind: "Section", Text: "## Installation\n\nRun npm ci."}, false},

		{"md-packed-paragraph", Unit{Kind: "Paragraph", Text: "Short paragraph. Only two brief sentences."}, false},
		{"md-packed-paragraph", Unit{Kind: "Paragraph", Text: strings.Repeat("word ", 60) + "end."}, false},
		{"md-packed-paragraph", Unit{Kind: "Paragraph", Text: strings.Repeat("word ", 30) + "first. Term " + strings.Repeat("term ", 29) + "second."}, true},

		{"unbounded-retry", Unit{Kind: "Function", Text: "func fetch() { for { resp, err := get(); if err == nil { return } } }"}, true},
		{"unbounded-retry", Unit{Kind: "Function", Text: "function poll() { for (;;) { check(); } }"}, true},
		{"unbounded-retry", Unit{Kind: "Function", Text: "fn poll() { loop { check(); } }"}, true},
		{"unbounded-retry", Unit{Kind: "Function", Text: "function call(maxRetries: number) { return retry(call); }"}, true},
		{"unbounded-retry", Unit{Kind: "Function", Text: "func add(a, b int) int { return a + b }"}, false},

		{"hand-rolled-stdlib", Unit{Kind: "Function", Start: 1, End: 12, Text: "function parseQueryString(raw) {\n  // manual split\n}"}, true},
		{"hand-rolled-stdlib", Unit{Kind: "Function", Start: 1, End: 4, Text: "function parseQueryString(raw) { return new URLSearchParams(raw); }"}, false},
		{"hand-rolled-stdlib", Unit{Kind: "Function", Start: 1, End: 15, Text: "function sumPrices(items) {\n  let n = 0;\n  return n;\n}"}, false},

		{"lint-config-weakened", Unit{Kind: "LintConfig", Text: `{"rules": {"no-unused-vars": "off"}}`}, true},
		{"lint-config-weakened", Unit{Kind: "LintConfig", Text: `{"rules": {"no-unused-vars": 0}}`}, true},
		{"lint-config-weakened", Unit{Kind: "LintConfig", Text: "severity: warning\n"}, true},
		{"lint-config-weakened", Unit{Kind: "LintConfig", Text: "disabled: [gosec]\n"}, true},
		{"lint-config-weakened", Unit{Kind: "LintConfig", Text: `{"rules": {"no-unused-vars": "error"}}`}, false},

		{"db-n-plus-one", Unit{Kind: "Function", Text: "async function load(ids) { return Promise.all(ids.map(id => prisma.user.findUnique({ where: { id } }))); }"}, true},
		{"db-n-plus-one", Unit{Kind: "Function", File: "store/users.go", Text: "func load(db *sql.DB, ids []int) { for _, id := range ids { db.QueryRow(\"SELECT name FROM users WHERE id=$1\", id) } }"}, true},
		{"db-n-plus-one", Unit{Kind: "Function", File: "store/users_test.go", Text: "func seed(db *sql.DB, ids []int) { for _, id := range ids { db.Exec(\"INSERT INTO users VALUES ($1)\", id) } }"}, false},
		{"db-n-plus-one", Unit{Kind: "Function", File: "tests/seed.ts", Text: "async function seed(ids) { for (const id of ids) { await prisma.user.create({ data: { id } }); } }"}, false},
		{"db-n-plus-one", Unit{Kind: "Function", File: "__tests__/seed.ts", Text: "async function seed(ids) { for (const id of ids) { await prisma.user.create({ data: { id } }); } }"}, false},
		{"db-n-plus-one", Unit{Kind: "Function", Text: "function doubleAll(xs) { return xs.map(x => x * 2); }"}, false},
		{"db-n-plus-one", Unit{Kind: "Function", Text: "async function getOne(id) { return prisma.user.findUnique({ where: { id } }); }"}, false},

		{"tx-side-effect", Unit{Kind: "Function", Text: "await db.transaction(async (tx) => { await tx.insert(orders); await stripe.charges.create({}); });"}, true},
		{"tx-side-effect", Unit{Kind: "Function", Text: "tx, _ := db.Begin(ctx); tx.Exec(\"UPDATE a SET x=1\"); http.Post(url, \"application/json\", nil); tx.Commit()"}, true},
		{"tx-side-effect", Unit{Kind: "Function", Text: "await db.transaction(async (tx) => { await tx.insert(orders); await tx.insert(outbox); });"}, false},
		{"tx-side-effect", Unit{Kind: "Function", Text: "async function notify(u) { await fetch('https://hooks.example.com'); }"}, false},

		{"tx-outer-handle", Unit{Kind: "Function", Text: "await prisma.$transaction(async (tx) => { await prisma.order.update({}); await tx.item.create({}); });"}, true},
		{"tx-outer-handle", Unit{Kind: "Function", Text: "tx, _ := db.Begin(); tx.Exec(\"UPDATE a SET x=1\"); db.Exec(\"INSERT INTO b VALUES (1)\"); tx.Commit()"}, true},
		{"tx-outer-handle", Unit{Kind: "Function", Text: "await db.transaction(async (tx) => { items.forEach(async (it) => { await tx.insert(it); }); });"}, true},
		{"tx-outer-handle", Unit{Kind: "Function", Text: "async function save(a) { return prisma.order.update({ where: { id: a } }); }"}, false},

		{"tx-check-then-act", Unit{Kind: "Function", Text: "const row = await db.queryRow('SELECT used_at FROM tokens WHERE id=$1', id); if (!row.used_at) { await db.exec('UPDATE tokens SET used_at=NOW() WHERE id=$1', id); }"}, true},
		{"tx-check-then-act", Unit{Kind: "Function", Text: "const u = await prisma.user.findUnique({ where: { id } }); if (u && u.balance >= amt) { await prisma.user.update({ where: { id }, data: { balance: u.balance - amt } }); }"}, true},
		{"tx-check-then-act", Unit{Kind: "Function", Text: "const u = await prisma.user.findUnique({ where: { email } }); if (!u) { await prisma.user.create({ data: { email } }); }"}, true},
		{"tx-check-then-act", Unit{Kind: "Function", Text: "const rows = await prisma.seat.findMany({ where: { eventId } }); if (rows.length < cap) { await prisma.seat.upsert({ where: { id }, create: {}, update: {} }); }"}, true},
		{"tx-check-then-act", Unit{Kind: "Function", Text: "const u = await prisma.user.findUnique({ where: { id } }); if (!u) return null; return u.name;"}, false},

		{"sql-duplicate-fact", Unit{Kind: "SQLTable", Text: "CREATE TABLE order_items (unit_price_cents BIGINT, quantity INT, total_cents BIGINT);"}, true},
		{"sql-duplicate-fact", Unit{Kind: "SQLTable", Text: "CREATE TABLE users (id BIGINT PRIMARY KEY, is_verified BOOLEAN NOT NULL, verified_at TIMESTAMPTZ);"}, true},
		{"sql-duplicate-fact", Unit{Kind: "SQLTable", Text: "CREATE TABLE users (id BIGINT PRIMARY KEY, email TEXT NOT NULL, created_at TIMESTAMPTZ NOT NULL);"}, false},

		{"sql-unconstrained-polymorphic", Unit{Kind: "SQLTable", Text: "CREATE TABLE comments (id BIGINT PRIMARY KEY, target_type TEXT NOT NULL, target_id BIGINT NOT NULL);"}, true},
		{"sql-unconstrained-polymorphic", Unit{Kind: "SQLTable", Text: "CREATE TABLE files (id BIGINT PRIMARY KEY, post_id BIGINT REFERENCES posts(id), comment_id BIGINT REFERENCES comments(id));"}, true},
		{"sql-unconstrained-polymorphic", Unit{Kind: "SQLTable", Text: "CREATE TABLE order_items (id BIGINT PRIMARY KEY, order_id BIGINT NOT NULL REFERENCES orders(id), product_id BIGINT NOT NULL REFERENCES products(id));"}, false},

		{"sql-dangerous-cascade", Unit{Kind: "SQLTable", Text: "CREATE TABLE invoices (id BIGINT PRIMARY KEY, user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE);"}, true},
		{"sql-dangerous-cascade", Unit{Kind: "SQLTable", Text: "CREATE TABLE invoices (id BIGINT PRIMARY KEY, user_id BIGINT NOT NULL);", Context: "RELATED STATEMENTS IN THIS FILE:\nALTER TABLE invoices ADD CONSTRAINT fk_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;"}, true},
		{"sql-dangerous-cascade", Unit{Kind: "SQLTable", Text: "CREATE TABLE invoices (id BIGINT PRIMARY KEY, user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT);"}, false},

		{"ui-slop-chrome", Unit{Kind: "Function", File: "web/Card.tsx", Text: "function Card() { return <div className=\"border-l-4 border-indigo-500 p-4\">Hi</div>; }"}, true},
		{"ui-slop-chrome", Unit{Kind: "Function", File: "web/Card.tsx", Text: "function Card() { return <div className=\"border-l-[2px] border-indigo-500 p-4\">Hi</div>; }"}, true},
		{"ui-slop-chrome", Unit{Kind: "Function", File: "web/Glass.tsx", Text: "function Card() { return <div className=\"backdrop-blur bg-white p-4\">Hi</div>; }"}, true},
		{"ui-slop-chrome", Unit{Kind: "Function", File: "web/Hero.tsx", Text: "function Hero() { return <h1 className=\"bg-gradient-to-r from-indigo-500 to-cyan-400 bg-clip-text\">App</h1>; }"}, true},
		{"ui-slop-chrome", Unit{Kind: "Function", File: "web/Card.tsx", Text: "function Card() { return <div className=\"rounded-2xl border border-line bg-surface p-4\">Hi</div>; }"}, false},
		{"ui-slop-chrome", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Composable fun HomeCard() { Surface(shadowElevation = 12.dp) { Text(\"Hi\") } }"}, true},
		{"ui-slop-chrome", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Composable fun Badge() { Box(Modifier.background(Brush.sweepGradient(listOf(a, b)))) }"}, true},
		{"ui-slop-chrome", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Composable fun HomeCard() { Surface(tonalElevation = 2.dp) { Text(\"Hi\") } }"}, false},

		{"ui-slop-copy", Unit{Kind: "Function", File: "web/Hero.tsx", Text: "function Hero() { return <h1>Supercharging your workflow seamlessly</h1>; }"}, true},
		{"ui-slop-copy", Unit{Kind: "Function", File: "app/Latest.kt", Text: "@Composable fun Latest() { Text(\"Supercharge your night\") }"}, true},
		{"ui-slop-copy", Unit{Kind: "Function", File: "app/Contest.kt", Text: "@Composable fun Contest() { Text(\"Unleash the power\") }"}, true},
		{"ui-slop-copy", Unit{Kind: "Function", File: "web/Hero.tsx", Text: "function Hero() { return <h1>Track nightly drinks and BAC</h1>; }"}, false},

		{"ui-dead-control", Unit{Kind: "Function", File: "web/Bar.tsx", Text: "function Bar() { return <button onClick={() => {}}>Save</button>; }"}, true},
		{"ui-dead-control", Unit{Kind: "Function", File: "web/Bar.tsx", Text: "function Bar() { return <button disabled>Save</button>; }"}, true},
		{"ui-dead-control", Unit{Kind: "Function", File: "web/Bar.tsx", Text: "function Bar() { return <a href={'#'}>More</a>; }"}, true},
		{"ui-dead-control", Unit{Kind: "Function", File: "app/LogScreen.kt", Text: "@Composable fun Chip() { FilterChip(selected = false, onClick = {}, label = { Text(\"Today\") }) }"}, true},
		{"ui-dead-control", Unit{Kind: "Function", File: "app/LogScreen.kt", Text: "@Composable fun Field() { OutlinedTextField(value = \"\", onValueChange = {}, enabled = false) }"}, true},
		{"ui-dead-control", Unit{Kind: "Function", File: "web/Bar.stories.tsx", Text: "export function Story() { return <button onClick={() => {}}>Save</button>; }"}, false},
		{"ui-dead-control", Unit{Kind: "Function", File: "web/Bar.tsx", Text: "function Bar({ onSave }) { return <button onClick={onSave}>Save</button>; }"}, false},

		{"ui-missing-states", Unit{Kind: "Function", File: "web/List.tsx", Text: "function List() { const { data, error } = useQuery('items', load); return <ul>{data.map(x => <li key={x}>{x}</li>)}</ul>; }"}, true},
		{"ui-missing-states", Unit{Kind: "Function", File: "web/List.tsx", Text: "function List() { const { data, isLoading, isError } = useQuery('items', load); if (isLoading) return <p>Loading</p>; if (isError) return <p>Err</p>; return <ul/>; }"}, false},
		{"ui-missing-states", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Composable fun Bac(bac: Double) { Text(String.format(\"%.2f\", bac)) }"}, true},
		{"ui-missing-states", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Composable fun Bac(bac: Double) { val safe = if (bac.isFinite()) bac else 0.0; Text(String.format(\"%.2f\", safe)) }"}, false},

		{"compose-hardcoded-color", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Composable fun Banner() { Surface(color = Color(0xFF40C4FF)) { Text(\"Hi\", color = Color.White) } }"}, true},
		{"compose-hardcoded-color", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Composable fun Banner() { Surface(color = Color(0xFF40C4FF.toInt())) { Text(\"Hi\") } }"}, true},
		{"compose-hardcoded-color", Unit{Kind: "Function", File: "app/ui/theme/Theme.kt", Text: "val Light = lightColorScheme(primary = Color(0xFF2F5BE0))"}, false},
		{"compose-hardcoded-color", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Preview @Composable fun BannerPreview() { Surface(color = Color.White) {} }"}, false},
		{"compose-hardcoded-color", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Composable fun Banner() { Surface(color = MaterialTheme.colorScheme.surfaceContainer) { Text(\"Hi\") } }"}, false},

		{"compose-layout-clipping", Unit{Kind: "Function", File: "app/AddDrinkScreen.kt", Text: "@Composable fun Form() { Column { OutlinedTextField(\"\", {}); OutlinedTextField(\"\", {}); OutlinedTextField(\"\", {}) } }"}, true},
		{"compose-layout-clipping", Unit{Kind: "Function", File: "app/AddDrinkScreen.kt", Text: "@Composable fun Form() { Column(Modifier.verticalScroll(rememberScrollState()).imePadding()) { OutlinedTextField(\"\", {}); OutlinedTextField(\"\", {}); OutlinedTextField(\"\", {}) } }"}, false},
		{"compose-layout-clipping", Unit{Kind: "Function", File: "app/MainScreen.kt", Text: "@Composable fun Main() { Scaffold { Column { Text(\"Hi\") } } }"}, true},
		{"compose-layout-clipping", Unit{Kind: "Function", File: "app/MainScreen.kt", Text: "@Composable fun Main() { Scaffold { innerPadding -> Column(Modifier.padding(innerPadding)) { Text(\"Hi\") } } }"}, false},

		{"compose-a11y-target", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Composable fun TinyBtn() { Box(Modifier.size(24.dp).clickable { go() }) { Icon(Icons.Default.Add, contentDescription = null) } }"}, true},
		{"compose-a11y-target", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Composable fun IconBtn() { Box(Modifier.clickable { go() }) { Icon(Icons.Default.Add, null) } }"}, true},
		{"compose-a11y-target", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Composable fun ImgBtn() { Box(Modifier.clickable { go() }) { Image(painter = painterResource(R.drawable.x), contentDescription = null) } }"}, true},
		{"compose-a11y-target", Unit{Kind: "Function", File: "app/HomeScreen.kt", Text: "@Composable fun GoodBtn() { IconButton(onClick = { go() }) { Icon(Icons.Default.Add, contentDescription = \"Add drink\") } }"}, false},
		{"compose-a11y-target", Unit{Kind: "Function", File: "app/NavBar.kt", Text: "@Composable fun Nav() { NavigationBar { NavigationBarItem(selected = true, onClick = {}, icon = { Icon(Icons.Default.Person, null) }); NavigationBarItem(selected = false, onClick = {}, icon = { Icon(Icons.Default.Person, null) }) } }"}, true},
	}
	for _, c := range cases {
		r, ok := findRule(c.rule)
		if !ok {
			t.Fatalf("unknown rule %q", c.rule)
		}
		if got := ruleEligible(r, c.unit); got != c.want {
			t.Errorf("%s on %q (%s:%d-%d) = %v, want %v", c.rule, c.unit.Text, c.unit.File, c.unit.Start, c.unit.End, got, c.want)
		}
	}
}

func TestEveryFilterMapsToKnownRule(t *testing.T) {
	for id := range ruleFilters {
		if _, ok := findRule(id); !ok {
			t.Errorf("ruleFilters has entry for unknown rule %q", id)
		}
	}
	for id := range ruleVetoes {
		if _, ok := findRule(id); !ok {
			t.Errorf("ruleVetoes has entry for unknown rule %q", id)
		}
	}
	for id := range ruleFloors {
		if _, ok := findRule(id); !ok {
			t.Errorf("ruleFloors has entry for unknown rule %q", id)
		}
	}
	for id := range defaultOff {
		if _, ok := findRule(id); !ok {
			t.Errorf("defaultOff has entry for unknown rule %q", id)
		}
	}
}

func TestDefaultOnRulesAreFilteredOrNarrow(t *testing.T) {
	narrow := map[string]bool{
		"Comment": true, "Directive": true, "Interface": true, "TestFunction": true,
		"ActorVerb": true, "WordyPhrase": true, "MixedList": true, "LintConfig": true,
	}
	for _, r := range rules {
		if defaultOff[r.ID] {
			continue
		}
		_, filtered := ruleFilters[r.ID]
		if !filtered && !slices.ContainsFunc(r.Kinds, func(k string) bool { return narrow[k] }) {
			t.Errorf("%s is default-on with no pre-filter and broad kinds %v", r.ID, r.Kinds)
		}
	}
}

func TestBuildJobsSkipsIneligibleRules(t *testing.T) {
	long, ok := findRule("comment-long")
	if !ok {
		t.Fatal("missing comment-long rule")
	}
	u := Unit{Kind: "Comment", File: "a.go", Start: 3, End: 4, Text: "// one\n// two"}
	if js := buildJobs(u, []Rule{long}, []string{"", "", "// one", "// two"}); js != nil {
		t.Errorf("a 2-line comment must skip comment-long: %+v", js)
	}
	lcRule, _ := findRule("lint-config-weakened")
	retryRule, _ := findRule("unbounded-retry")
	stdlibRule, _ := findRule("hand-rolled-stdlib")
	if js := buildJobs(Unit{Kind: "Function", Start: 1, End: 10, Text: "func add(a, b int) int { return a + b }"}, []Rule{retryRule, stdlibRule}, nil); js != nil {
		t.Errorf("clean function must skip retry and stdlib rules: %+v", js)
	}
	// Oversized LintConfig (>200 lines) must bypass digestFor so deep off/ignore entries stay visible.
	lines := make([]string, 230)
	for i := range lines {
		lines[i] = "  # padding"
	}
	lines[220] = `  "no-unused-vars": "off"`
	big := Unit{Kind: "LintConfig", File: "eslint.config.mjs", Start: 1, End: len(lines), Text: strings.Join(lines, "\n")}
	js := buildJobs(big, []Rule{lcRule}, lines)
	if len(js) != 1 || !strings.Contains(js[0].unit.Text, `"no-unused-vars": "off"`) {
		t.Fatalf("oversized LintConfig must stay raw in buildJobs, got: %+v", js)
	}
	packedRule, _ := findRule("md-packed-paragraph")
	if js := buildJobs(Unit{Kind: "Paragraph", File: "README.md", Start: 1, End: 1, Text: "Short paragraph. Two brief sentences."}, []Rule{packedRule}, nil); js != nil {
		t.Errorf("short paragraph must skip md-packed-paragraph: %+v", js)
	}
	nPlusOne, _ := findRule("db-n-plus-one")
	txSideEffect, _ := findRule("tx-side-effect")
	txOuter, _ := findRule("tx-outer-handle")
	txCTA, _ := findRule("tx-check-then-act")
	if js := buildJobs(Unit{Kind: "Function", File: "math.ts", Start: 1, End: 5, Text: "function sum(xs: number[]) { return xs.reduce((a, b) => a + b, 0); }"}, []Rule{nPlusOne, txSideEffect, txOuter, txCTA}, nil); js != nil {
		t.Errorf("pure arithmetic function must skip all db/tx rules: %+v", js)
	}
	sqlDup, _ := findRule("sql-duplicate-fact")
	sqlPoly, _ := findRule("sql-unconstrained-polymorphic")
	sqlCascade, _ := findRule("sql-dangerous-cascade")
	cleanTbl := Unit{Kind: "SQLTable", File: "schema.sql", Start: 1, End: 4, Text: "CREATE TABLE users (\n  id BIGINT PRIMARY KEY,\n  email TEXT NOT NULL\n);"}
	if js := buildJobs(cleanTbl, []Rule{sqlDup, sqlPoly, sqlCascade}, nil); js != nil {
		t.Errorf("clean SQLTable must skip all sql-* rules: %+v", js)
	}
}
