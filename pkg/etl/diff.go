package etl

import (
	"fmt"
	"math"
	"sort"

	"github.com/dendydandees/lokabaku/pkg/alamat"
)

// QualityGateConfig defines automated safety thresholds that a candidate dataset release
// must pass before being promoted to production.
type QualityGateConfig struct {
	MaxRemovalPct    float64 // Max allowed percentage of removed Kemendagri codes (default 2.0)
	MaxBPSDropPct    float64 // Max allowed drop in BPS coverage percentage points (default 1.0)
	MaxPostalDropPct float64 // Max allowed drop in Postal Code coverage percentage points (default 1.0)
	MaxCoordsDropPct float64 // Max allowed drop in Coordinates coverage percentage points (default 1.0)
	MinGoldenPassPct float64 // Min required pass rate on golden address suite (default 100.0)
	SampleLimit      int     // Max sample entries per change bucket in report (default 20)
}

// DefaultQualityGateConfig returns strict, production-safe default thresholds.
func DefaultQualityGateConfig() QualityGateConfig {
	return QualityGateConfig{
		MaxRemovalPct:    2.0,
		MaxBPSDropPct:    1.0,
		MaxPostalDropPct: 1.0,
		MaxCoordsDropPct: 1.0,
		MinGoldenPassPct: 100.0,
		SampleLimit:      20,
	}
}

// DiffOptions configures dataset comparison and optional golden verification.
type DiffOptions struct {
	GoldenPath     string
	AllowedBaseDir string
	Gate           QualityGateConfig
}

// DiffChange represents a single field-level change between two dataset versions.
type DiffChange struct {
	KemendagriCode string `json:"kemendagri_code"`
	OldValue       string `json:"old_value,omitempty"`
	NewValue       string `json:"new_value,omitempty"`
}

// DiffSummary holds aggregate change counts between old and new dataset versions.
type DiffSummary struct {
	OldTotal      int     `json:"old_total"`
	NewTotal      int     `json:"new_total"`
	Added         int     `json:"added"`
	Removed       int     `json:"removed"`
	RemovalPct    float64 `json:"removal_pct"`
	Renamed       int     `json:"renamed"`
	BPSChanged    int     `json:"bps_changed"`
	PostalChanged int     `json:"postal_changed"`
	CoordsMoved   int     `json:"coords_moved"`
}

// CoverageDelta tracks coverage percentages before and after the update.
type CoverageDelta struct {
	OldBPSPct    float64 `json:"old_bps_pct"`
	NewBPSPct    float64 `json:"new_bps_pct"`
	OldPostalPct float64 `json:"old_postal_pct"`
	NewPostalPct float64 `json:"new_postal_pct"`
	OldCoordsPct float64 `json:"old_coords_pct"`
	NewCoordsPct float64 `json:"new_coords_pct"`
}

// DiffSamples provides bounded examples of changes for human review in PRs/logs.
type DiffSamples struct {
	Added         []DiffChange `json:"added,omitempty"`
	Removed       []DiffChange `json:"removed,omitempty"`
	Renamed       []DiffChange `json:"renamed,omitempty"`
	BPSChanged    []DiffChange `json:"bps_changed,omitempty"`
	PostalChanged []DiffChange `json:"postal_changed,omitempty"`
	CoordsMoved   []DiffChange `json:"coords_moved,omitempty"`
}

// DiffReport is the full output of comparing two master wilayah dataset versions.
type DiffReport struct {
	OldPath      string        `json:"old_path"`
	NewPath      string        `json:"new_path"`
	Summary      DiffSummary   `json:"summary"`
	Coverage     CoverageDelta `json:"coverage"`
	Samples      DiffSamples   `json:"samples"`
	Golden       *GoldenReport `json:"golden,omitempty"`
	GatePassed   bool          `json:"gate_passed"`
	GateFailures []string      `json:"gate_failures,omitempty"`
}

