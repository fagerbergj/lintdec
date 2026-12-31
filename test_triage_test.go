package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLoadCoverageReportValidation(t *testing.T) {
	dir := t.TempDir()

	valid := filepath.Join(dir, "cov.json")
	writeTestFile(t, valid, `{
		"version": 1,
		"root": "/repo",
		"tests": [
			{
				"file": "pkg\\a.test.ts",
				"name": "works",
				"line": 10,
				"covered": {
					"pkg\\src\\a.ts": {"lines": [1, 2, 2], "branches": ["1:0", "1:0"]}
				}
			}
		]
	}`)
	rep, err := loadCoverageReport(valid)
	if err != nil {
		t.Fatalf("load valid report: %v", err)
	}
	if rep.Version != 1 || rep.Root != "/repo" || len(rep.Tests) != 1 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if rep.Tests[0].ID != "pkg/a.test.ts::works" || rep.Tests[0].File != "pkg/a.test.ts" {
		t.Fatalf("expected normalized file and synthesized ID, got %+v", rep.Tests[0])
	}
	if _, ok := rep.Tests[0].Covered["pkg/src/a.ts"]; !ok {
		t.Fatalf("expected normalized covered key, got %+v", rep.Tests[0].Covered)
	}

	badVer := filepath.Join(dir, "badver.json")
	writeTestFile(t, badVer, `{"version": 2, "tests": []}`)
	if _, err := loadCoverageReport(badVer); err == nil {
		t.Fatal("expected error for unsupported version 2")
	}

	badJSON := filepath.Join(dir, "bad.json")
	writeTestFile(t, badJSON, `{not json`)
	if _, err := loadCoverageReport(badJSON); err == nil {
		t.Fatal("expected error for malformed JSON")
	}
}

func TestFindTriageCandidatesUniqueOverlapAndLineFallback(t *testing.T) {
	// Branches omitted -> falls back to lines.
	tests := []TestCoverage{
		{
			ID: "a::big", File: "a.test.ts", Name: "big", Line: 10, EndLine: 25,
			Covered: map[string]FileCoverage{"src/a.ts": {Lines: []int{1, 2, 3, 4, 5}}},
		},
		{
			ID: "a::sub", File: "a.test.ts", Name: "sub", Line: 30, EndLine: 40,
			Covered: map[string]FileCoverage{"src/a.ts": {Lines: []int{1, 2, 3}}},
		},
		{
			ID: "a::unique", File: "a.test.ts", Name: "unique", Line: 45, EndLine: 55,
			Covered: map[string]FileCoverage{"src/a.ts": {Lines: []int{1, 2, 99}}},
		},
		{
			ID: "a::empty", File: "a.test.ts", Name: "empty", Line: 60, EndLine: 65,
			Covered: map[string]FileCoverage{},
		},
	}

	cands, stats := findTriageCandidates(tests, 0.90, 0, false, nil)
	if stats.unitKind != "lines" {
		t.Fatalf("want unitKind=lines, got %q", stats.unitKind)
	}
	if stats.skippedZero != 1 {
		t.Fatalf("want 1 zero-coverage skipped, got %d", stats.skippedZero)
	}
	if len(cands) != 1 {
		t.Fatalf("want 1 candidate, got %d: %+v", len(cands), cands)
	}
	c := cands[0]
	if c.target.ID != "a::sub" || c.peer.ID != "a::big" {
		t.Fatalf("unexpected candidate pair: target=%s peer=%s", c.target.ID, c.peer.ID)
	}
	if c.uniqueUnits != 0 || c.totalUnits != 3 || c.sharedUnits != 3 || c.overlap != 1.0 {
		t.Fatalf("unexpected metrics: %+v", c)
	}

	// Raising maxUnique=1 and lowering minOverlap=0.65 should also include a::unique (2/3 overlap, 1 unique).
	cands2, _ := findTriageCandidates(tests, 0.65, 1, false, nil)
	if len(cands2) != 2 {
		t.Fatalf("want 2 candidates with maxUnique=1 minOverlap=0.65, got %d", len(cands2))
	}
}

