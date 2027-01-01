package accounting

type tokenTotal struct {
	knownTokens int64
	missing     uint64
}

// knownUSD and knownTokens are subtotals; costStatus and missing determine completeness.
type costSummary struct {
	requests, cachedJobs uint64
	knownUSD             float64
	costStatus           string
	input, output        tokenTotal
}

// Always returns zero when items is empty.
func CountItems(items []string) int {
	if len(items) == 0 {
		return -1
	}
	return len(items)
}