// DiffDatasets compares two master wilayah datasets (CSV or JSON), runs optional golden
// address regression checks, and evaluates all configured quality gates.
func DiffDatasets(oldPath, newPath string, opts DiffOptions) (DiffReport, error) {
	gate := opts.Gate
	if gate.SampleLimit <= 0 {
		gate.SampleLimit = 20
	}

	oldRecs, err := alamat.LoadDatasetFile(oldPath, opts.AllowedBaseDir)
	if err != nil {
		return DiffReport{}, fmt.Errorf("load old dataset: %w", err)
	}
	newRecs, err := alamat.LoadDatasetFile(newPath, opts.AllowedBaseDir)
	if err != nil {
		return DiffReport{}, fmt.Errorf("load new dataset: %w", err)
	}

	oldMap := indexByKemendagri(oldRecs)
	newMap := indexByKemendagri(newRecs)

	report := DiffReport{
		OldPath: oldPath,
		NewPath: newPath,
		Summary: DiffSummary{
			OldTotal: len(oldMap),
			NewTotal: len(newMap),
		},
		GatePassed: true,
	}

	// Sort keys for deterministic diff samples
	oldKeys := sortedKeys(oldMap)
	newKeys := sortedKeys(newMap)

	// Detect additions and modifications
	for _, code := range newKeys {
		nr := newMap[code]
		or, existed := oldMap[code]
		if !existed {
			report.Summary.Added++
			if len(report.Samples.Added) < gate.SampleLimit {
				report.Samples.Added = append(report.Samples.Added, DiffChange{
					KemendagriCode: code,
					NewValue:       formatHierarchyLabel(nr),
				})
			}
			continue
		}

		oldLabel := formatHierarchyLabel(or)
		newLabel := formatHierarchyLabel(nr)
		if oldLabel != newLabel {
			report.Summary.Renamed++
			if len(report.Samples.Renamed) < gate.SampleLimit {
				report.Samples.Renamed = append(report.Samples.Renamed, DiffChange{
					KemendagriCode: code,
					OldValue:       oldLabel,
					NewValue:       newLabel,
				})
			}
		}

		if or.BPSCode != nr.BPSCode {
			report.Summary.BPSChanged++
			if len(report.Samples.BPSChanged) < gate.SampleLimit {
				report.Samples.BPSChanged = append(report.Samples.BPSChanged, DiffChange{
					KemendagriCode: code,
					OldValue:       or.BPSCode,
					NewValue:       nr.BPSCode,
				})
			}
		}

		if or.PostalCode != nr.PostalCode {
			report.Summary.PostalChanged++
			if len(report.Samples.PostalChanged) < gate.SampleLimit {
				report.Samples.PostalChanged = append(report.Samples.PostalChanged, DiffChange{
					KemendagriCode: code,
					OldValue:       or.PostalCode,
					NewValue:       nr.PostalCode,
				})
			}
		}

		if coordDriftDeg(or.Coordinates, nr.Coordinates) > 0.01 {
			report.Summary.CoordsMoved++
			if len(report.Samples.CoordsMoved) < gate.SampleLimit {
				report.Samples.CoordsMoved = append(report.Samples.CoordsMoved, DiffChange{
					KemendagriCode: code,
					OldValue:       fmt.Sprintf("%.4f,%.4f", or.Coordinates.Lat, or.Coordinates.Lng),
					NewValue:       fmt.Sprintf("%.4f,%.4f", nr.Coordinates.Lat, nr.Coordinates.Lng),
				})
			}
		}
	}

	// Detect removals
	for _, code := range oldKeys {
		if _, exists := newMap[code]; !exists {
			report.Summary.Removed++
			if len(report.Samples.Removed) < gate.SampleLimit {
				report.Samples.Removed = append(report.Samples.Removed, DiffChange{
					KemendagriCode: code,
					OldValue:       formatHierarchyLabel(oldMap[code]),
				})
			}
		}
	}

	if report.Summary.OldTotal > 0 {
		report.Summary.RemovalPct = round2(float64(report.Summary.Removed) * 100.0 / float64(report.Summary.OldTotal))
	}

	// Coverage comparison
	oldBPS, oldPostal, oldCoords := computeCoveragePcts(oldRecs)
	newBPS, newPostal, newCoords := computeCoveragePcts(newRecs)
	report.Coverage = CoverageDelta{
		OldBPSPct:    oldBPS,
		NewBPSPct:    newBPS,
		OldPostalPct: oldPostal,
		NewPostalPct: newPostal,
		OldCoordsPct: oldCoords,
		NewCoordsPct: newCoords,
	}

	// Evaluate structural & coverage quality gates
	if report.Summary.NewTotal == 0 {
		report.GateFailures = append(report.GateFailures, "new dataset is empty (0 records)")
	}
	if report.Summary.RemovalPct > gate.MaxRemovalPct {
		report.GateFailures = append(report.GateFailures,
			fmt.Sprintf("removal rate %.2f%% exceeds max allowed %.2f%% (%d codes removed)", report.Summary.RemovalPct, gate.MaxRemovalPct, report.Summary.Removed))
	}
	if drop := round2(oldBPS - newBPS); drop > gate.MaxBPSDropPct {
		report.GateFailures = append(report.GateFailures,
			fmt.Sprintf("BPS coverage dropped by %.2f%% (%.2f%% -> %.2f%%, max allowed drop %.2f%%)", drop, oldBPS, newBPS, gate.MaxBPSDropPct))
	}
	if drop := round2(oldPostal - newPostal); drop > gate.MaxPostalDropPct {
		report.GateFailures = append(report.GateFailures,
			fmt.Sprintf("postal code coverage dropped by %.2f%% (%.2f%% -> %.2f%%, max allowed drop %.2f%%)", drop, oldPostal, newPostal, gate.MaxPostalDropPct))
	}
	if drop := round2(oldCoords - newCoords); drop > gate.MaxCoordsDropPct {
		report.GateFailures = append(report.GateFailures,
			fmt.Sprintf("coordinates coverage dropped by %.2f%% (%.2f%% -> %.2f%%, max allowed drop %.2f%%)", drop, oldCoords, newCoords, gate.MaxCoordsDropPct))
	}

	// Run optional Golden Address Regression Suite against the candidate dataset
	if opts.GoldenPath != "" {
		gRep, err := RunGoldenSuiteWithRecords(newRecs, opts.GoldenPath, opts.AllowedBaseDir)
		if err != nil {
			return DiffReport{}, fmt.Errorf("run golden suite: %w", err)
		}
		report.Golden = &gRep
		if gRep.PassPct < gate.MinGoldenPassPct {
			report.GateFailures = append(report.GateFailures,
				fmt.Sprintf("golden suite pass rate %.2f%% (%d/%d) below minimum %.2f%%", gRep.PassPct, gRep.Passed, gRep.Total, gate.MinGoldenPassPct))
		}
	}

	report.GatePassed = len(report.GateFailures) == 0
	return report, nil
}