func TestFindTriageCandidatesLinesAndBranchesUnion(t *testing.T) {
	// Same lines covered, but different branch hit -> 1 unique branch -> skipped when maxUnique=0.
	tests := []TestCoverage{
		{
			ID: "a::t1", File: "a.test.ts", Name: "t1", Line: 10,
			Covered: map[string]FileCoverage{"src/a.ts": {Lines: []int{10, 11}, Branches: []string{"10:0", "11:0"}}},
		},
		{
			ID: "a::t2", File: "a.test.ts", Name: "t2", Line: 20,
			Covered: map[string]FileCoverage{"src/a.ts": {Lines: []int{10, 11}, Branches: []string{"10:0", "11:1"}}},
		},
	}
	cands, stats := findTriageCandidates(tests, 0.90, 0, false, nil)
	if stats.unitKind != "lines+branches" {
		t.Fatalf("want unitKind=lines+branches, got %q", stats.unitKind)
	}
	if len(cands) != 0 {
		t.Fatalf("distinct branches must not be flagged as 0-unique candidates: %+v", cands)
	}

	// Same branches covered, but target hits a unique branchless line (e.g. a command handler) -> skipped.
	lineUnique := []TestCoverage{
		{
			ID: "b::show", File: "b.test.ts", Name: "show", Line: 10,
			Covered: map[string]FileCoverage{"src/cli.ts": {Lines: []int{1, 2, 10}, Branches: []string{"1:0"}}},
		},
		{
			ID: "b::agents", File: "b.test.ts", Name: "agents", Line: 20,
			Covered: map[string]FileCoverage{"src/cli.ts": {Lines: []int{1, 2, 42}, Branches: []string{"1:0"}}},
		},
	}
	cands2, _ := findTriageCandidates(lineUnique, 0.90, 0, false, nil)
	if len(cands2) != 0 {
		t.Fatalf("unique line with shared branches must not be flagged as 0-unique: %+v", cands2)
	}
}

func TestApplyMinConfidenceDowngradesUncertainVerdicts(t *testing.T) {
	rs := []TriageResult{
		{Decision: "delete", Confidence: 0.72},
		{Decision: "delete", Confidence: 0.31},
		{Decision: "merge", Confidence: 0.49},
		{Decision: "merge", Confidence: 0.50},
		{Decision: "keep", Confidence: 0.20},
	}
	applyMinConfidence(rs, 0.50)
	if rs[0].Decision != "delete" || rs[0].RawDecision != "" {
		t.Fatalf("confident delete changed: %+v", rs[0])
	}
	if rs[1].Decision != "keep" || rs[1].RawDecision != "delete" {
		t.Fatalf("uncertain delete should downgrade to keep: %+v", rs[1])
	}
	if rs[2].Decision != "keep" || rs[2].RawDecision != "merge" {
		t.Fatalf("uncertain merge should downgrade to keep: %+v", rs[2])
	}
	if rs[3].Decision != "merge" || rs[3].RawDecision != "" {
		t.Fatalf("boundary confidence merge changed: %+v", rs[3])
	}
	if rs[4].Decision != "keep" || rs[4].RawDecision != "" {
		t.Fatalf("keep verdict changed: %+v", rs[4])
	}
}

