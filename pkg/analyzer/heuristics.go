package analyzer

import (
	"fmt"
	"strings"
)

// applyHeuristics applies pattern matching and heuristics to identify leak types
func (d *LeakDetector) applyHeuristics(candidate *LeakCandidate, timeDelta float64) {
	funcName := strings.ToLower(candidate.Function)
	sourcePath := strings.ToLower(candidate.SourceFile)

	// Start with low confidence and unknown category
	candidate.Confidence = ConfidenceLow
	candidate.Category = CategoryUnknown

	// Apply pattern-based detection rules
	d.detectGoroutineLeak(candidate, funcName, sourcePath)
	d.detectConnectionLeak(candidate, funcName, sourcePath)
	d.detectCacheGrowth(candidate, funcName, sourcePath)
	d.detectBufferGrowth(candidate, funcName, sourcePath)
	d.detectStringConcatenation(candidate, funcName, sourcePath)
	d.detectSliceGrowth(candidate, funcName, sourcePath)
	d.detectMapGrowth(candidate, funcName, sourcePath)
	d.detectClosureLeak(candidate, funcName, sourcePath)

	// Upgrade confidence based on growth characteristics
	d.upgradeConfidenceBasedOnGrowth(candidate, timeDelta)

	// If still unknown, apply generic analysis
	if candidate.Category == CategoryUnknown {
		d.applyGenericAnalysis(candidate)
	}
}

func (d *LeakDetector) detectGoroutineLeak(candidate *LeakCandidate, funcName, sourcePath string) {
	// Goroutine stack allocations
	patterns := []string{
		"runtime.newstack",
		"runtime.morestack",
		"runtime.newproc",
		"runtime.goexit",
	}

	for _, pattern := range patterns {
		if strings.Contains(funcName, pattern) {
			candidate.Category = CategoryGoroutineLeak
			candidate.Confidence = ConfidenceHigh
			candidate.Reason = "Goroutine stack growth detected - likely goroutine leak"
			candidate.Suggestion = "Check for goroutines that never exit. Use runtime.NumGoroutine() to monitor count. Look for missing channel closes or context cancellations."
			candidate.Evidence = append(candidate.Evidence, "Runtime stack allocation pattern detected")

			mbGrowth := float64(candidate.GrowthBytes) / (1024 * 1024)
			estimatedGoroutines := int64(mbGrowth / 0.002) // Typical goroutine stack: ~2KB
			candidate.Evidence = append(candidate.Evidence,
				fmt.Sprintf("Estimated ~%d leaked goroutines", estimatedGoroutines))
			return
		}
	}

	// User code spawning goroutines
	if strings.Contains(sourcePath, "go func") || strings.Contains(funcName, ".func") {
		if candidate.GrowthBytes > 1024*1024 { // > 1MB
			candidate.Category = CategoryGoroutineLeak
			candidate.Confidence = ConfidenceMedium
			candidate.Reason = "Anonymous function/closure with significant growth"
			candidate.Suggestion = "Check for goroutine leaks. Ensure all goroutines have exit conditions."
			candidate.Evidence = append(candidate.Evidence, "Anonymous function pattern detected")
		}
	}
}

func (d *LeakDetector) detectConnectionLeak(candidate *LeakCandidate, funcName, sourcePath string) {
	patterns := []string{
		"net/http.(*persistconn)",
		"net/http.(*transport)",
		"net/http.(*conn)",
		"database/sql.(*db)",
		"bufio.newreader",
		"bufio.newwriter",
	}

	for _, pattern := range patterns {
		if strings.Contains(funcName, pattern) {
			candidate.Category = CategoryConnectionLeak
			candidate.Confidence = ConfidenceHigh
			candidate.Reason = "HTTP/database connection growth detected"
			candidate.Suggestion = "Ensure response bodies are closed (defer resp.Body.Close()). Check for proper connection pool configuration. Verify database connections are released."
			candidate.Evidence = append(candidate.Evidence, "Network/database connection pattern detected")
			return
		}
	}

	if strings.Contains(sourcePath, "net/http") || strings.Contains(sourcePath, "database/sql") {
		if candidate.GrowthBytes > 10*1024*1024 { // > 10MB
			candidate.Category = CategoryConnectionLeak
			candidate.Confidence = ConfidenceMedium
			candidate.Reason = "Significant growth in network/database layer"
			candidate.Suggestion = "Review connection handling and ensure proper cleanup"
			candidate.Evidence = append(candidate.Evidence, "Network layer growth detected")
		}
	}
}