func indexByKemendagri(recs []alamat.WilayahRecord) map[string]alamat.WilayahRecord {
	m := make(map[string]alamat.WilayahRecord, len(recs))
	for _, r := range recs {
		if r.KemendagriCode != "" {
			m[r.KemendagriCode] = r
		}
	}
	return m
}

func sortedKeys(m map[string]alamat.WilayahRecord) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func formatHierarchyLabel(r alamat.WilayahRecord) string {
	return fmt.Sprintf("%s / %s / %s / %s", r.Province, r.Regency, r.District, r.Subdistrict)
}

func coordDriftDeg(a, b alamat.Coordinates) float64 {
	if (a.Lat == 0 && a.Lng == 0) || (b.Lat == 0 && b.Lng == 0) {
		return 0
	}
	return math.Hypot(a.Lat-b.Lat, a.Lng-b.Lng)
}

func computeCoveragePcts(recs []alamat.WilayahRecord) (bpsPct, postalPct, coordsPct float64) {
	if len(recs) == 0 {
		return 0, 0, 0
	}
	var bps, postal, coords int
	for _, r := range recs {
		if r.BPSCode != "" {
			bps++
		}
		if r.PostalCode != "" {
			postal++
		}
		if r.Coordinates.Lat != 0 || r.Coordinates.Lng != 0 {
			coords++
		}
	}
	total := float64(len(recs))
	return round2(float64(bps) * 100.0 / total),
		round2(float64(postal) * 100.0 / total),
		round2(float64(coords) * 100.0 / total)
}
