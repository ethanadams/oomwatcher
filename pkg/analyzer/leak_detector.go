package analyzer

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"sort"
	"time"

	"github.com/google/pprof/profile"
)

// LeakDetector analyzes heap dumps to identify memory leaks
type LeakDetector struct {
	// Thresholds for detection
	MinGrowthBytes      int64   // Minimum growth to consider (default: 1MB)
	MinGrowthPercent    float64 // Minimum growth % to consider (default: 10%)
	HighConfidenceBytes int64   // Growth for high confidence (default: 50MB)
	CriticalBytes       int64   // Growth for critical severity (default: 100MB)
}

// NewLeakDetector creates a new leak detector with default thresholds
func NewLeakDetector() *LeakDetector {
	return &LeakDetector{
		MinGrowthBytes:      1 * 1024 * 1024,  // 1MB
		MinGrowthPercent:    10.0,
		HighConfidenceBytes: 50 * 1024 * 1024, // 50MB
		CriticalBytes:       100 * 1024 * 1024, // 100MB
	}
}

// AnalyzeDumps compares two heap dumps and identifies leak candidates
func (d *LeakDetector) AnalyzeDumps(basePath, comparePath string, baseTime, compareTime time.Time) (*LeakAnalysis, error) {
	// Parse both profiles
	baseProfile, err := parseProfile(basePath)
	if err != nil {
		return nil, fmt.Errorf("parsing base profile: %w", err)
	}

	compareProfile, err := parseProfile(comparePath)
	if err != nil {
		return nil, fmt.Errorf("parsing compare profile: %w", err)
	}

	// Calculate time delta
	timeDelta := compareTime.Sub(baseTime).Hours()
	if timeDelta <= 0 {
		timeDelta = 1.0 // Avoid division by zero
	}

	// Extract allocation data
	baseAllocs := extractAllocations(baseProfile)
	compareAllocs := extractAllocations(compareProfile)

	// Calculate deltas
	deltas := calculateDeltas(baseAllocs, compareAllocs)

	// Filter significant deltas
	significant := filterSignificantDeltas(deltas, d.MinGrowthBytes, d.MinGrowthPercent)

	// Apply leak detection heuristics
	candidates := d.detectLeaks(significant, timeDelta)

	// Sort by score (highest first)
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].Score > candidates[j].Score
	})

	// Calculate total memory growth
	baseTotal := getTotalBytes(baseAllocs)
	compareTotal := getTotalBytes(compareAllocs)
	growthBytes := compareTotal - baseTotal
	growthPercent := 0.0
	if baseTotal > 0 {
		growthPercent = float64(growthBytes) / float64(baseTotal) * 100
	}
	growthRateMBPerHour := float64(growthBytes) / (1024 * 1024) / timeDelta

	analysis := &LeakAnalysis{
		BaseCapturedAt:      baseTime,
		CompareCapturedAt:   compareTime,
		TimeDelta:           timeDelta,
		BaseMemoryBytes:     baseTotal,
		CompareMemoryBytes:  compareTotal,
		GrowthBytes:         growthBytes,
		GrowthPercent:       growthPercent,
		GrowthRateMBPerHour: growthRateMBPerHour,
		LeakCandidates:      candidates,
	}

	// Generate summary and recommendation
	analysis.Summary = d.generateSummary(analysis)
	analysis.Recommendation = d.generateRecommendation(analysis)

	return analysis, nil
}

// FunctionAllocation represents memory allocated by a function
type FunctionAllocation struct {
	Function   string
	SourceFile string
	Line       int
	Bytes      int64
}

// AllocationDelta represents the change in allocation for a function
type AllocationDelta struct {
	Function      string
	SourceFile    string
	Line          int
	BaseBytes     int64
	CompareBytes  int64
	GrowthBytes   int64
	GrowthPercent float64
}

func parseProfile(path string) (*profile.Profile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}

	return profile.Parse(bytes.NewReader(data))
}

func extractAllocations(prof *profile.Profile) map[string]*FunctionAllocation {
	allocs := make(map[string]*FunctionAllocation)

	// Find the "inuse_space" sample type (current memory usage)
	// NOTE: We specifically use inuse_space, NOT alloc_space
	// alloc_space is cumulative (includes freed memory) and will show huge numbers
	// inuse_space is current actual memory usage
	sampleIndex := -1
	for i, st := range prof.SampleType {
		if st.Type == "inuse_space" {
			sampleIndex = i
			break
		}
	}

	if sampleIndex == -1 {
		return allocs
	}

	// Aggregate allocations by function
	for _, sample := range prof.Sample {
		if len(sample.Value) <= sampleIndex {
			continue
		}

		bytes := sample.Value[sampleIndex]
		if bytes <= 0 {
			continue
		}

		// Get the innermost function (top of stack)
		if len(sample.Location) == 0 {
			continue
		}

		loc := sample.Location[0]
		if len(loc.Line) == 0 {
			continue
		}

		line := loc.Line[0]
		funcName := line.Function.Name
		fileName := line.Function.Filename
		lineNo := int(line.Line)

		key := funcName
		if existing, ok := allocs[key]; ok {
			existing.Bytes += bytes
		} else {
			allocs[key] = &FunctionAllocation{
				Function:   funcName,
				SourceFile: fileName,
				Line:       lineNo,
				Bytes:      bytes,
			}
		}
	}

	return allocs
}

