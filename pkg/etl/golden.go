package etl

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/dendydandees/lokabaku/pkg/alamat"
)

// GoldenCase defines a single real-world Indonesian address regression test case.
type GoldenCase struct {
	Name               string  `json:"name"`
	Input              string  `json:"input"`
	ExpectedKemendagri string  `json:"expected_kemendagri"`
	ExpectedBPS        string  `json:"expected_bps,omitempty"`
	ExpectedPostal     string  `json:"expected_postal,omitempty"`
	ExpectedLevel      string  `json:"expected_level,omitempty"`
	MinConfidence      float64 `json:"min_confidence,omitempty"`
}

// GoldenFailure records why a specific golden address failed against a candidate dataset.
type GoldenFailure struct {
	Name               string  `json:"name"`
	Input              string  `json:"input"`
	ExpectedKemendagri string  `json:"expected_kemendagri"`
	ActualKemendagri   string  `json:"actual_kemendagri"`
	ActualConfidence   float64 `json:"actual_confidence"`
	Reasons            []string `json:"reasons"`
}

// GoldenReport summarizes the golden address regression suite execution.
type GoldenReport struct {
	Total        int             `json:"total"`
	Passed       int             `json:"passed"`
	Failed       int             `json:"failed"`
	PassPct      float64         `json:"pass_pct"`
	P95LatencyUS int64           `json:"p95_latency_us"`
	Failures     []GoldenFailure `json:"failures,omitempty"`
}

// RunGoldenSuite loads a candidate dataset file and evaluates all golden cases against it.
func RunGoldenSuite(datasetPath, goldenPath, allowedBaseDir string) (GoldenReport, error) {
	recs, err := alamat.LoadDatasetFile(datasetPath, allowedBaseDir)
	if err != nil {
		return GoldenReport{}, fmt.Errorf("load dataset for golden suite: %w", err)
	}
	return RunGoldenSuiteWithRecords(recs, goldenPath, allowedBaseDir)
}

// RunGoldenSuiteWithRecords evaluates all golden cases against an already-loaded slice of records.
func RunGoldenSuiteWithRecords(records []alamat.WilayahRecord, goldenPath, allowedBaseDir string) (GoldenReport, error) {
	data, _, _, err := safeReadFile(goldenPath, []string{".json"}, allowedBaseDir)
	if err != nil {
		return GoldenReport{}, fmt.Errorf("read golden suite: %w", err)
	}

	var cases []GoldenCase
	if err := json.Unmarshal(data, &cases); err != nil {
		return GoldenReport{}, fmt.Errorf("parse golden suite json: %w", err)
	}

	eng := alamat.NewEngine(records)
	report := GoldenReport{
		Total: len(cases),
	}

	latencies := make([]int64, 0, len(cases))
	for _, tc := range cases {
		t0 := time.Now()
		res := eng.Parse(tc.Input, &alamat.ParseOptions{TopCandidates: 3})
		latencies = append(latencies, time.Since(t0).Microseconds())

		var reasons []string
		actualKem := ""
		if res.Wilayah == nil {
			reasons = append(reasons, "wilayah unmatched (nil)")
		} else {
			actualKem = res.Wilayah.KemendagriCode
			if tc.ExpectedKemendagri != "" && res.Wilayah.KemendagriCode != tc.ExpectedKemendagri {
				reasons = append(reasons, fmt.Sprintf("kemendagri=%q want %q", res.Wilayah.KemendagriCode, tc.ExpectedKemendagri))
			}
			if tc.ExpectedBPS != "" && res.Wilayah.BPSCode != tc.ExpectedBPS {
				reasons = append(reasons, fmt.Sprintf("bps=%q want %q", res.Wilayah.BPSCode, tc.ExpectedBPS))
			}
			if tc.ExpectedPostal != "" && res.Wilayah.PostalCode != tc.ExpectedPostal {
				reasons = append(reasons, fmt.Sprintf("postal=%q want %q", res.Wilayah.PostalCode, tc.ExpectedPostal))
			}
			if tc.ExpectedLevel != "" && !strings.EqualFold(res.Wilayah.MatchedLevel, tc.ExpectedLevel) {
				reasons = append(reasons, fmt.Sprintf("level=%q want %q", res.Wilayah.MatchedLevel, tc.ExpectedLevel))
			}
		}
		if tc.MinConfidence > 0 && res.Confidence.Overall < tc.MinConfidence {
			reasons = append(reasons, fmt.Sprintf("confidence=%.2f < min %.2f", res.Confidence.Overall, tc.MinConfidence))
		}

		if len(reasons) == 0 {
			report.Passed++
		} else {
			report.Failed++
			report.Failures = append(report.Failures, GoldenFailure{
				Name:               tc.Name,
				Input:              tc.Input,
				ExpectedKemendagri: tc.ExpectedKemendagri,
				ActualKemendagri:   actualKem,
				ActualConfidence:   res.Confidence.Overall,
				Reasons:            reasons,
			})
		}
	}

	if report.Total > 0 {
		report.PassPct = round2(float64(report.Passed) * 100.0 / float64(report.Total))
	}
	if len(latencies) > 0 {
		sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
		idx := len(latencies) * 95 / 100
		if idx >= len(latencies) {
			idx = len(latencies) - 1
		}
		report.P95LatencyUS = latencies[idx]
	}

	return report, nil
}
