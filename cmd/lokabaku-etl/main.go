package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/dendydandees/lokabaku/pkg/etl"
)

// ExitCodeGateFailed is returned when a dataset fails one or more automated quality gates.
const ExitCodeGateFailed = 2

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	var exitCode int
	var err error

	switch os.Args[1] {
	case "build":
		err = cmdBuild(os.Args[2:])
	case "diff":
		exitCode, err = cmdDiff(os.Args[2:])
	case "verify":
		exitCode, err = cmdVerify(os.Args[2:])
	case "help", "-h", "--help":
		printUsage()
		return
	default:
		printUsage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

func cmdBuild(args []string) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	version := fs.String("version", "2025.1", "Dataset release version tag (e.g. 2025.1)")
	kemPath := fs.String("kemendagri", "", "Path to Kemendagri source (.sql dump or .csv)")
	bpsPath := fs.String("bps", "", "Path to SIG BPS bridging source (.json or .csv)")
	postalPath := fs.String("postal", "", "Path to Kode Pos source (.sql dump or .csv)")
	coordsPath := fs.String("coords", "", "Path to Coordinates (.csv/.sql) or BIG GeoJSON (.geojson)")
	aliasesPath := fs.String("aliases", "data/aliases_id.csv", "Path to curated alias overlay CSV")
	outDir := fs.String("out", "dist", "Output directory for versioned CSV and manifest.json")
	writeJSON := fs.Bool("json", false, "Also emit wilayah-<version>.json alongside CSV")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *kemPath == "" {
		return errors.New("--kemendagri source path is required")
	}

	aliasArg := *aliasesPath
	if aliasArg == "data/aliases_id.csv" {
		if _, err := os.Stat(aliasArg); err != nil {
			aliasArg = ""
		}
	}

	records, manifest, err := etl.Build(etl.SourceInput{
		Version:        *version,
		KemendagriPath: *kemPath,
		BPSPath:        *bpsPath,
		PostalPath:     *postalPath,
		CoordsPath:     *coordsPath,
		AliasesPath:    aliasArg,
	})
	if err != nil {
		return err
	}

	csvPath, manifestPath, err := etl.WriteArtifacts(records, &manifest, *outDir, *writeJSON)
	if err != nil {
		return err
	}

	summary := map[string]any{
		"status":        "ok",
		"version":       manifest.Version,
		"csv_path":      csvPath,
		"manifest_path": manifestPath,
		"sha256":        manifest.OutputSHA256,
		"coverage":      manifest.Coverage,
		"warnings":      manifest.Warnings,
	}
	return writePrettyJSON(summary)
}

func cmdDiff(args []string) (int, error) {
	defaults := etl.DefaultQualityGateConfig()
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	oldPath := fs.String("old", "", "Path to baseline/previous master dataset (.csv or .json)")
	newPath := fs.String("new", "", "Path to candidate/new master dataset (.csv or .json)")
	goldenPath := fs.String("golden", "", "Optional path to golden address regression suite (.json)")
	maxRemoval := fs.Float64("max-removal-pct", defaults.MaxRemovalPct, "Max allowed % of removed Kemendagri codes")
	maxBPSDrop := fs.Float64("max-bps-drop-pct", defaults.MaxBPSDropPct, "Max allowed drop in BPS coverage %")
	maxPostalDrop := fs.Float64("max-postal-drop-pct", defaults.MaxPostalDropPct, "Max allowed drop in Postal coverage %")
	maxCoordsDrop := fs.Float64("max-coords-drop-pct", defaults.MaxCoordsDropPct, "Max allowed drop in Coordinates coverage %")
	minGoldenPass := fs.Float64("min-golden-pass-pct", defaults.MinGoldenPassPct, "Min required pass % on golden suite")
	sampleLimit := fs.Int("samples", defaults.SampleLimit, "Max sample entries per change bucket")
	if err := fs.Parse(args); err != nil {
		return 1, err
	}

	if *oldPath == "" || *newPath == "" {
		return 1, errors.New("both --old and --new dataset paths are required")
	}

	report, err := etl.DiffDatasets(*oldPath, *newPath, etl.DiffOptions{
		GoldenPath: *goldenPath,
		Gate: etl.QualityGateConfig{
			MaxRemovalPct:    *maxRemoval,
			MaxBPSDropPct:    *maxBPSDrop,
			MaxPostalDropPct: *maxPostalDrop,
			MaxCoordsDropPct: *maxCoordsDrop,
			MinGoldenPassPct: *minGoldenPass,
			SampleLimit:      *sampleLimit,
		},
	})
	if err != nil {
		return 1, err
	}

	if err := writePrettyJSON(report); err != nil {
		return 1, err
	}
	if !report.GatePassed {
		return ExitCodeGateFailed, nil
	}
	return 0, nil
}

func cmdVerify(args []string) (int, error) {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	dataPath := fs.String("data", "", "Path to master dataset (.csv or .json)")
	goldenPath := fs.String("golden", "testdata/golden_addresses.json", "Path to golden address suite (.json)")
	minPass := fs.Float64("min-pass-pct", 100.0, "Minimum required golden suite pass percentage")
	if err := fs.Parse(args); err != nil {
		return 1, err
	}

	if *dataPath == "" {
		return 1, errors.New("--data dataset path is required")
	}

	report, err := etl.RunGoldenSuite(*dataPath, *goldenPath, "")
	if err != nil {
		return 1, err
	}

	passed := report.PassPct >= *minPass
	out := map[string]any{
		"dataset":      *dataPath,
		"golden_suite": *goldenPath,
		"gate_passed":  passed,
		"min_pass_pct": *minPass,
		"report":       report,
	}
	if err := writePrettyJSON(out); err != nil {
		return 1, err
	}
	if !passed {
		return ExitCodeGateFailed, nil
	}
	return 0, nil
}

func writePrettyJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func printUsage() {
	fmt.Println(`lokabaku-etl - Unified Indonesian Wilayah Master Dataset Builder & Quality Gate

Usage:
  lokabaku-etl build [flags]    Merge Kemendagri + BPS + Postal + Coords + Aliases -> versioned CSV + manifest
  lokabaku-etl diff [flags]     Compare old vs new master dataset + run Quality Gates & Golden Regression Suite
  lokabaku-etl verify [flags]   Run standalone Golden Address Suite against a dataset (exit 2 on gate failure)

Examples:
  lokabaku-etl build --version 2025.1 --kemendagri sources/wilayah.sql --bps sources/bps.json --out dist
  lokabaku-etl diff --old dist/wilayah-2025.1.csv --new dist/wilayah-2026.1.csv --golden testdata/golden_addresses.json
  lokabaku-etl verify --data pkg/alamat/data/wilayah_mvp.json --golden testdata/golden_addresses.json`)
}
