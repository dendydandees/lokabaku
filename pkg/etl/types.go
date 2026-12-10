package etl

import "time"

// MaxSourceFileSizeBytes limits input source files to 256 MB (large BIG GeoJSON files can be 100MB+).
const MaxSourceFileSizeBytes = 256 * 1024 * 1024

// SourceInput describes the file paths for building a unified master wilayah dataset.
type SourceInput struct {
	Version        string // e.g. "2025.1"
	KemendagriPath string // Required: Kepmendagri / cahyadsn SQL or CSV (code,name)
	BPSPath        string // Optional: SIG BPS bridging CSV or JSON
	PostalPath     string // Optional: Pos Indonesia / wilayah_kodepos SQL or CSV
	CoordsPath     string // Optional: Centroids SQL/CSV or BIG Ina-Geoportal GeoJSON
	AliasesPath    string // Optional: Curated slang/alias overlay CSV
	AllowedBaseDir string // Optional: restrict all input/output paths within a base directory
}

// SourceProvenance records checksum and record count for an ingested source file.
type SourceProvenance struct {
	Path    string `json:"path"`
	Format  string `json:"format"`
	SHA256  string `json:"sha256"`
	Records int    `json:"records"`
}

// CoverageStats tracks completeness across the 4 official data dimensions.
type CoverageStats struct {
	Provinces            int     `json:"provinces"`
	Regencies            int     `json:"regencies"`
	Districts            int     `json:"districts"`
	Subdistricts         int     `json:"subdistricts"`
	WithBPSCode          int     `json:"with_bps_code"`
	WithPostalCode       int     `json:"with_postal_code"`
	WithCoordinates      int     `json:"with_coordinates"`
	WithAliases          int     `json:"with_aliases"`
	BPSCoveragePct       float64 `json:"bps_coverage_pct"`
	PostalCoveragePct    float64 `json:"postal_coverage_pct"`
	CoordsCoveragePct    float64 `json:"coords_coverage_pct"`
	FallbackParentCoords int     `json:"fallback_parent_coords"`
}

// Manifest is the versioned provenance & quality report emitted alongside the master dataset.
type Manifest struct {
	Version      string                      `json:"version"`
	GeneratedAt  time.Time                   `json:"generated_at"`
	OutputCSV    string                      `json:"output_csv,omitempty"`
	OutputSHA256 string                      `json:"output_sha256,omitempty"`
	Sources      map[string]SourceProvenance `json:"sources"`
	Coverage     CoverageStats               `json:"coverage"`
	Warnings     []string                    `json:"warnings,omitempty"`
}

// RawCoord holds a latitude/longitude pair extracted from centroids CSV/SQL or GeoJSON.
type RawCoord struct {
	Lat float64
	Lng float64
}