func TestSymmetricTieBreakingNeverFlagsBothIdenticalTests(t *testing.T) {
	// Three tests with identical branch coverage at lines 10, 20, 30.
	cov := map[string]FileCoverage{"src/x.ts": {Lines: []int{1, 2}, Branches: []string{"1:0", "2:1"}}}
	tests := []TestCoverage{
		{ID: "x::third", File: "x.test.ts", Name: "third", Line: 30, Covered: cov},
		{ID: "x::first", File: "x.test.ts", Name: "first", Line: 10, Covered: cov},
		{ID: "x::second", File: "x.test.ts", Name: "second", Line: 20, Covered: cov},
	}
	cands, _ := findTriageCandidates(tests, 0.90, 0, false, nil)
	if len(cands) != 2 {
		t.Fatalf("want exactly 2 candidates from 3 identical tests (keeping anchor), got %d: %+v", len(cands), cands)
	}
	for _, c := range cands {
		if c.target.ID == "x::first" {
			t.Fatalf("anchor test at earliest line must never be flagged as candidate: %+v", c)
		}
		if c.peer.ID != "x::first" {
			t.Fatalf("expected canonical earlier peer x::first, got %s for target %s", c.peer.ID, c.target.ID)
		}
	}

	// Mutual near-tie (9/10 overlap both ways) with smaller vs larger: smaller is candidate, larger is peer.
	mutual := []TestCoverage{
		{
			ID: "x::small", File: "x.test.ts", Name: "small", Line: 10,
			Covered: map[string]FileCoverage{"src/x.ts": {Branches: []string{"1:0", "2:0", "3:0", "4:0", "5:0", "6:0", "7:0", "8:0", "9:0"}}},
		},
		{
			ID: "x::large", File: "x.test.ts", Name: "large", Line: 20,
			Covered: map[string]FileCoverage{"src/x.ts": {Branches: []string{"1:0", "2:0", "3:0", "4:0", "5:0", "6:0", "7:0", "8:0", "9:0", "10:0"}}},
		},
		{
			ID: "x::extra", File: "x.test.ts", Name: "extra", Line: 30,
			Covered: map[string]FileCoverage{"src/x.ts": {Branches: []string{"10:0", "99:0"}}},
		},
	}
	cands2, _ := findTriageCandidates(mutual, 0.90, 0, false, nil)
	if len(cands2) != 1 || cands2[0].target.ID != "x::small" || cands2[0].peer.ID != "x::large" {
		t.Fatalf("expected only smaller subset to be triaged against larger peer, got %+v", cands2)
	}
}

func TestSameSpanTestsSkipEachOtherAsPeers(t *testing.T) {
	cov := map[string]FileCoverage{"src/x.ts": {Lines: []int{1, 2, 3}, Branches: []string{"1:0", "2:0"}}}
	rowsOnly := []TestCoverage{
		{ID: "x::row1", File: "x.test.ts", Name: "table row 1", Line: 10, EndLine: 20, Covered: cov},
		{ID: "x::row2", File: "x.test.ts", Name: "table row 2", Line: 10, EndLine: 20, Covered: cov},
	}
	cands, stats := findTriageCandidates(rowsOnly, 0.90, 0, false, nil)
	if len(cands) != 0 {
		t.Fatalf("same-span parameterized rows must not match each other as peers, got %+v", cands)
	}
	if stats.skippedUnique != 2 {
		t.Fatalf("expected 2 skipped when no distinct peer exists, got %d", stats.skippedUnique)
	}

	withDistinct := []TestCoverage{
		rowsOnly[0],
		rowsOnly[1],
		{
			ID: "x::other", File: "x.test.ts", Name: "distinct test", Line: 30, EndLine: 45,
			Covered: map[string]FileCoverage{"src/x.ts": {Lines: []int{1, 2, 3, 4}, Branches: []string{"1:0", "2:0", "4:0"}}},
		},
	}
	cands2, _ := findTriageCandidates(withDistinct, 0.90, 0, false, nil)
	if len(cands2) != 2 {
		t.Fatalf("expected both parameterized rows to match distinct peer, got %d: %+v", len(cands2), cands2)
	}
	for _, c := range cands2 {
		if c.peer.ID != "x::other" {
			t.Fatalf("expected distinct peer x::other for %s, got %s", c.target.ID, c.peer.ID)
		}
	}
}

func TestCrossFileVsSameFileScoping(t *testing.T) {
	tests := []TestCoverage{
		{
			ID: "int::all", File: "integration.test.ts", Name: "full flow", Line: 5,
			Covered: map[string]FileCoverage{"src/a.ts": {Branches: []string{"1:0", "2:0", "3:0"}}},
		},
		{
			ID: "unit::a", File: "unit.test.ts", Name: "unit a", Line: 10,
			Covered: map[string]FileCoverage{"src/a.ts": {Branches: []string{"1:0", "2:0"}}},
		},
	}

	sameFile, _ := findTriageCandidates(tests, 0.90, 0, false, nil)
	if len(sameFile) != 0 {
		t.Fatalf("same-file default must not match cross-file integration peer, got %+v", sameFile)
	}
	crossFile, _ := findTriageCandidates(tests, 0.90, 0, true, nil)
	if len(crossFile) != 1 || crossFile[0].target.ID != "unit::a" || crossFile[0].peer.ID != "int::all" {
		t.Fatalf("cross-file should match unit::a against int::all, got %+v", crossFile)
	}
}

