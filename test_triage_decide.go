package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

const triagePromptVersion = "v1"

const triageSystemOneInstructions = "Classify the TARGET TEST relative to the OVERLAPPING TEST and COVERED PRODUCTION LINES. Choose delete, merge, or keep."

var triageChoiceCriteria = map[string]string{
	"delete": "Target test is completely redundant — it verifies no distinct input boundary, error condition, invariant, or stronger assertion beyond the overlapping test.",
	"merge":  "Target test and overlapping test verify the same behavior with the same setup/assertion shape, differing only in input/expected values, and should be folded into one parameterized/table-driven test.",
	"keep":   "Target test verifies a distinct edge case, error path, invariant, or stronger assertion that should remain a separate test.",
}

const triageOpenAISystemPrompt = `You are a strict test-suite reviewer. Compare the TARGET TEST against the OVERLAPPING TEST and COVERED PRODUCTION LINES, then choose one action:
- "delete": Target test is completely redundant — it verifies no distinct input boundary, error condition, invariant, or stronger assertion beyond the overlapping test.
- "merge": Target test and overlapping test verify the same behavior with the same setup/assertion shape, differing only in input/expected values, and should be folded into one parameterized/table-driven test.
- "keep": Target test verifies a distinct edge case, error path, invariant, or stronger assertion that should remain a separate test.

Reply with exactly one JSON object and nothing else, no markdown fences:
{"decision": "delete"|"merge"|"keep", "confidence": <0.0 to 1.0>, "reason": "<at most 18 words>"}`

type triageVerdict struct {
	Decision          string             `json:"decision"`
	Confidence        float64            `json:"confidence"`
	ConfidenceOmitted bool               `json:"confidence_omitted,omitempty"`
	Probabilities     map[string]float64 `json:"probabilities,omitempty"`
	Reason            string             `json:"reason,omitempty"`
}

type triagePoolResult struct {
	results       []TriageResult
	cached        int
	errs          int
	budgetSkipped int
	interrupted   bool
	fatalErr      error
}

func triageCacheKey(cl *client, prompt string) string {
	h := sha256.New()
	tempStr := fmt.Sprintf("%v", cl.temp)
	rubric := triageOpenAISystemPrompt
	if cl.protocol == "systemone" {
		tempStr = "systemone-choice"
		rubric = triageSystemOneInstructions + "\n" +
			triageChoiceCriteria["delete"] + "\n" +
			triageChoiceCriteria["merge"] + "\n" +
			triageChoiceCriteria["keep"]
	}
	fmt.Fprintf(h, "test-triage|%s|%s|%s\n%s\n%s", triagePromptVersion, cl.cacheModel(), tempStr, rubric, prompt)
	return hex.EncodeToString(h.Sum(nil))
}

func (c *client) decideTriage(ctx context.Context, prompt string) (triageVerdict, error) {
	if c.protocol == "systemone" {
		return c.callSystemOneTriage(ctx, prompt)
	}
	return c.callOpenAITriage(ctx, prompt)
}

func (c *client) postTriageJSON(ctx context.Context, endpoint string, body any, retry503 bool) (*http.Response, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if authErr := authorizeRequest(req, c.source, c.apiKey); authErr != nil {
		return nil, authErr
	}
	if !c.budget.take() {
		return nil, errBudgetExhausted
	}
	res, err := sendRequest(c.httpc, req, c.source != nil || c.apiKey != "")
	if err != nil {
		return nil, err
	}
	if statusErr := checkTriageHTTPStatus(res, c.source, c.apiKey, retry503); statusErr != nil {
		_ = res.Body.Close()
		return nil, statusErr
	}
	return res, nil
}

