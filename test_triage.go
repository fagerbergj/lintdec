package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type CoverageReport struct {
	Version int            `json:"version"`
	Root    string         `json:"root"`
	Tests   []TestCoverage `json:"tests"`
}

type TestCoverage struct {
	ID      string                  `json:"id"`
	File    string                  `json:"file"`
	Name    string                  `json:"name"`
	Line    int                     `json:"line"`
	EndLine int                     `json:"endLine"`
	Covered map[string]FileCoverage `json:"covered"`
}

type FileCoverage struct {
	Lines    []int    `json:"lines"`
	Branches []string `json:"branches"`
}

type TriageTestRef struct {
	ID      string `json:"id"`
	File    string `json:"file"`
	Name    string `json:"name"`
	Line    int    `json:"line"`
	EndLine int    `json:"end_line,omitempty"`
}

type TriageResult struct {
	Decision    string `json:"decision"`
	RawDecision string `json:"raw_decision,omitempty"`
	// Action probability p(delete)+p(merge) for delete/merge, or p(keep) for keep.
	Confidence        float64            `json:"confidence"`
	ConfidenceOmitted bool               `json:"confidence_omitted,omitempty"`
	Probabilities     map[string]float64 `json:"probabilities,omitempty"`
	Reason            string             `json:"reason,omitempty"`
	Test              TriageTestRef      `json:"test"`
	Peer              TriageTestRef      `json:"peer"`
	UniqueUnits       int                `json:"unique_units"`
	TotalUnits        int                `json:"total_units"`
	SharedUnits       int                `json:"shared_units"`
	Overlap           float64            `json:"overlap"`
	UnitKind          string             `json:"unit_kind"`
}

type testTriageOpts struct {
	coverage      string
	root          string
	minOverlap    float64
	maxUnique     int
	minConfidence float64
	crossFile     bool
	diff          string
	all           bool
	provider      string
	baseURL       string
	protocol      string
	model         string
	apiKey        string
	workers       int
	out           string
	budget        int
	temp          float64
	noCache       bool
	quiet         bool
}

type triageCandidate struct {
	target      TestCoverage
	peer        TestCoverage
	targetStart int
	targetEnd   int
	peerStart   int
	peerEnd     int
	uniqueUnits int
	totalUnits  int
	sharedUnits int
	overlap     float64
	unitKind    string
	prompt      string
}

const (
	triageMaxPromptChars = 18000
	triageMaxTestChars   = 6000
)

var triageValueFlags = map[string]bool{
	"coverage": true, "root": true, "min-overlap": true, "max-unique": true, "min-confidence": true,
	"diff": true, "provider": true, "base-url": true, "protocol": true,
	"model": true, "api-key": true, "workers": true, "out": true,
	"budget": true, "temperature": true,
}

