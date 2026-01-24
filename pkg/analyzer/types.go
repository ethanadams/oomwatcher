// Package analyzer provides automatic leak detection by analyzing heap dump diffs
package analyzer

import "time"

// LeakAnalysis represents the complete analysis of two heap dumps
type LeakAnalysis struct {
	BaseID      string          `json:"base_id"`
	CompareID   string          `json:"compare_id"`
	BaseCapturedAt    time.Time `json:"base_captured_at"`
	CompareCapturedAt time.Time `json:"compare_captured_at"`
	TimeDelta   float64         `json:"time_delta_hours"`

	// Memory metrics
	BaseMemoryBytes    int64   `json:"base_memory_bytes"`
	CompareMemoryBytes int64   `json:"compare_memory_bytes"`
	GrowthBytes        int64   `json:"growth_bytes"`
	GrowthPercent      float64 `json:"growth_percent"`
	GrowthRateMBPerHour float64 `json:"growth_rate_mb_per_hour"`

	// Findings
	LeakCandidates []LeakCandidate `json:"leak_candidates"`
	Summary        string          `json:"summary"`
	Recommendation string          `json:"recommendation"`
}

// LeakCandidate represents a potential memory leak source
type LeakCandidate struct {
	Function      string          `json:"function"`
	SourceFile    string          `json:"source_file,omitempty"`
	Line          int             `json:"line,omitempty"`

	// Growth metrics
	BaseBytes     int64           `json:"base_bytes"`
	CompareBytes  int64           `json:"compare_bytes"`
	GrowthBytes   int64           `json:"growth_bytes"`
	GrowthPercent float64         `json:"growth_percent"`

	// Leak scoring
	Confidence    ConfidenceLevel `json:"confidence"`
	Severity      SeverityLevel   `json:"severity"`
	Score         float64         `json:"score"` // 0-100

	// Analysis
	Category      LeakCategory    `json:"category"`
	Reason        string          `json:"reason"`
	Suggestion    string          `json:"suggestion"`
	Evidence      []string        `json:"evidence,omitempty"`
}

// ConfidenceLevel indicates how certain we are this is a leak
type ConfidenceLevel string

const (
	ConfidenceHigh   ConfidenceLevel = "HIGH"
	ConfidenceMedium ConfidenceLevel = "MEDIUM"
	ConfidenceLow    ConfidenceLevel = "LOW"
)

// SeverityLevel indicates the impact of the leak
type SeverityLevel string

const (
	SeverityCritical SeverityLevel = "CRITICAL" // >100MB growth
	SeverityHigh     SeverityLevel = "HIGH"     // 50-100MB growth
	SeverityMedium   SeverityLevel = "MEDIUM"   // 10-50MB growth
	SeverityLow      SeverityLevel = "LOW"      // <10MB growth
)

// LeakCategory classifies the type of leak
type LeakCategory string

const (
	CategoryGoroutineLeak     LeakCategory = "GOROUTINE_LEAK"
	CategoryConnectionLeak    LeakCategory = "CONNECTION_LEAK"
	CategoryCacheGrowth       LeakCategory = "CACHE_GROWTH"
	CategoryBufferGrowth      LeakCategory = "BUFFER_GROWTH"
	CategoryStringConcatenation LeakCategory = "STRING_CONCATENATION"
	CategorySliceGrowth       LeakCategory = "SLICE_GROWTH"
	CategoryMapGrowth         LeakCategory = "MAP_GROWTH"
	CategoryClosureLeak       LeakCategory = "CLOSURE_LEAK"
	CategoryUnknown           LeakCategory = "UNKNOWN"
)