func (c *client) callSystemOneTriage(ctx context.Context, prompt string) (triageVerdict, error) {
	body := map[string]any{
		"model": c.model,
		"state": prompt,
		"questions": map[string]any{
			"triage": map[string]any{
				"type":         "choice",
				"instructions": triageSystemOneInstructions,
				"criteria":     triageChoiceCriteria,
			},
		},
	}
	res, err := c.postTriageJSON(ctx, systemOneRoot(c.base)+"/v1/systemone", body, true)
	if err != nil {
		return triageVerdict{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var usage *systemOneUsage
	if c.costs != nil {
		defer func() { c.costs.recordSystemOne(usage, c.trustCost) }()
	}
	var resp struct {
		Answers map[string]struct {
			Type          string             `json:"type"`
			Choice        string             `json:"choice"`
			Probabilities map[string]float64 `json:"probabilities"`
			Confidence    *float64           `json:"confidence"`
		} `json:"answers"`
		Usage *systemOneUsage `json:"usage"`
	}
	if decErr := json.NewDecoder(res.Body).Decode(&resp); decErr != nil {
		return triageVerdict{}, decErr
	}
	usage = resp.Usage
	ans, ok := resp.Answers["triage"]
	if !ok {
		return triageVerdict{}, errors.New("systemone response missing triage answer")
	}
	return parseSystemOneTriageAnswer(ans.Choice, ans.Probabilities, ans.Confidence)
}

// parseSystemOneTriageAnswer treats class probabilities as authoritative: action verdicts score
// by p(delete)+p(merge) so splitting mass between delete and merge does not depress confidence.
func parseSystemOneTriageAnswer(choice string, probs map[string]float64, conf *float64) (triageVerdict, error) {
	var cleanProbs map[string]float64
	if len(probs) > 0 {
		cleanProbs = make(map[string]float64, len(probs))
		for _, k := range []string{"delete", "merge", "keep"} {
			if p, ok := probs[k]; ok && validProb(p) {
				cleanProbs[k] = p
			}
		}
	}
	dec := strings.ToLower(strings.TrimSpace(choice))
	if len(cleanProbs) > 0 {
		dec = chooseTriageFromProbs(dec, cleanProbs)
	}
	if !validTriageDecision(dec) {
		return triageVerdict{}, fmt.Errorf("systemone returned invalid triage choice %q", choice)
	}
	c, ok := triageScore(dec, cleanProbs, conf)
	if !ok {
		return triageVerdict{}, fmt.Errorf("systemone response missing valid confidence for %q", dec)
	}
	return triageVerdict{Decision: dec, Confidence: c, Probabilities: cleanProbs}, nil
}

func chooseTriageFromProbs(hint string, probs map[string]float64) string {
	pDel, hasDel := probs["delete"]
	pMrg, hasMrg := probs["merge"]
	pKeep, hasKeep := probs["keep"]
	if hasDel && hasMrg && hasKeep {
		if pDel+pMrg >= pKeep {
			if pMrg > pDel {
				return "merge"
			}
			return "delete"
		}
		return "keep"
	}
	if validTriageDecision(hint) {
		return hint
	}
	return bestTriageChoice(probs)
}

func triageScore(dec string, probs map[string]float64, conf *float64) (float64, bool) {
	if len(probs) > 0 {
		if dec == "delete" || dec == "merge" {
			pDel, hasDel := probs["delete"]
			pMrg, hasMrg := probs["merge"]
			_, hasKeep := probs["keep"]
			if hasDel && hasMrg && hasKeep {
				return min(1.0, pDel+pMrg), true
			}
		}
		if p, ok := probs[dec]; ok && validProb(p) {
			return p, true
		}
	}
	if conf != nil && validProb(*conf) {
		return *conf, true
	}
	return 0, false
}

func validTriageVerdict(v triageVerdict) bool {
	return validTriageDecision(v.Decision) && validProb(v.Confidence)
}

func bestTriageChoice(probs map[string]float64) string {
	best := ""
	bestP := -1.0
	for _, k := range []string{"delete", "merge", "keep"} {
		if p, ok := probs[k]; ok && validProb(p) && p > bestP {
			best, bestP = k, p
		}
	}
	return best
}

func validTriageDecision(d string) bool {
	return d == "delete" || d == "merge" || d == "keep"
}

func validProb(p float64) bool {
	return !math.IsNaN(p) && !math.IsInf(p, 0) && p >= 0 && p <= 1
}

func (c *client) callOpenAITriage(ctx context.Context, prompt string) (triageVerdict, error) {
	body := map[string]any{
		"model": c.model, "temperature": c.temp, "max_tokens": 512,
		"chat_template_kwargs": map[string]any{"enable_thinking": false},
		"messages": []map[string]string{
			{"role": "system", "content": triageOpenAISystemPrompt},
			{"role": "user", "content": prompt},
		},
	}
	res, err := c.postTriageJSON(ctx, strings.TrimRight(c.base, "/")+"/chat/completions", body, false)
	if err != nil {
		return triageVerdict{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var usage *chatUsage
	if c.costs != nil {
		defer func() { c.costs.recordChat(usage, c.trustCost) }()
	}
	raw, err := decodeCompletion(res.Body, &usage)
	if err != nil {
		return triageVerdict{}, err
	}
	return parseOpenAITriageReply(raw)
}

func checkTriageHTTPStatus(res *http.Response, src authSource, apiKey string, retry503 bool) error {
	if res.StatusCode == http.StatusTooManyRequests || (retry503 && res.StatusCode == http.StatusServiceUnavailable) {
		return err429{responseError(res, src, apiKey)}
	}
	if isFatalStatus(res.StatusCode) {
		return errFatalHTTP{res.StatusCode, responseError(res, src, apiKey)}
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return errors.New(responseError(res, src, apiKey))
	}
	return nil
}

func parseOpenAITriageReply(raw string) (triageVerdict, error) {
	var best *triageVerdict
	for i := 0; i < len(raw); i++ {
		if raw[i] != '{' {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(raw[i:]))
		var obj struct {
			Decision   string   `json:"decision"`
			Confidence *float64 `json:"confidence"`
			Reason     string   `json:"reason"`
		}
		if err := dec.Decode(&obj); err != nil {
			continue
		}
		d := strings.ToLower(strings.TrimSpace(obj.Decision))
		if validTriageDecision(d) {
			conf, omitted := 0.0, true
			if obj.Confidence != nil && validProb(*obj.Confidence) {
				conf, omitted = *obj.Confidence, false
			}
			v := triageVerdict{Decision: d, Confidence: conf, ConfidenceOmitted: omitted, Reason: strings.TrimSpace(obj.Reason)}
			best = &v
		}
		if off := int(dec.InputOffset()); off > 1 {
			i += off - 1
		}
	}
	if best == nil {
		return triageVerdict{}, fmt.Errorf("no valid triage decision JSON in model reply: %.80q", raw)
	}
	return *best, nil
}

func runTriageWithRetry(ctx context.Context, cl *client, prompt string) (triageVerdict, error) {
	var err error
	for attempt := range 3 {
		if attempt > 0 {
			wait := time.Duration(attempt*attempt) * 2 * time.Second
			if _, ok := errors.AsType[err429](err); ok {
				wait = time.Duration(attempt) * 6 * time.Second
			}
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return triageVerdict{}, ctx.Err()
			}
		}
		var v triageVerdict
		v, err = cl.decideTriage(ctx, prompt)
		if err == nil || errors.Is(err, errBudgetExhausted) || isFatalHTTP(err) || ctx.Err() != nil {
			return v, err
		}
	}
	return triageVerdict{}, err
}

func buildTriageResult(c triageCandidate, v triageVerdict) TriageResult {
	return TriageResult{
		Decision:          v.Decision,
		Confidence:        v.Confidence,
		ConfidenceOmitted: v.ConfidenceOmitted,
		Probabilities:     v.Probabilities,
		Reason:            v.Reason,
		Test: TriageTestRef{
			ID:      c.target.ID,
			File:    c.target.File,
			Name:    c.target.Name,
			Line:    c.targetStart,
			EndLine: c.targetEnd,
		},
		Peer: TriageTestRef{
			ID:      c.peer.ID,
			File:    c.peer.File,
			Name:    c.peer.Name,
			Line:    c.peerStart,
			EndLine: c.peerEnd,
		},
		UniqueUnits: c.uniqueUnits,
		TotalUnits:  c.totalUnits,
		SharedUnits: c.sharedUnits,
		Overlap:     c.overlap,
		UnitKind:    c.unitKind,
	}
}

func runTriagePool(ctx context.Context, candidates []triageCandidate, workers int, cl *client, ch *cache, prog *progress) triagePoolResult {
	poolCtx, cancelPool := context.WithCancel(ctx)
	defer cancelPool()
	var (
		mu  sync.Mutex
		res triagePoolResult
	)
	recordErr := func(c triageCandidate, err error) {
		mu.Lock()
		res.errs++
		if isFatalHTTP(err) {
			first := res.fatalErr == nil
			if first {
				res.fatalErr = err
			}
			mu.Unlock()
			if first {
				cancelPool()
				prog.warn(fmt.Sprintf("fatal: %v (stopping remaining candidates)", err))
			}
			return
		}
		show := res.errs <= 5 && poolCtx.Err() == nil
		mu.Unlock()
		if show {
			prog.warn(fmt.Sprintf("warn: %s:%d (%s): %v", c.target.File, c.targetStart, c.target.Name, err))
		}
	}
	runOne := func(c triageCandidate) {
		prog.beginFile(c.target.File)
		defer prog.endFile(c.target.File)
		start := time.Now()
		key := triageCacheKey(cl, c.prompt)
		var v triageVerdict
		cached := ch.getJSON(key, &v) && validTriageVerdict(v)
		if cached {
			if cl.costs != nil {
				cl.costs.recordCachedJob()
			}
			mu.Lock()
			res.cached++
			res.results = append(res.results, buildTriageResult(c, v))
			mu.Unlock()
			prog.tick(time.Since(start), true, fmt.Sprintf("%s:%d · %s", c.target.File, c.targetStart, v.Decision))
			return
		}
		var err error
		v, err = runTriageWithRetry(poolCtx, cl, c.prompt)
		if errors.Is(err, errBudgetExhausted) {
			mu.Lock()
			res.budgetSkipped++
			mu.Unlock()
			prog.tick(0, false, "budget")
			return
		}
		if err != nil {
			recordErr(c, err)
			prog.tick(time.Since(start), false, fmt.Sprintf("%s:%d · error", c.target.File, c.targetStart))
			return
		}
		ch.putJSON(key, v)
		mu.Lock()
		res.results = append(res.results, buildTriageResult(c, v))
		mu.Unlock()
		prog.tick(time.Since(start), false, fmt.Sprintf("%s:%d · %s", c.target.File, c.targetStart, v.Decision))
	}

	jobsCh := make(chan triageCandidate, 64)
	var wg sync.WaitGroup
	nW := max(min(workers, len(candidates)), 1)
	for range nW {
		wg.Go(func() {
			for c := range jobsCh {
				if poolCtx.Err() != nil {
					return
				}
				runOne(c)
			}
		})
	}
submit:
	for _, c := range candidates {
		select {
		case <-poolCtx.Done():
			break submit
		case jobsCh <- c:
			prog.noteSubmit()
		}
	}
	close(jobsCh)
	wg.Wait()
	if ctx.Err() != nil {
		res.interrupted = true
	}
	return res
}