func parseTestTriageFlags(args []string) (testTriageOpts, error) {
	var o testTriageOpts
	fs := flag.NewFlagSet("test-triage", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.StringVar(&o.coverage, "coverage", "", "path to per-test coverage JSON (required)")
	fs.StringVar(&o.root, "root", "", "repository root overriding coverage JSON root")
	fs.Float64Var(&o.minOverlap, "min-overlap", 0.90, "minimum fraction of target covered units shared with peer")
	fs.IntVar(&o.maxUnique, "max-unique", 0, "maximum unique covered units (lines+branches) across peers")
	fs.Float64Var(&o.minConfidence, "min-confidence", 0.65, "minimum action probability (1 - p(keep)) for delete/merge; lower verdicts default to keep")
	fs.BoolVar(&o.crossFile, "cross-file", false, "match overlapping peers across different test files")
	fs.StringVar(&o.diff, "diff", "", "only triage target tests touched since merge base with Git ref")
	fs.BoolVar(&o.all, "all", false, "include keep decisions in output")
	fs.StringVar(&o.provider, "provider", "", "provider name from global config")
	fs.StringVar(&o.baseURL, "base-url", "", "API base URL (overrides provider)")
	fs.StringVar(&o.protocol, "protocol", "", "provider protocol: openai|systemone")
	fs.StringVar(&o.model, "model", "", "model id (overrides provider)")
	fs.StringVar(&o.apiKey, "api-key", "", "API key (overrides provider)")
	fs.IntVar(&o.workers, "workers", 8, "parallel model calls")
	fs.StringVar(&o.out, "out", "text", "output format: text|jsonl|json")
	fs.IntVar(&o.budget, "budget", 0, "max model calls this run, 0 = unlimited")
	fs.Float64Var(&o.temp, "temperature", 0, "sampling temperature (openai protocol)")
	fs.BoolVar(&o.noCache, "no-cache", false, "bypass ~/.cache/lintdec/cache")
	fs.BoolVar(&o.quiet, "quiet", false, "suppress progress and summary output")
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, `Usage: lintdec test-triage --coverage <path> [flags]

Reads per-test coverage JSON, deterministically finds low-unique-coverage tests
that overlap with a peer test, and asks the decision model to classify each as
delete, merge, or keep.

Exit codes: 0 advisory completion, 2 error or incomplete run, 130 interrupted

Flags:
`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(reorderArgsWith(args, triageValueFlags)); err != nil {
		return o, err
	}
	return validateTestTriageOpts(o, fs)
}

func validateTestTriageOpts(o testTriageOpts, fs *flag.FlagSet) (testTriageOpts, error) {
	if fs.NArg() > 0 {
		return o, fmt.Errorf("test-triage takes no positional arguments (got %q)", fs.Arg(0))
	}
	if o.coverage == "" {
		return o, errors.New("--coverage is required")
	}
	if math.IsNaN(o.minOverlap) || o.minOverlap < 0 || o.minOverlap > 1 {
		return o, fmt.Errorf("--min-overlap must be in [0, 1] (got %v)", o.minOverlap)
	}
	if o.maxUnique < 0 {
		return o, fmt.Errorf("--max-unique cannot be negative (got %d)", o.maxUnique)
	}
	if math.IsNaN(o.minConfidence) || o.minConfidence < 0 || o.minConfidence > 1 {
		return o, fmt.Errorf("--min-confidence must be in [0, 1] (got %v)", o.minConfidence)
	}
	if o.workers < 1 {
		return o, fmt.Errorf("--workers must be >= 1 (got %d)", o.workers)
	}
	if o.budget < 0 {
		return o, fmt.Errorf("--budget cannot be negative (got %d)", o.budget)
	}
	if o.out != "text" && o.out != "jsonl" && o.out != "json" {
		return o, fmt.Errorf("unknown --out %q (want text|jsonl|json)", o.out)
	}
	return o, nil
}

func testTriageCmd(args []string) int {
	return runTestTriageCmd(args, os.Stdout, os.Stderr)
}

func runTestTriageCmd(args []string, stdout, stderr io.Writer) int {
	o, err := parseTestTriageFlags(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(stderr, err)
		return 2
	}
	rep, err := loadCoverageReport(o.coverage)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	root := firstNonEmpty(o.root, rep.Root, ".")
	store := newSourceStore(root)
	var diffTargets map[int]bool
	if o.diff != "" {
		diffTargets, err = resolveTriageDiffTargets(root, o.diff, rep.Tests, store)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	candidates, stats := findTriageCandidates(rep.Tests, o.minOverlap, o.maxUnique, o.crossFile, diffTargets)
	if len(candidates) == 0 {
		if o.out == "json" {
			fmt.Fprintln(stdout, "[]")
		}
		if !o.quiet {
			fmt.Fprintf(stderr, "lintdec test-triage: %d tests → 0 candidates (%d skipped with unique coverage or no peer, %d zero-coverage)\n",
				len(rep.Tests), stats.skippedUnique, stats.skippedZero)
		}
		return 0
	}
	for i := range candidates {
		candidates[i].targetStart, candidates[i].targetEnd = store.testRange(candidates[i].target)
		candidates[i].peerStart, candidates[i].peerEnd = store.testRange(candidates[i].peer)
		candidates[i].prompt = buildTriagePrompt(candidates[i], store)
	}
	return executeTriageCandidates(o, root, len(rep.Tests), candidates, stats, stdout, stderr)
}

func executeTriageCandidates(o testTriageOpts, root string, totalTests int, candidates []triageCandidate, stats candidateStats, stdout, stderr io.Writer) int {
	pc, warns := loadProjectConfig(root)
	for _, w := range warns {
		fmt.Fprintln(stderr, "warn: "+w)
	}
	prov, err := resolveProvider(lintOpts{
		provider: o.provider, baseURL: o.baseURL, protocol: o.protocol,
		model: o.model, apiKey: o.apiKey,
	}, pc)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	cl := &client{
		base:      prov.BaseURL,
		protocol:  prov.Protocol,
		model:     prov.Model,
		apiKey:    prov.APIKey,
		source:    prov.source,
		trustCost: reportsProviderCost(prov.BaseURL),
		costs:     &costAccumulator{},
		budget:    &requestBudget{limit: int64(o.budget)},
		temp:      o.temp,
		httpc:     &http.Client{Timeout: 5 * time.Minute},
	}
	ch := newCache(!o.noCache)
	if !o.quiet {
		printTriageHeader(stderr, totalTests, len(candidates), stats, cl.model)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	start := time.Now()
	prog := newProgress(len(candidates), o.quiet)
	prog.costs = cl.costs
	if prog.tty && !prog.quiet {
		prog.drawBar()
	}
	res := runTriagePool(ctx, candidates, o.workers, cl, ch, prog)
	prog.clear()
	applyMinConfidence(res.results, o.minConfidence)
	sortTriageResults(res.results)
	shown := filterTriageResults(res.results, o.all)
	exit := triageExitCode(res, len(candidates))
	if o.out != "json" || exit == 0 || len(res.results) > 0 {
		writeTriageResults(stdout, shown, o.out, colorEnabled(stdout == os.Stdout && terminal(os.Stdout)))
	}
	if !o.quiet {
		writeTriageSummary(stderr, len(candidates), res, cl.costs, time.Since(start), exit)
	}
	return exit
}

func triageExitCode(res triagePoolResult, nCandidates int) int {
	if res.interrupted {
		return 130
	}
	if res.fatalErr != nil || res.budgetSkipped > 0 || (nCandidates > 0 && res.errs == nCandidates) {
		return 2
	}
	return 0
}

func loadCoverageReport(path string) (CoverageReport, error) {
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return CoverageReport{}, fmt.Errorf("read coverage %s: %w", path, err)
	}
	var rep CoverageReport
	if unmarshalErr := json.Unmarshal(b, &rep); unmarshalErr != nil {
		return CoverageReport{}, fmt.Errorf("parse coverage %s: %w", path, unmarshalErr)
	}
	if rep.Version != 1 {
		return CoverageReport{}, fmt.Errorf("unsupported coverage schema version %d (want 1)", rep.Version)
	}
	for i := range rep.Tests {
		rep.Tests[i] = normalizeTestCoverage(rep.Tests[i])
	}
	return rep, nil
}

func normalizeTestCoverage(t TestCoverage) TestCoverage {
	t.File = normalizeCovPath(t.File)
	if t.ID == "" {
		t.ID = fmt.Sprintf("%s::%s", t.File, t.Name)
	}
	if len(t.Covered) > 0 {
		norm := make(map[string]FileCoverage, len(t.Covered))
		for f, fc := range t.Covered {
			nf := normalizeCovPath(f)
			cur := norm[nf]
			cur.Lines = append(cur.Lines, fc.Lines...)
			cur.Branches = append(cur.Branches, fc.Branches...)
			norm[nf] = cur
		}
		t.Covered = norm
	}
	return t
}

func normalizeCovPath(p string) string {
	if p == "" {
		return ""
	}
	return filepath.ToSlash(filepath.Clean(strings.ReplaceAll(p, "\\", "/")))
}

type candidateStats struct {
	unitKind      string
	skippedZero   int
	skippedUnique int
}

func reportCoverageKinds(tests []TestCoverage) (hasLines, hasBranches bool) {
	for _, t := range tests {
		for _, fc := range t.Covered {
			if len(fc.Lines) > 0 {
				hasLines = true
			}
			if len(fc.Branches) > 0 {
				hasBranches = true
			}
			if hasLines && hasBranches {
				return true, true
			}
		}
	}
	return hasLines, hasBranches
}

func buildCoverageUnitSets(tests []TestCoverage) ([]map[string]struct{}, string) {
	hasLines, hasBranches := reportCoverageKinds(tests)
	unitKind := "lines"
	switch {
	case hasLines && hasBranches:
		unitKind = "lines+branches"
	case hasBranches:
		unitKind = "branches"
	}
	sets := make([]map[string]struct{}, len(tests))
	for i, t := range tests {
		s := make(map[string]struct{})
		for file, fc := range t.Covered {
			for _, ln := range fc.Lines {
				if ln > 0 {
					s[file+"\x00L"+strconv.Itoa(ln)] = struct{}{}
				}
			}
			for _, br := range fc.Branches {
				if br != "" {
					s[file+"\x00B"+br] = struct{}{}
				}
			}
		}
		sets[i] = s
	}
	return sets, unitKind
}

func computeUniqueCounts(tests []TestCoverage, sets []map[string]struct{}, crossFile bool) []int {
	if crossFile {
		freq := make(map[string]int)
		for _, s := range sets {
			for u := range s {
				freq[u]++
			}
		}
		return countUniqueWithFreq(sets, func(_ int, u string) int { return freq[u] })
	}
	perFile := make(map[string]map[string]int)
	for i, s := range sets {
		f := tests[i].File
		fm := perFile[f]
		if fm == nil {
			fm = make(map[string]int)
			perFile[f] = fm
		}
		for u := range s {
			fm[u]++
		}
	}
	return countUniqueWithFreq(sets, func(i int, u string) int { return perFile[tests[i].File][u] })
}

func countUniqueWithFreq(sets []map[string]struct{}, lookup func(i int, u string) int) []int {
	unique := make([]int, len(sets))
	for i, s := range sets {
		n := 0
		for u := range s {
			if lookup(i, u) == 1 {
				n++
			}
		}
		unique[i] = n
	}
	return unique
}

func findTriageCandidates(tests []TestCoverage, minOverlap float64, maxUnique int, crossFile bool, diffTargets map[int]bool) ([]triageCandidate, candidateStats) {
	sets, unitKind := buildCoverageUnitSets(tests)
	unique := computeUniqueCounts(tests, sets, crossFile)
	byFile := map[string][]int{}
	if !crossFile {
		for i, t := range tests {
			if len(sets[i]) > 0 {
				byFile[t.File] = append(byFile[t.File], i)
			}
		}
	}
	stats := candidateStats{unitKind: unitKind}
	var out []triageCandidate
	for i, t := range tests {
		if len(sets[i]) == 0 {
			stats.skippedZero++
			continue
		}
		if diffTargets != nil && !diffTargets[i] {
			continue
		}
		if unique[i] > maxUnique {
			stats.skippedUnique++
			continue
		}
		peerIdx, shared, overlap := bestPeerFor(i, tests, sets, unique, byFile, minOverlap, maxUnique, crossFile, diffTargets)
		if peerIdx < 0 {
			stats.skippedUnique++
			continue
		}
		out = append(out, triageCandidate{
			target:      t,
			peer:        tests[peerIdx],
			uniqueUnits: unique[i],
			totalUnits:  len(sets[i]),
			sharedUnits: shared,
			overlap:     overlap,
			unitKind:    unitKind,
		})
	}
	return out, stats
}

func sameTestSpan(a, b TestCoverage) bool {
	return a.File == b.File && a.Line > 0 && a.Line == b.Line && a.EndLine == b.EndLine
}

func bestPeerFor(i int, tests []TestCoverage, sets []map[string]struct{}, unique []int, byFile map[string][]int, minOverlap float64, maxUnique int, crossFile bool, diffTargets map[int]bool) (bestIdx, bestShared int, bestOverlap float64) {
	bestIdx = -1
	consider := func(j int) {
		if j == i || len(sets[j]) == 0 || sameTestSpan(tests[i], tests[j]) {
			return
		}
		shared := setIntersectionSize(sets[i], sets[j])
		if shared == 0 {
			return
		}
		overlap := float64(shared) / float64(len(sets[i]))
		if overlap < minOverlap {
			return
		}
		jIsTarget := diffTargets == nil || diffTargets[j]
		jOverlap := float64(shared) / float64(len(sets[j]))
		if jIsTarget && unique[j] <= maxUnique && jOverlap >= minOverlap && !peerOutranks(j, i, tests, sets) {
			return
		}
		if betterPeer(j, shared, overlap, bestIdx, bestShared, bestOverlap, tests, sets) {
			bestIdx, bestShared, bestOverlap = j, shared, overlap
		}
	}
	if !crossFile {
		for _, j := range byFile[tests[i].File] {
			consider(j)
		}
		return bestIdx, bestShared, bestOverlap
	}
	for j := range tests {
		consider(j)
	}
	return bestIdx, bestShared, bestOverlap
}

func betterPeer(j, shared int, overlap float64, bestIdx, bestShared int, bestOverlap float64, tests []TestCoverage, sets []map[string]struct{}) bool {
	if bestIdx < 0 {
		return true
	}
	if overlap != bestOverlap {
		return overlap > bestOverlap
	}
	if shared != bestShared {
		return shared > bestShared
	}
	return peerOutranks(j, bestIdx, tests, sets)
}

// peerOutranks defines a strict total order so symmetric ties only flag the lower-ranked test.
func peerOutranks(a, b int, tests []TestCoverage, sets []map[string]struct{}) bool {
	if len(sets[a]) != len(sets[b]) {
		return len(sets[a]) > len(sets[b])
	}
	ta, tb := tests[a], tests[b]
	if ta.File != tb.File {
		return ta.File < tb.File
	}
	if ta.Line != tb.Line {
		return ta.Line < tb.Line
	}
	if ta.Name != tb.Name {
		return ta.Name < tb.Name
	}
	if ta.ID != tb.ID {
		return ta.ID < tb.ID
	}
	return a < b
}

func setIntersectionSize(a, b map[string]struct{}) int {
	if len(a) > len(b) {
		a, b = b, a
	}
	n := 0
	for k := range a {
		if _, ok := b[k]; ok {
			n++
		}
	}
	return n
}

func resolveTriageDiffTargets(root, diffRef string, tests []TestCoverage, store *sourceStore) (map[int]bool, error) {
	changes, err := collectDiff(root, diffRef)
	if err != nil {
		return nil, err
	}
	touched := make(map[int]bool)
	for i, t := range tests {
		full := resolvePath(root, t.File)
		canon, pathErr := canonicalDiffPath(full)
		if pathErr != nil {
			continue
		}
		dr, ok := changes[canon]
		if !ok {
			continue
		}
		start, end := store.testRange(t)
		if start <= 0 || dr.intersects(start, max(start, end)) {
			touched[i] = true
		}
	}
	return touched, nil
}

type cachedFile struct {
	lines []string
	units []Unit
	ok    bool
}

type sourceStore struct {
	root  string
	files map[string]*cachedFile
}

func newSourceStore(root string) *sourceStore {
	return &sourceStore{root: root, files: make(map[string]*cachedFile)}
}

func resolvePath(root, file string) string {
	if filepath.IsAbs(file) {
		return filepath.Clean(file)
	}
	return filepath.Join(root, filepath.FromSlash(file))
}

func (s *sourceStore) load(file string) *cachedFile {
	if cf, ok := s.files[file]; ok {
		return cf
	}
	cf := &cachedFile{}
	b, err := os.ReadFile(filepath.Clean(resolvePath(s.root, file)))
	if err == nil {
		cf.ok = true
		cf.lines = strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		cf.units = splitFile(file, b)
	}
	s.files[file] = cf
	return cf
}

func (s *sourceStore) testRange(t TestCoverage) (int, int) {
	cf := s.load(t.File)
	if !cf.ok || len(cf.lines) == 0 {
		return t.Line, t.EndLine
	}
	if t.Line > 0 && t.EndLine >= t.Line {
		return clampLine(t.Line, len(cf.lines)), clampLine(t.EndLine, len(cf.lines))
	}
	if t.Line > 0 {
		if start, end, ok := findUnitForLine(cf.units, t.Line); ok {
			return clampLine(start, len(cf.lines)), clampLine(end, len(cf.lines))
		}
		start := clampLine(t.Line, len(cf.lines))
		return start, scanBlockEndLine(cf.lines, start)
	}
	if start, end, ok := findUnitForName(cf.units, t.Name); ok {
		return clampLine(start, len(cf.lines)), clampLine(end, len(cf.lines))
	}
	return 0, 0
}

func findUnitForLine(units []Unit, line int) (int, int, bool) {
	for _, wantKind := range []string{"TestFunction", "Function"} {
		bestIdx := -1
		for i, u := range units {
			if u.Kind != wantKind {
				continue
			}
			if u.Start == line {
				return u.Start, u.End, true
			}
			if u.Start <= line && line <= u.End {
				if bestIdx < 0 || (u.End-u.Start) < (units[bestIdx].End-units[bestIdx].Start) {
					bestIdx = i
				}
			}
		}
		if bestIdx >= 0 {
			return units[bestIdx].Start, units[bestIdx].End, true
		}
	}
	return 0, 0, false
}

func findUnitForName(units []Unit, name string) (int, int, bool) {
	if name == "" {
		return 0, 0, false
	}
	for _, u := range units {
		if u.Kind == "TestFunction" && u.name == name {
			return u.Start, u.End, true
		}
	}
	quoted := []string{`"` + name + `"`, `'` + name + `'`, "`" + name + "`"}
	for _, u := range units {
		if u.Kind != "TestFunction" {
			continue
		}
		for _, q := range quoted {
			if strings.Contains(u.Text, q) {
				return u.Start, u.End, true
			}
		}
	}
	return 0, 0, false
}

// scanBlockEndLine estimates a test body end when endLine is omitted and AST splitting found no unit.
func scanBlockEndLine(lines []string, start int) int {
	const maxScan = 120
	endLimit := min(len(lines), start+maxScan-1)
	depth := 0
	sawBrace := false
	for ln := start; ln <= endLimit; ln++ {
		for _, r := range lines[ln-1] {
			switch r {
			case '{':
				depth++
				sawBrace = true
			case '}':
				depth--
			}
		}
		if sawBrace && depth <= 0 {
			return ln
		}
	}
	if sawBrace {
		return endLimit
	}
	baseIndent := leadingSpaces(lines[start-1])
	last := start
	for ln := start + 1; ln <= endLimit; ln++ {
		if strings.TrimSpace(lines[ln-1]) == "" {
			continue
		}
		if leadingSpaces(lines[ln-1]) <= baseIndent {
			break
		}
		last = ln
	}
	return last
}

func leadingSpaces(line string) int {
	n := 0
	for _, r := range line {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

func clampLine(ln, total int) int {
	return min(max(ln, 1), total)
}

func (s *sourceStore) formatLines(file string, start, end, maxChars int) string {
	cf := s.load(file)
	if !cf.ok || len(cf.lines) == 0 || start <= 0 {
		return "(source unavailable)"
	}
	start = clampLine(start, len(cf.lines))
	end = clampLine(max(start, end), len(cf.lines))
	var sb strings.Builder
	for ln := start; ln <= end; ln++ {
		row := fmt.Sprintf("%4d | %s\n", ln, cf.lines[ln-1])
		if maxChars > 0 && sb.Len()+len(row) > maxChars {
			fmt.Fprintf(&sb, "... (truncated: %d more lines omitted)\n", end-ln+1)
			break
		}
		sb.WriteString(row)
	}
	return strings.TrimRight(sb.String(), "\n")
}

func buildTriagePrompt(c triageCandidate, store *sourceStore) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "=== TARGET TEST ===\nFile: %s\nName: %s\nCoverage: %d/%d unique %s, %.0f%% overlap with overlapping test (%d/%d shared)\n\n",
		formatRange(c.target.File, c.targetStart, c.targetEnd), c.target.Name,
		c.uniqueUnits, c.totalUnits, c.unitKind, c.overlap*100, c.sharedUnits, c.totalUnits)
	sb.WriteString(store.formatLines(c.target.File, c.targetStart, c.targetEnd, triageMaxTestChars))
	sb.WriteString("\n\n")

	fmt.Fprintf(&sb, "=== OVERLAPPING TEST ===\nFile: %s\nName: %s\n\n",
		formatRange(c.peer.File, c.peerStart, c.peerEnd), c.peer.Name)
	sb.WriteString(store.formatLines(c.peer.File, c.peerStart, c.peerEnd, triageMaxTestChars))
	sb.WriteString("\n\n")

	header := "=== COVERED PRODUCTION LINES ===\n(* marks lines executed by Target test; unmarked lines are ±1 context)\n\n"
	sb.WriteString(header)
	remaining := max(triageMaxPromptChars-sb.Len(), 512)
	sb.WriteString(extractCoveredProductionHunks(c.target.Covered, store, remaining))
	return sb.String()
}

func formatRange(file string, start, end int) string {
	if start <= 0 {
		return file
	}
	if end > start {
		return fmt.Sprintf("%s:%d-%d", file, start, end)
	}
	return fmt.Sprintf("%s:%d", file, start)
}

func extractCoveredProductionHunks(covered map[string]FileCoverage, store *sourceStore, maxChars int) string {
	files := make([]string, 0, len(covered))
	for f := range covered {
		files = append(files, f)
	}
	slices.Sort(files)
	var sb strings.Builder
	truncated := false
	for _, f := range files {
		lines := coveredLineNumbers(covered[f])
		if len(lines) == 0 {
			continue
		}
		if appendFileHunks(&sb, f, lines, store, maxChars) {
			truncated = true
			break
		}
	}
	if sb.Len() == 0 {
		return "(no covered production lines available)"
	}
	if truncated {
		sb.WriteString("... (production hunks truncated to fit context budget)")
	}
	return strings.TrimRight(sb.String(), "\n")
}

func appendFileHunks(sb *strings.Builder, file string, coveredLines []int, store *sourceStore, maxChars int) bool {
	cf := store.load(file)
	if !cf.ok || len(cf.lines) == 0 {
		note := fmt.Sprintf("--- %s (source unavailable) ---\n", file)
		if sb.Len()+len(note) > maxChars {
			return true
		}
		sb.WriteString(note)
		return false
	}
	covSet := make(map[int]bool, len(coveredLines))
	for _, ln := range coveredLines {
		if ln >= 1 && ln <= len(cf.lines) {
			covSet[ln] = true
		}
	}
	hunks := mergeContextHunks(coveredLines, len(cf.lines))
	for _, h := range hunks {
		hdr := fmt.Sprintf("--- %s (lines %d-%d) ---\n", file, h.start, h.end)
		if sb.Len()+len(hdr) > maxChars {
			return true
		}
		sb.WriteString(hdr)
		for ln := h.start; ln <= h.end; ln++ {
			mark := " "
			if covSet[ln] {
				mark = "*"
			}
			row := fmt.Sprintf("%s %4d | %s\n", mark, ln, cf.lines[ln-1])
			if sb.Len()+len(row) > maxChars {
				return true
			}
			sb.WriteString(row)
		}
	}
	return false
}

func coveredLineNumbers(fc FileCoverage) []int {
	seen := make(map[int]bool, len(fc.Lines))
	for _, ln := range fc.Lines {
		if ln > 0 {
			seen[ln] = true
		}
	}
	if len(seen) == 0 {
		for _, br := range fc.Branches {
			head, _, _ := strings.Cut(br, ":")
			if ln, err := strconv.Atoi(head); err == nil && ln > 0 {
				seen[ln] = true
			}
		}
	}
	out := make([]int, 0, len(seen))
	for ln := range seen {
		out = append(out, ln)
	}
	slices.Sort(out)
	return out
}

func mergeContextHunks(lines []int, maxLine int) []lineRange {
	var hunks []lineRange
	for _, ln := range lines {
		if ln < 1 || ln > maxLine {
			continue
		}
		s, e := max(1, ln-1), min(maxLine, ln+1)
		if len(hunks) > 0 && s <= hunks[len(hunks)-1].end+1 {
			hunks[len(hunks)-1].end = max(hunks[len(hunks)-1].end, e)
		} else {
			hunks = append(hunks, lineRange{start: s, end: e})
		}
	}
	return hunks
}

func decisionRank(d string) int {
	switch d {
	case "delete":
		return 2
	case "merge":
		return 1
	default:
		return 0
	}
}

func sortTriageResults(rs []TriageResult) {
	sort.Slice(rs, func(i, j int) bool {
		if decisionRank(rs[i].Decision) != decisionRank(rs[j].Decision) {
			return decisionRank(rs[i].Decision) > decisionRank(rs[j].Decision)
		}
		if rs[i].Confidence != rs[j].Confidence {
			return rs[i].Confidence > rs[j].Confidence
		}
		if rs[i].Test.File != rs[j].Test.File {
			return rs[i].Test.File < rs[j].Test.File
		}
		if rs[i].Test.Line != rs[j].Test.Line {
			return rs[i].Test.Line < rs[j].Test.Line
		}
		return rs[i].Test.Name < rs[j].Test.Name
	})
}

func applyMinConfidence(rs []TriageResult, minConf float64) {
	if minConf <= 0 {
		return
	}
	for i := range rs {
		if rs[i].ConfidenceOmitted {
			continue
		}
		if (rs[i].Decision == "delete" || rs[i].Decision == "merge") && rs[i].Confidence < minConf {
			rs[i].RawDecision = rs[i].Decision
			rs[i].Decision = "keep"
		}
	}
}

func filterTriageResults(rs []TriageResult, includeAll bool) []TriageResult {
	out := make([]TriageResult, 0, len(rs))
	for _, r := range rs {
		if includeAll || r.Decision == "delete" || r.Decision == "merge" {
			out = append(out, r)
		}
	}
	return out
}

func writeTriageResults(w io.Writer, rs []TriageResult, format string, color bool) {
	switch format {
	case "jsonl":
		enc := json.NewEncoder(w)
		for _, r := range rs {
			_ = enc.Encode(r)
		}
	case "json":
		if rs == nil {
			rs = []TriageResult{}
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rs)
	default:
		writeTriageText(w, rs, color)
	}
}

func decisionColor(d string) string {
	switch d {
	case "delete":
		return red
	case "merge":
		return yellow
	default:
		return green
	}
}

func writeTriageText(w io.Writer, rs []TriageResult, color bool) {
	if len(rs) == 0 {
		return
	}
	fmt.Fprintf(w, "\n  %s\n", paint("TEST TRIAGE", bold, color))
	for _, r := range rs {
		badge := paint(padText(strings.ToUpper(r.Decision), 6), decisionColor(r.Decision), color)
		loc := paint(reportLocation(r.Test.File, r.Test.Line), bold, color)
		conf := paint(fmt.Sprintf("(%.2f confidence)", r.Confidence), dim, color)
		fmt.Fprintf(w, "\n  %s  %s  %s\n", badge, loc, conf)
		fmt.Fprintf(w, "          %s\n", cleanText(r.Test.Name))
		stats := fmt.Sprintf("%d/%d unique %s · %.0f%% overlap (%d/%d)",
			r.UniqueUnits, r.TotalUnits, r.UnitKind, r.Overlap*100, r.SharedUnits, r.TotalUnits)
		fmt.Fprintf(w, "          %s\n", paint("· "+stats, dim, color))
		peerLoc := reportLocation(r.Peer.File, r.Peer.Line)
		fmt.Fprintf(w, "          %s\n", paint(fmt.Sprintf("· overlaps %s — %s", peerLoc, cleanText(r.Peer.Name)), dim, color))
		if r.Reason != "" {
			fmt.Fprintf(w, "          %s\n", paint("· "+cleanText(r.Reason), dim, color))
		}
	}
	fmt.Fprintln(w)
}

func printTriageHeader(w io.Writer, totalTests, nCandidates int, stats candidateStats, model string) {
	if f, ok := w.(*os.File); ok && terminal(f) {
		color := colorEnabled(true)
		fmt.Fprintf(w, "\n  %s  %s\n", paint("LINTDEC", accent, color), paint("Triaging overlapping tests", bold, color))
		fmt.Fprintf(w, "  %s\n\n", paint(fmt.Sprintf("%d tests  ·  %d candidates  ·  %d skipped  ·  metric: %s  ·  %s",
			totalTests, nCandidates, stats.skippedUnique+stats.skippedZero, stats.unitKind, cleanText(model)), dim, color))
		return
	}
	fmt.Fprintf(w, "lintdec test-triage: %d tests → %d candidates (%d skipped) · metric: %s · model: %s\n",
		totalTests, nCandidates, stats.skippedUnique+stats.skippedZero, stats.unitKind, model)
}

func writeTriageSummary(w io.Writer, nCandidates int, res triagePoolResult, costs *costAccumulator, elapsed time.Duration, exit int) {
	counts := map[string]int{}
	for _, r := range res.results {
		counts[r.Decision]++
	}
	fmt.Fprintf(w, "done: %d/%d candidates · %d delete · %d merge · %d keep · %d cached · %d errors · %d skipped · %s · exit %d\n",
		len(res.results), nCandidates, counts["delete"], counts["merge"], counts["keep"],
		res.cached, res.errs, res.budgetSkipped, formatDuration(elapsed.Seconds()), exit)
	if costs != nil {
		fmt.Fprintln(w, formatCost(costs.snapshot()))
	}
}