func (d *LeakDetector) detectCacheGrowth(candidate *LeakCandidate, funcName, sourcePath string) {
	cachePatterns := []string{
		"cache",
		"lru",
		"ttl",
		"memoize",
		"store",
	}

	for _, pattern := range cachePatterns {
		if strings.Contains(funcName, pattern) || strings.Contains(sourcePath, pattern) {
			candidate.Category = CategoryCacheGrowth
			candidate.Confidence = ConfidenceHigh
			candidate.Reason = "Unbounded cache growth detected"
			candidate.Suggestion = "Add size limit to cache (max entries or max bytes). Implement LRU or TTL-based eviction policy. Consider using a bounded cache library."
			candidate.Evidence = append(candidate.Evidence, "Cache-related function detected")

			if candidate.GrowthPercent > 100 {
				candidate.Evidence = append(candidate.Evidence,
					fmt.Sprintf("Cache doubled in size (%.0f%% growth)", candidate.GrowthPercent))
			}
			return
		}
	}
}

func (d *LeakDetector) detectBufferGrowth(candidate *LeakCandidate, funcName, sourcePath string) {
	bufferPatterns := []string{
		"bytes.buffer",
		"strings.builder",
		"bufio",
	}

	for _, pattern := range bufferPatterns {
		if strings.Contains(funcName, pattern) {
			candidate.Category = CategoryBufferGrowth
			candidate.Confidence = ConfidenceMedium
			candidate.Reason = "Buffer/string builder growth detected"
			candidate.Suggestion = "Reset or reuse buffers. Consider pooling with sync.Pool. Avoid unbounded buffer accumulation."
			candidate.Evidence = append(candidate.Evidence, "Buffer allocation pattern detected")
			return
		}
	}
}

func (d *LeakDetector) detectStringConcatenation(candidate *LeakCandidate, funcName, sourcePath string) {
	if strings.Contains(funcName, "string") && strings.Contains(funcName, "concat") {
		candidate.Category = CategoryStringConcatenation
		candidate.Confidence = ConfidenceMedium
		candidate.Reason = "String concatenation in loop detected"
		candidate.Suggestion = "Use strings.Builder or bytes.Buffer instead of += for string concatenation"
		candidate.Evidence = append(candidate.Evidence, "String concatenation pattern detected")
		return
	}

	// Detect via growth pattern: many small string allocations
	if strings.Contains(funcName, "string") && candidate.GrowthPercent > 200 {
		candidate.Category = CategoryStringConcatenation
		candidate.Confidence = ConfidenceLow
		candidate.Reason = "Significant string allocation growth"
		candidate.Suggestion = "Review string handling code for inefficient concatenation"
		candidate.Evidence = append(candidate.Evidence, "High string growth rate")
	}
}

func (d *LeakDetector) detectSliceGrowth(candidate *LeakCandidate, funcName, sourcePath string) {
	slicePatterns := []string{
		"makeslice",
		"growslice",
		"append",
	}

	for _, pattern := range slicePatterns {
		if strings.Contains(funcName, pattern) {
			if candidate.GrowthBytes > 20*1024*1024 { // > 20MB
				candidate.Category = CategorySliceGrowth
				candidate.Confidence = ConfidenceMedium
				candidate.Reason = "Unbounded slice growth detected"
				candidate.Suggestion = "Add capacity limits to slices. Clear old entries periodically. Consider using a ring buffer for bounded collections."
				candidate.Evidence = append(candidate.Evidence, "Slice growth pattern detected")
				return
			}
		}
	}
}

