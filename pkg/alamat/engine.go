package alamat

import (
	"fmt"
	"strings"
	"time"
)

// Engine is the high-speed Indonesian Address Normalizer & Administrative Wilayah Engine.
// It is safe for concurrent read/Parse calls from multiple goroutines.
type Engine struct {
	index *wilayahIndex
	count int
}

// NewDefaultEngine creates an Engine backed by the embedded curated Kemendagri/BPS dataset.
func NewDefaultEngine() (*Engine, error) {
	records, err := LoadEmbeddedDataset()
	if err != nil {
		return nil, err
	}
	return NewEngine(records), nil
}

// NewEngineFromFile creates an Engine backed by a custom JSON or CSV Kemendagri/BPS dataset.
// If allowedBaseDir is non-empty, filePath is strictly restricted within allowedBaseDir.
func NewEngineFromFile(filePath string, allowedBaseDir string) (*Engine, error) {
	records, err := LoadDatasetFile(filePath, allowedBaseDir)
	if err != nil {
		return nil, err
	}
	return NewEngine(records), nil
}

// NewEngine creates an Engine from an in-memory slice of WilayahRecord.
func NewEngine(records []WilayahRecord) *Engine {
	return &Engine{
		index: newWilayahIndex(records),
		count: len(records),
	}
}

// RecordCount returns the number of administrative wilayah records indexed in the engine.
func (e *Engine) RecordCount() int {
	return e.count
}

// Parse parses, normalizes, and matches a raw Indonesian address string into structured JSON data.
func (e *Engine) Parse(raw string, opts *ParseOptions) ParseResult {
	start := time.Now()

	topK := 3
	includeHints := false
	if opts != nil {
		if opts.TopCandidates > 0 {
			topK = opts.TopCandidates
		}
		includeHints = opts.IncludeHints
	}

	parsed := parseAddressStructure(raw)
	matched := e.index.match(parsed, topK)

	// If street accidentally absorbed trailing wilayah words (common in comma-less addresses
	// without No/Gang/RT), strip matched wilayah tokens from the tail of Street.
	if parsed.Components.Street != "" && len(matched.MatchedTok) > 0 && parsed.Residual == "" {
		parsed.Components.Street = trimWilayahTailFromStreet(parsed.Components.Street, matched.MatchedTok)
	}

	// Fill postal code from matched wilayah if input lacked one
	if parsed.Components.PostalCode == "" && matched.Best != nil && matched.Best.PostalCode != "" {
		parsed.Components.PostalCode = matched.Best.PostalCode
	}

	// Compute parse completeness score
	completeness := computeParseCompleteness(parsed.Components, matched.Best)
	overall := round2(matched.Score*0.65 + completeness*0.35)
	if matched.Best == nil {
		overall = round2(completeness * 0.40)
	}

	warnings := append([]string{}, parsed.Warnings...)
	warnings = append(warnings, matched.Warnings...)

	normalized := FormatCanonical(parsed.Components, matched.Best)

	res := ParseResult{
		Raw:        raw,
		Normalized: normalized,
		Components: parsed.Components,
		Wilayah:    matched.Best,
		Confidence: ConfidenceMetrics{
			Overall:           overall,
			WilayahMatch:      matched.Score,
			ParseCompleteness: completeness,
			MatchMethod:       matched.Method,
		},
		Candidates: matched.Candidates,
		Warnings:   warnings,
		LatencyUS:  time.Since(start).Microseconds(),
	}

	if includeHints && (parsed.Hints != AdminHints{}) {
		h := parsed.Hints
		res.AdminHints = &h
	}

	return res
}

// ParseBatch parses a slice of raw address strings.
func (e *Engine) ParseBatch(addresses []string, opts *ParseOptions) []ParseResult {
	results := make([]ParseResult, len(addresses))
	for i, addr := range addresses {
		results[i] = e.Parse(addr, opts)
	}
	return results
}

// SearchWilayah searches the administrative wilayah dataset by free-text query or postal code.
func (e *Engine) SearchWilayah(query string, limit int) []WilayahCandidate {
	clean, _ := SanitizeInput(query)
	if clean == "" {
		return nil
	}
	return e.index.search(clean, limit)
}

// FormatCanonical builds a clean, standardized Indonesian logistics address string.
func FormatCanonical(c AddressComponents, w *MatchedWilayah) string {
	var micro []string
	if c.Complex != "" {
		micro = append(micro, c.Complex)
	}
	if c.Street != "" {
		micro = append(micro, c.Street)
	}
	if c.Alley != "" {
		micro = append(micro, c.Alley)
	}
	if c.Block != "" {
		micro = append(micro, "Blok "+c.Block)
	}
	if c.Kavling != "" {
		micro = append(micro, "Kav. "+c.Kavling)
	}
	if c.HouseNumber != "" {
		micro = append(micro, "No. "+c.HouseNumber)
	}
	if c.Floor != "" {
		micro = append(micro, "Lt. "+c.Floor)
	}
	if c.Unit != "" {
		micro = append(micro, "Unit "+c.Unit)
	}

	var parts []string
	if len(micro) > 0 {
		parts = append(parts, strings.Join(micro, " "))
	}

	if c.RT != "" && c.RW != "" {
		parts = append(parts, fmt.Sprintf("RT %s/RW %s", c.RT, c.RW))
	} else if c.RT != "" {
		parts = append(parts, fmt.Sprintf("RT %s", c.RT))
	} else if c.RW != "" {
		parts = append(parts, fmt.Sprintf("RW %s", c.RW))
	}

	if w != nil {
		if w.Subdistrict != "" {
			parts = append(parts, "Kel. "+w.Subdistrict)
		}
		if w.District != "" {
			parts = append(parts, "Kec. "+w.District)
		}
		if w.Regency != "" {
			parts = append(parts, w.Regency)
		}
		if w.Province != "" {
			provPart := w.Province
			postal := c.PostalCode
			if postal == "" {
				postal = w.PostalCode
			}
			if postal != "" {
				provPart += " " + postal
			}
			parts = append(parts, provPart)
		}
	} else if c.PostalCode != "" {
		parts = append(parts, c.PostalCode)
	}

	if c.Landmark != "" {
		parts = append(parts, "("+c.Landmark+")")
	}

	return strings.Join(parts, ", ")
}

func computeParseCompleteness(c AddressComponents, w *MatchedWilayah) float64 {
	score := 0.0
	if c.Street != "" || c.Complex != "" {
		score += 0.35
	}
	if c.HouseNumber != "" || c.Block != "" || c.Kavling != "" || c.Unit != "" {
		score += 0.20
	}
	if c.RT != "" || c.RW != "" {
		score += 0.10
	}
	if c.PostalCode != "" {
		score += 0.10
	}
	if w != nil {
		switch w.MatchedLevel {
		case "subdistrict":
			score += 0.25
		case "district":
			score += 0.18
		case "regency":
			score += 0.12
		case "province":
			score += 0.06
		}
	}
	if score > 1.0 {
		score = 1.0
	}
	return round2(score)
}

func trimWilayahTailFromStreet(street string, matchedTok map[string]bool) string {
	words := strings.Fields(street)
	// Keep at least "Jalan <Name>" (2 words)
	for len(words) > 2 {
		lastLow := strings.ToLower(words[len(words)-1])
		expanded := ExpandAliases(lastLow)
		if matchedTok[lastLow] || matchedTok[expanded] {
			words = words[:len(words)-1]
			continue
		}
		break
	}
	return strings.Join(words, " ")
}