func calculateDeltas(base, compare map[string]*FunctionAllocation) []AllocationDelta {
	deltas := make([]AllocationDelta, 0)

	// Functions in compare (new or growing)
	for fn, compareAlloc := range compare {
		baseAlloc, existed := base[fn]
		baseBytes := int64(0)
		if existed {
			baseBytes = baseAlloc.Bytes
		}

		growthBytes := compareAlloc.Bytes - baseBytes
		growthPercent := 0.0
		if baseBytes > 0 {
			growthPercent = float64(growthBytes) / float64(baseBytes) * 100
		} else if growthBytes > 0 {
			growthPercent = 100.0 // New allocation
		}

		deltas = append(deltas, AllocationDelta{
			Function:      compareAlloc.Function,
			SourceFile:    compareAlloc.SourceFile,
			Line:          compareAlloc.Line,
			BaseBytes:     baseBytes,
			CompareBytes:  compareAlloc.Bytes,
			GrowthBytes:   growthBytes,
			GrowthPercent: growthPercent,
		})
	}

	return deltas
}

func filterSignificantDeltas(deltas []AllocationDelta, minBytes int64, minPercent float64) []AllocationDelta {
	significant := make([]AllocationDelta, 0)
	for _, delta := range deltas {
		if delta.GrowthBytes >= minBytes && delta.GrowthPercent >= minPercent {
			significant = append(significant, delta)
		}
	}
	return significant
}

func getTotalBytes(allocs map[string]*FunctionAllocation) int64 {
	total := int64(0)
	for _, alloc := range allocs {
		total += alloc.Bytes
	}
	return total
}

func (d *LeakDetector) detectLeaks(deltas []AllocationDelta, timeDelta float64) []LeakCandidate {
	candidates := make([]LeakCandidate, 0)

	for _, delta := range deltas {
		candidate := d.analyzeFunction(delta, timeDelta)
		candidates = append(candidates, candidate)
	}

	return candidates
}

func (d *LeakDetector) analyzeFunction(delta AllocationDelta, timeDelta float64) LeakCandidate {
	candidate := LeakCandidate{
		Function:      delta.Function,
		SourceFile:    delta.SourceFile,
		Line:          delta.Line,
		BaseBytes:     delta.BaseBytes,
		CompareBytes:  delta.CompareBytes,
		GrowthBytes:   delta.GrowthBytes,
		GrowthPercent: delta.GrowthPercent,
		Evidence:      make([]string, 0),
	}

	// Determine severity based on absolute growth
	candidate.Severity = d.calculateSeverity(delta.GrowthBytes)

	// Apply heuristics to determine category and confidence
	d.applyHeuristics(&candidate, timeDelta)

	// Calculate overall score
	candidate.Score = d.calculateScore(&candidate)

	return candidate
}

func (d *LeakDetector) calculateSeverity(growthBytes int64) SeverityLevel {
	if growthBytes >= d.CriticalBytes {
		return SeverityCritical
	} else if growthBytes >= d.HighConfidenceBytes {
		return SeverityHigh
	} else if growthBytes >= 10*1024*1024 {
		return SeverityMedium
	}
	return SeverityLow
}

func (d *LeakDetector) calculateScore(candidate *LeakCandidate) float64 {
	score := 0.0

	// Base score on growth magnitude
	mbGrowth := float64(candidate.GrowthBytes) / (1024 * 1024)
	score += mbGrowth * 2 // 2 points per MB

	// Bonus for high percentage growth
	if candidate.GrowthPercent > 200 {
		score += 30
	} else if candidate.GrowthPercent > 100 {
		score += 20
	} else if candidate.GrowthPercent > 50 {
		score += 10
	}

	// Bonus based on confidence
	switch candidate.Confidence {
	case ConfidenceHigh:
		score *= 1.5
	case ConfidenceMedium:
		score *= 1.2
	}

	// Bonus for known leak patterns
	if candidate.Category != CategoryUnknown {
		score += 15
	}

	// Cap at 100
	if score > 100 {
		score = 100
	}

	return score
}

func (d *LeakDetector) generateSummary(analysis *LeakAnalysis) string {
	if len(analysis.LeakCandidates) == 0 {
		return "No significant memory leaks detected"
	}

	highConfidence := 0
	for _, c := range analysis.LeakCandidates {
		if c.Confidence == ConfidenceHigh {
			highConfidence++
		}
	}

	growthMB := float64(analysis.GrowthBytes) / (1024 * 1024)

	if highConfidence > 0 {
		return fmt.Sprintf("%d high-confidence leak(s) detected, growing at %.1f MB/hour (total growth: %.1f MB)",
			highConfidence, analysis.GrowthRateMBPerHour, growthMB)
	}

	return fmt.Sprintf("%d potential leak(s) detected, growing at %.1f MB/hour (total growth: %.1f MB)",
		len(analysis.LeakCandidates), analysis.GrowthRateMBPerHour, growthMB)
}

func (d *LeakDetector) generateRecommendation(analysis *LeakAnalysis) string {
	if len(analysis.LeakCandidates) == 0 {
		return "Memory usage is stable. Continue monitoring."
	}

	// Get highest confidence candidate
	topCandidate := analysis.LeakCandidates[0]

	critical := 0
	for _, c := range analysis.LeakCandidates {
		if c.Severity == SeverityCritical {
			critical++
		}
	}

	if critical > 0 {
		return fmt.Sprintf("URGENT: Investigate %s immediately - %s. %s",
			topCandidate.Function, topCandidate.Reason, topCandidate.Suggestion)
	}

	if topCandidate.Confidence == ConfidenceHigh {
		return fmt.Sprintf("Focus on %s - %s. %s",
			topCandidate.Function, topCandidate.Reason, topCandidate.Suggestion)
	}

	return fmt.Sprintf("Review top candidates: %s and similar functions",
		topCandidate.Function)
}