func TestDiffModeTriageTargetsAndUntouchedPeers(t *testing.T) {
	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
			// Host git config (commit signing, templates, default branches) must
			// not change what a fixture repo looks like.
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-b", "main")
	testFile := filepath.Join(repo, "a.test.ts")
	writeTestFile(t, testFile, strings.Join([]string{
		`import { add } from "./a";`,
		``,
		`test("existing test", () => {`,
		`  expect(add(1, 2)).toBe(3);`,
		`});`,
	}, "\n")+"\n")
	runGit("add", ".")
	runGit("commit", "-m", "base")

	// Add a new duplicate test ABOVE the existing test (earlier line!) in working tree.
	writeTestFile(t, testFile, strings.Join([]string{
		`import { add } from "./a";`,
		``,
		`test("new duplicate test", () => {`,
		`  expect(add(1, 2)).toBe(3);`,
		`});`,
		``,
		`test("existing test", () => {`,
		`  expect(add(1, 2)).toBe(3);`,
		`});`,
	}, "\n")+"\n")

	cov := map[string]FileCoverage{"a.ts": {Branches: []string{"1:0", "2:0"}}}
	tests := []TestCoverage{
		{ID: "a::new", File: "a.test.ts", Name: "new duplicate test", Line: 3, EndLine: 5, Covered: cov},
		{ID: "a::existing", File: "a.test.ts", Name: "existing test", Line: 7, EndLine: 9, Covered: cov},
	}
	store := newSourceStore(repo)
	diffTargets, err := resolveTriageDiffTargets(repo, "main", tests, store)
	if err != nil {
		t.Fatalf("resolveTriageDiffTargets: %v", err)
	}
	if !diffTargets[0] || diffTargets[1] {
		t.Fatalf("want only newly added test touched, got %+v", diffTargets)
	}
	cands, _ := findTriageCandidates(tests, 0.90, 0, false, diffTargets)
	if len(cands) != 1 || cands[0].target.ID != "a::new" || cands[0].peer.ID != "a::existing" {
		t.Fatalf("diff mode should triage touched test against untouched baseline peer, got %+v", cands)
	}
}

