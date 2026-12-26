package claude

// NormalizeCacheCreationSplit fits the 5m/1h cache-write split under totalTokens:
// the 1h tier stays as reported (capped at the total) and 5m takes the rest, so
// an over-reported split can never bill the same writes twice.
func NormalizeCacheCreationSplit(totalTokens int, tokens5m int, tokens1h int) (int, int) {
	// A missing aggregate total means the caller only knows the split; nothing
	// to fit it under.
	if totalTokens <= 0 {
		return tokens5m, tokens1h
	}
	tokens1h = min(max(tokens1h, 0), totalTokens)
	tokens5m = max(tokens5m, 0)
	remainder := totalTokens - tokens5m - tokens1h
	if remainder < 0 {
		tokens5m = totalTokens - tokens1h
		remainder = 0
	}
	return tokens5m + remainder, tokens1h
}