func (d *LeakDetector) detectMapGrowth(candidate *LeakCandidate, funcName, sourcePath string) {
	mapPatterns := []string{
		"makemap",
		"mapassign",
		"mapaccess",
	}

	for _, pattern := range mapPatterns {
		if strings.Contains(funcName, pattern) {
			if candidate.GrowthBytes > 20*1024*1024 { // > 20MB
				candidate.Category = CategoryMapGrowth
				candidate.Confidence = ConfidenceMedium
				candidate.Reason = "Unbounded map growth detected"
				candidate.Suggestion = "Add size limits to maps. Implement periodic cleanup of old entries. Consider using a TTL-based map implementation."
				candidate.Evidence = append(candidate.Evidence, "Map growth pattern detected")

				// Estimate number of entries (rough estimate)
				avgEntrySize := int64(100) // bytes per entry (key + value + overhead)
				estimatedEntries := candidate.GrowthBytes / avgEntrySize
				candidate.Evidence = append(candidate.Evidence,
					fmt.Sprintf("Estimated ~%d new map entries", estimatedEntries))
				return
			}
		}
	}
}

func (d *LeakDetector) detectClosureLeak(candidate *LeakCandidate, funcName, sourcePath string) {
	// Anonymous functions and closures
	if strings.Contains(funcName, ".func") || strings.Contains(funcName, "closure") {
		if candidate.GrowthBytes > 5*1024*1024 { // > 5MB
			candidate.Category = CategoryClosureLeak
			candidate.Confidence = ConfidenceMedium
			candidate.Reason = "Closure/anonymous function growth detected"
			candidate.Suggestion = "Check for captured variables in closures that prevent garbage collection. Avoid creating closures in loops."
			candidate.Evidence = append(candidate.Evidence, "Closure allocation detected")
		}
	}
}

func (d *LeakDetector) upgradeConfidenceBasedOnGrowth(candidate *LeakCandidate, timeDelta float64) {
	// Very large growth is high confidence regardless of pattern
	if candidate.GrowthBytes > d.HighConfidenceBytes {
		if candidate.Confidence == ConfidenceLow {
			candidate.Confidence = ConfidenceMedium
		}
	}

	// Extreme growth percentage is suspicious
	if candidate.GrowthPercent > 500 {
		candidate.Confidence = ConfidenceHigh
		candidate.Evidence = append(candidate.Evidence,
			fmt.Sprintf("Extreme growth rate: %.0f%%", candidate.GrowthPercent))
	}

	// Fast growth rate
	growthRateMB := float64(candidate.GrowthBytes) / (1024 * 1024) / timeDelta
	if growthRateMB > 50 { // > 50 MB/hour
		if candidate.Confidence != ConfidenceHigh {
			candidate.Confidence = ConfidenceMedium
		}
		candidate.Evidence = append(candidate.Evidence,
			fmt.Sprintf("Rapid growth: %.1f MB/hour", growthRateMB))
	}
}

func (d *LeakDetector) applyGenericAnalysis(candidate *LeakCandidate) {
	mbGrowth := float64(candidate.GrowthBytes) / (1024 * 1024)

	if candidate.GrowthBytes > d.CriticalBytes {
		candidate.Confidence = ConfidenceHigh
		candidate.Reason = fmt.Sprintf("Critical memory growth: %.1f MB", mbGrowth)
		candidate.Suggestion = "Investigate this function immediately. Review all allocations and ensure proper cleanup."
	} else if candidate.GrowthBytes > d.HighConfidenceBytes {
		candidate.Confidence = ConfidenceMedium
		candidate.Reason = fmt.Sprintf("Significant memory growth: %.1f MB", mbGrowth)
		candidate.Suggestion = "Review allocation patterns and lifecycle management in this function."
	} else {
		candidate.Reason = fmt.Sprintf("Moderate memory growth: %.1f MB", mbGrowth)
		candidate.Suggestion = "Monitor this function. May be normal growth or a slow leak."
	}

	candidate.Evidence = append(candidate.Evidence,
		fmt.Sprintf("Growth: %.1f MB (%.0f%%)", mbGrowth, candidate.GrowthPercent))
}