func TestEndLineLocationAndProductionHunkSlicingAndCap(t *testing.T) {
	dir := t.TempDir()
	testPath := filepath.Join(dir, "tools.test.ts")
	writeTestFile(t, testPath, strings.Join([]string{
		`import { compute } from "./tools";`,
		``,
		`it("peer test", () => {`,
		`  const res = compute(1);`,
		`  expect(res).toBe(2);`,
		`});`,
		``,
		`it("target test", () => {`,
		`  const res = compute(1);`,
		`  expect(res).toBe(2);`,
		`});`,
	}, "\n")+"\n")

	var prodLines []string
	for i := 1; i <= 40; i++ {
		prodLines = append(prodLines, fmt.Sprintf("export const line%d = %d;", i, i))
	}
	writeTestFile(t, filepath.Join(dir, "tools.ts"), strings.Join(prodLines, "\n")+"\n")

	store := newSourceStore(dir)
	// Omit endLine on both tests to verify treeSplit.go locates their full bodies.
	target := TestCoverage{
		ID: "tools::target", File: "tools.test.ts", Name: "target test", Line: 8, EndLine: 0,
		Covered: map[string]FileCoverage{
			"tools.ts": {Lines: []int{5, 6, 8, 25}, Branches: []string{"5:0", "6:0", "8:0", "25:0"}},
		},
	}
	peer := TestCoverage{
		ID: "tools::peer", File: "tools.test.ts", Name: "peer test", Line: 3, EndLine: 0,
		Covered: target.Covered,
	}
	ts, te := store.testRange(target)
	ps, pe := store.testRange(peer)
	if ts != 8 || te != 11 {
		t.Fatalf("expected target range 8-11 via treeSplit, got %d-%d", ts, te)
	}
	if ps != 3 || pe != 6 {
		t.Fatalf("expected peer range 3-6 via treeSplit, got %d-%d", ps, pe)
	}

	cand := triageCandidate{
		target: target, peer: peer,
		targetStart: ts, targetEnd: te,
		peerStart: ps, peerEnd: pe,
		uniqueUnits: 0, totalUnits: 4, sharedUnits: 4, overlap: 1.0, unitKind: "branches",
	}
	prompt := buildTriagePrompt(cand, store)
	for _, want := range []string{
		"=== TARGET TEST ===",
		"=== OVERLAPPING TEST ===",
		"=== COVERED PRODUCTION LINES ===",
		"0/4 unique branches, 100% overlap",
		"--- tools.ts (lines 4-9) ---",
		"--- tools.ts (lines 24-26) ---",
		"*    5 | export const line5 = 5;",
		"     4 | export const line4 = 4;",
		"     7 | export const line7 = 7;",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}

	// Verify huge production file is capped cleanly under triageMaxPromptChars (~6000 tokens).
	var huge []string
	var covLines []int
	for i := 1; i <= 1000; i++ {
		huge = append(huge, fmt.Sprintf("const statement_%04d = %q;", i, strings.Repeat("x", 60)))
		covLines = append(covLines, i)
	}
	writeTestFile(t, filepath.Join(dir, "huge.ts"), strings.Join(huge, "\n")+"\n")
	cand.target.Covered = map[string]FileCoverage{"huge.ts": {Lines: covLines}}
	capped := buildTriagePrompt(cand, newSourceStore(dir))
	if len(capped) > triageMaxPromptChars+256 {
		t.Fatalf("capped prompt too large: %d bytes (limit %d)", len(capped), triageMaxPromptChars)
	}
	if !strings.Contains(capped, "truncated") {
		t.Fatalf("expected truncation notice in capped prompt")
	}
}

func TestSystemOneAndOpenAITriageProtocolsAndCaching(t *testing.T) {
	t.Run("systemone", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/systemone" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			var body struct {
				Model     string `json:"model"`
				State     string `json:"state"`
				Questions map[string]struct {
					Type         string            `json:"type"`
					Instructions string            `json:"instructions"`
					Criteria     map[string]string `json:"criteria"`
				} `json:"questions"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode request: %v", err)
			}
			q, ok := body.Questions["triage"]
			if !ok || q.Type != "choice" {
				t.Errorf("expected choice question named triage, got %+v", body.Questions)
			}
			for _, k := range []string{"delete", "merge", "keep"} {
				if q.Criteria[k] == "" {
					t.Errorf("missing criteria for %q", k)
				}
			}
			calls.Add(1)
			decision := "keep"
			switch {
			case strings.Contains(body.State, "CASE_DELETE"):
				decision = "delete"
			case strings.Contains(body.State, "CASE_MERGE"):
				decision = "merge"
			}
			json.NewEncoder(w).Encode(map[string]any{
				"answers": map[string]any{
					"triage": map[string]any{
						"type":       "choice",
						"choice":     decision,
						"confidence": 0.91,
						"probabilities": map[string]float64{
							decision: 0.94,
						},
					},
				},
				"usage": map[string]any{"input_tokens": 120, "output_tokens": 0},
			})
		}))
		defer srv.Close()

		ch := &cache{dir: t.TempDir(), on: true}
		cl := &client{base: srv.URL + "/v1", protocol: "systemone", model: "clef", costs: &costAccumulator{}, httpc: srv.Client()}
		cands := []triageCandidate{
			{target: TestCoverage{ID: "t1", File: "a.test.ts", Name: "del"}, peer: TestCoverage{ID: "p1", File: "a.test.ts", Name: "peer"}, targetStart: 10, peerStart: 1, totalUnits: 5, sharedUnits: 5, overlap: 1, unitKind: "branches", prompt: "CASE_DELETE"},
			{target: TestCoverage{ID: "t2", File: "a.test.ts", Name: "mrg"}, peer: TestCoverage{ID: "p1", File: "a.test.ts", Name: "peer"}, targetStart: 20, peerStart: 1, totalUnits: 5, sharedUnits: 5, overlap: 1, unitKind: "branches", prompt: "CASE_MERGE"},
			{target: TestCoverage{ID: "t3", File: "a.test.ts", Name: "kp"}, peer: TestCoverage{ID: "p1", File: "a.test.ts", Name: "peer"}, targetStart: 30, peerStart: 1, totalUnits: 5, sharedUnits: 5, overlap: 1, unitKind: "branches", prompt: "CASE_KEEP"},
		}
		res1 := runTriagePool(context.Background(), cands, 2, cl, ch, newProgress(len(cands), true))
		if res1.errs != 0 || len(res1.results) != 3 || calls.Load() != 3 {
			t.Fatalf("first run: errs=%d results=%d calls=%d", res1.errs, len(res1.results), calls.Load())
		}
		// Second run must hit cache with zero additional HTTP calls.
		res2 := runTriagePool(context.Background(), cands, 2, cl, ch, newProgress(len(cands), true))
		if res2.cached != 3 || calls.Load() != 3 {
			t.Fatalf("second run should use cache: cached=%d calls=%d", res2.cached, calls.Load())
		}
		sortTriageResults(res2.results)
		if res2.results[0].Decision != "delete" || res2.results[1].Decision != "merge" || res2.results[2].Decision != "keep" {
			t.Fatalf("unexpected sorted decisions: %+v", res2.results)
		}
	})

	t.Run("openai", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/chat/completions" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{
						"content": "Here is my verdict:\n```json\n{\"decision\":\"merge\",\"confidence\":0.83,\"reason\":\"same setup, different inputs\"}\n```",
					},
				}},
			})
		}))
		defer srv.Close()

		cl := &client{base: srv.URL, protocol: "openai", model: "gpt-test", httpc: srv.Client()}
		v, err := cl.decideTriage(context.Background(), "prompt")
		if err != nil {
			t.Fatalf("openai decideTriage: %v", err)
		}
		if v.Decision != "merge" || v.Confidence != 0.83 || v.Reason != "same setup, different inputs" {
			t.Fatalf("unexpected verdict: %+v", v)
		}
	})
}

func TestTestTriageCmdEndToEndTextAndJSONL(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "src", "math.ts"), "export function abs(n: number) {\n  if (n < 0) return -n;\n  return n;\n}\n")
	writeTestFile(t, filepath.Join(dir, "test", "math.test.ts"), strings.Join([]string{
		`import { abs } from "../src/math";`,
		`test("positive baseline", () => {`,
		`  expect(abs(5)).toBe(5);`,
		`});`,
		`test("positive duplicate", () => {`,
		`  expect(abs(5)).toBe(5);`,
		`});`,
		`test("positive boundary", () => {`,
		`  expect(abs(0)).toBe(0);`,
		`});`,
	}, "\n")+"\n")

	covPath := filepath.Join(dir, "coverage.json")
	cov := CoverageReport{
		Version: 1,
		Root:    dir,
		Tests: []TestCoverage{
			{
				ID: "math::baseline", File: "test/math.test.ts", Name: "positive baseline", Line: 2, EndLine: 4,
				Covered: map[string]FileCoverage{"src/math.ts": {Lines: []int{2, 3}, Branches: []string{"2:1"}}},
			},
			{
				ID: "math::dup", File: "test/math.test.ts", Name: "positive duplicate", Line: 5, EndLine: 7,
				Covered: map[string]FileCoverage{"src/math.ts": {Lines: []int{2, 3}, Branches: []string{"2:1"}}},
			},
			{
				ID: "math::zero", File: "test/math.test.ts", Name: "positive boundary", Line: 8, EndLine: 10,
				Covered: map[string]FileCoverage{"src/math.ts": {Lines: []int{2, 3}, Branches: []string{"2:1"}}},
			},
		},
	}
	b, _ := json.Marshal(cov)
	writeTestFile(t, covPath, string(b))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			State string `json:"state"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		choice := "keep"
		conf := 0.88
		if strings.Contains(body.State, "Name: positive duplicate") {
			choice = "delete"
			conf = 0.95
		}
		json.NewEncoder(w).Encode(map[string]any{
			"answers": map[string]any{
				"triage": map[string]any{
					"type":          "choice",
					"choice":        choice,
					"confidence":    conf,
					"probabilities": map[string]float64{choice: conf},
				},
			},
		})
	}))
	defer srv.Close()

	// Default text output hides keep, shows delete.
	var outText, errText bytes.Buffer
	code := runTestTriageCmd([]string{
		"--coverage", covPath,
		"--base-url", srv.URL + "/v1",
		"--protocol", "systemone",
		"--model", "clef-test",
		"--no-cache",
	}, &outText, &errText)
	if code != 0 {
		t.Fatalf("want exit 0, got %d; stderr=%s", code, errText.String())
	}
	txt := outText.String()
	if !strings.Contains(txt, "DELETE") || !strings.Contains(txt, "positive duplicate") || !strings.Contains(txt, "positive baseline") {
		t.Fatalf("unexpected text output:\n%s", txt)
	}
	if strings.Contains(txt, "KEEP") || strings.Contains(txt, "positive boundary") {
		t.Fatalf("default output should omit keep decisions:\n%s", txt)
	}

	// --all + --out jsonl includes both delete and keep.
	var outJSONL, errJSONL bytes.Buffer
	code = runTestTriageCmd([]string{
		"--coverage", covPath,
		"--base-url", srv.URL + "/v1",
		"--protocol", "systemone",
		"--model", "clef-test",
		"--all",
		"--out", "jsonl",
		"--no-cache",
		"--quiet",
	}, &outJSONL, &errJSONL)
	if code != 0 {
		t.Fatalf("want exit 0, got %d; stderr=%s", code, errJSONL.String())
	}
	lines := strings.Split(strings.TrimSpace(outJSONL.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 jsonl records with --all, got %d:\n%s", len(lines), outJSONL.String())
	}
	var first, second TriageResult
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatalf("unmarshal jsonl[0]: %v", err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatalf("unmarshal jsonl[1]: %v", err)
	}
	if first.Decision != "delete" || first.Test.Name != "positive duplicate" || first.Peer.Name != "positive baseline" {
		t.Fatalf("unexpected first jsonl record: %+v", first)
	}
	if second.Decision != "keep" || second.Test.Name != "positive boundary" {
		t.Fatalf("unexpected second jsonl record: %+v", second)
	}
}

func TestTestTriageCmdZeroCandidatesDoesNotCallProvider(t *testing.T) {
	dir := t.TempDir()
	covPath := filepath.Join(dir, "cov.json")
	writeTestFile(t, covPath, `{
		"version": 1,
		"root": ".",
		"tests": [
			{"id": "a", "file": "a.test.ts", "name": "a", "line": 1, "covered": {"a.ts": {"lines": [1]}}},
			{"id": "b", "file": "a.test.ts", "name": "b", "line": 5, "covered": {"a.ts": {"lines": [2]}}}
		]
	}`)
	var stdout, stderr bytes.Buffer
	code := runTestTriageCmd([]string{"--coverage", covPath, "--out", "json", "--quiet"}, &stdout, &stderr)
	if code != 0 || strings.TrimSpace(stdout.String()) != "[]" {
		t.Fatalf("zero candidates should succeed offline with []: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
}

func TestTestTriageFlagValidationAndBudgetExhaustion(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"missing coverage", nil},
		{"bad min-overlap", []string{"--coverage", "x.json", "--min-overlap", "1.5"}},
		{"bad min-confidence", []string{"--coverage", "x.json", "--min-confidence", "-0.1"}},
		{"negative max-unique", []string{"--coverage", "x.json", "--max-unique", "-1"}},
		{"bad out", []string{"--coverage", "x.json", "--out", "xml"}},
		{"negative budget", []string{"--coverage", "x.json", "--budget", "-1"}},
		{"positional arg", []string{"--coverage", "x.json", "extra"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseTestTriageFlags(tc.args); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}

	// Budget=1 with 2 candidates must report incomplete exit code 2.
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		json.NewEncoder(w).Encode(map[string]any{
			"answers": map[string]any{
				"triage": map[string]any{"type": "choice", "choice": "delete", "confidence": 0.9},
			},
		})
	}))
	defer srv.Close()

	cl := &client{base: srv.URL, protocol: "systemone", model: "clef", budget: &requestBudget{limit: 1}, httpc: srv.Client()}
	cands := []triageCandidate{
		{target: TestCoverage{ID: "t1", File: "a.test.ts", Name: "t1"}, peer: TestCoverage{ID: "p", File: "a.test.ts", Name: "p"}, prompt: "P1"},
		{target: TestCoverage{ID: "t2", File: "a.test.ts", Name: "t2"}, peer: TestCoverage{ID: "p", File: "a.test.ts", Name: "p"}, prompt: "P2"},
	}
	res := runTriagePool(context.Background(), cands, 1, cl, newCache(false), newProgress(2, true))
	if calls.Load() != 1 || res.budgetSkipped != 1 || triageExitCode(res, len(cands)) != 2 {
		t.Fatalf("budget exhaustion mismatch: calls=%d skipped=%d exit=%d", calls.Load(), res.budgetSkipped, triageExitCode(res, len(cands)))
	}
}

func TestSystemOneActionProbabilityAndCacheValidation(t *testing.T) {
	lowMargin := 0.33
	v, err := parseSystemOneTriageAnswer("delete", map[string]float64{"delete": 0.55, "merge": 0.30, "keep": 0.15}, &lowMargin)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v.Decision != "delete" || math.Abs(v.Confidence-0.85) > 1e-9 {
		t.Fatalf("want delete with combined non-keep prob 0.85, got %+v", v)
	}
	v2, err := parseSystemOneTriageAnswer("keep", map[string]float64{"delete": 0.35, "merge": 0.40, "keep": 0.25}, &lowMargin)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v2.Decision != "merge" || math.Abs(v2.Confidence-0.75) > 1e-9 {
		t.Fatalf("want merge with combined non-keep prob 0.75, got %+v", v2)
	}
	if validTriageVerdict(triageVerdict{Decision: "delete", Confidence: -0.5}) {
		t.Fatal("negative cached confidence must fail validation")
	}
	if validTriageVerdict(triageVerdict{Decision: "merge", Confidence: 1.5}) {
		t.Fatal("over-1 cached confidence must fail validation")
	}
	// OpenAI reply omitting confidence must not be silently downgraded to keep by --min-confidence.
	oa, err := parseOpenAITriageReply(`{"decision":"delete","reason":"duplicate"}`)
	if err != nil || !oa.ConfidenceOmitted {
		t.Fatalf("expected ConfidenceOmitted=true for omitted confidence, got %+v err=%v", oa, err)
	}
	rs := []TriageResult{{Decision: oa.Decision, Confidence: oa.Confidence, ConfidenceOmitted: oa.ConfidenceOmitted}}
	applyMinConfidence(rs, 0.65)
	if rs[0].Decision != "delete" {
		t.Fatalf("omitted-confidence openai verdict should bypass min-confidence downgrade: %+v", rs[0])
	}
}

func TestScanBlockEndLineAndBranchOnlyHunkFallback(t *testing.T) {
	braceLines := []string{
		"test('a', function() {",
		"  if (true) {",
		"    ok();",
		"  }",
		"});",
		"next();",
	}
	if got := scanBlockEndLine(braceLines, 1); got != 5 {
		t.Fatalf("brace scan: want 5, got %d", got)
	}
	indentLines := []string{
		"def test_a():",
		"    x = 1",
		"    assert x == 1",
		"",
		"def test_b():",
	}
	if got := scanBlockEndLine(indentLines, 1); got != 3 {
		t.Fatalf("indent scan: want 3, got %d", got)
	}

	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "p.ts"), "l1\nl2\nl3\nl4\nl5\n")
	hunks := extractCoveredProductionHunks(map[string]FileCoverage{
		"p.ts": {Branches: []string{"3:0", "3:1"}},
	}, newSourceStore(dir), 4000)
	if !strings.Contains(hunks, "*    3 | l3") || !strings.Contains(hunks, "     2 | l2") || !strings.Contains(hunks, "     4 | l4") {
		t.Fatalf("branch-only fallback hunk mismatch:\n%s", hunks)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
