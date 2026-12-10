package etl

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dendydandees/lokabaku/pkg/alamat"
)

// Build merges all configured official/open Indonesian wilayah sources into a unified,
// deterministically sorted slice of WilayahRecord plus a provenance & quality Manifest.
func Build(in SourceInput) ([]alamat.WilayahRecord, Manifest, error) {
	if in.KemendagriPath == "" {
		return nil, Manifest{}, errors.New("kemendagri source path is required")
	}
	ver := strings.TrimSpace(in.Version)
	if ver == "" {
		ver = time.Now().UTC().Format("2006.01.02")
	}

	manifest := Manifest{
		Version:     ver,
		GeneratedAt: time.Now().UTC(),
		Sources:     make(map[string]SourceProvenance),
	}

	// 1. Ingest Kemendagri (required backbone)
	kemNames, kemProv, err := parseKemendagri(in.KemendagriPath, in.AllowedBaseDir)
	if err != nil {
		return nil, Manifest{}, fmt.Errorf("ingest kemendagri: %w", err)
	}
	manifest.Sources["kemendagri"] = kemProv

	// 2. Ingest SIG BPS bridging (optional)
	var bpsMap map[string]string
	if in.BPSPath != "" {
		var bpsProv SourceProvenance
		bpsMap, bpsProv, err = parseBPSBridging(in.BPSPath, in.AllowedBaseDir)
		if err != nil {
			return nil, Manifest{}, fmt.Errorf("ingest bps: %w", err)
		}
		manifest.Sources["bps_bridging"] = bpsProv
	}

	// 3. Ingest Kode Pos (optional)
	var postalMap map[string]string
	if in.PostalPath != "" {
		var pProv SourceProvenance
		var pWarn []string
		postalMap, pProv, pWarn, err = parsePostalCodes(in.PostalPath, in.AllowedBaseDir)
		if err != nil {
			return nil, Manifest{}, fmt.Errorf("ingest postal: %w", err)
		}
		manifest.Sources["postal_code"] = pProv
		manifest.Warnings = append(manifest.Warnings, pWarn...)
	}

	// 4. Ingest Coordinates / BIG GeoJSON centroids (optional)
	var coordMap map[string]RawCoord
	if in.CoordsPath != "" {
		var cProv SourceProvenance
		var cWarn []string
		coordMap, cProv, cWarn, err = parseCoordinates(in.CoordsPath, in.AllowedBaseDir)
		if err != nil {
			return nil, Manifest{}, fmt.Errorf("ingest coords: %w", err)
		}
		manifest.Sources["coordinates"] = cProv
		manifest.Warnings = append(manifest.Warnings, cWarn...)
	}

	// 5. Ingest Curated Aliases Overlay (optional)
	var aliasMap map[string][]string
	if in.AliasesPath != "" {
		var aProv SourceProvenance
		aliasMap, aProv, err = parseAliases(in.AliasesPath, in.AllowedBaseDir)
		if err != nil {
			return nil, Manifest{}, fmt.Errorf("ingest aliases: %w", err)
		}
		manifest.Sources["aliases"] = aProv
	}

	// Classify Kemendagri codes by administrative depth
	var subCodes []string
	var cov CoverageStats
	for code := range kemNames {
		parts := strings.Split(code, ".")
		switch len(parts) {
		case 1:
			cov.Provinces++
		case 2:
			cov.Regencies++
		case 3:
			cov.Districts++
		case 4:
			cov.Subdistricts++
			subCodes = append(subCodes, code)
		}
	}
	sort.Strings(subCodes)

	orphanParents := 0
	records := make([]alamat.WilayahRecord, 0, len(subCodes))
	for _, code := range subCodes {
		parts := strings.Split(code, ".")
		provCode := parts[0]
		regCode := parts[0] + "." + parts[1]
		distCode := regCode + "." + parts[2]

		provName := formatAdminName(kemNames[provCode], "province")
		regName := formatAdminName(kemNames[regCode], "regency")
		distName := formatAdminName(kemNames[distCode], "district")
		subName := formatAdminName(kemNames[code], "subdistrict")

		if provName == "" || regName == "" || distName == "" {
			orphanParents++
		}

		bps := bpsMap[code]
		if bps != "" {
			cov.WithBPSCode++
		}

		postal := postalMap[code]
		if postal == "" {
			postal = postalMap[distCode]
		}
		if postal != "" {
			cov.WithPostalCode++
		}

		// Coordinate resolution: subdistrict -> district -> regency fallback
		var coords alamat.Coordinates
		if c, ok := coordMap[code]; ok {
			coords = alamat.Coordinates{Lat: round6(c.Lat), Lng: round6(c.Lng)}
			cov.WithCoordinates++
		} else if c, ok := coordMap[distCode]; ok {
			coords = alamat.Coordinates{Lat: round6(c.Lat), Lng: round6(c.Lng)}
			cov.WithCoordinates++
			cov.FallbackParentCoords++
		} else if c, ok := coordMap[regCode]; ok {
			coords = alamat.Coordinates{Lat: round6(c.Lat), Lng: round6(c.Lng)}
			cov.WithCoordinates++
			cov.FallbackParentCoords++
		}

		// Collect aliases from subdistrict -> district -> regency -> province
		aliases := collectAliases(aliasMap, code, distCode, regCode, provCode)
		if len(aliases) > 0 {
			cov.WithAliases++
		}

		records = append(records, alamat.WilayahRecord{
			KemendagriCode: code,
			BPSCode:        bps,
			Level:          "subdistrict",
			Province:       provName,
			Regency:        regName,
			District:       distName,
			Subdistrict:    subName,
			PostalCode:     postal,
			Coordinates:    coords,
			Aliases:        aliases,
		})
	}

	if orphanParents > 0 {
		manifest.Warnings = append(manifest.Warnings, fmt.Sprintf("kemendagri: %d subdistricts had missing parent province/regency/district names", orphanParents))
	}
	if cov.Subdistricts > 0 {
		total := float64(cov.Subdistricts)
		cov.BPSCoveragePct = round2(float64(cov.WithBPSCode) * 100.0 / total)
		cov.PostalCoveragePct = round2(float64(cov.WithPostalCode) * 100.0 / total)
		cov.CoordsCoveragePct = round2(float64(cov.WithCoordinates) * 100.0 / total)
	}
	manifest.Coverage = cov

	return records, manifest, nil
}

// WriteArtifacts writes the versioned master CSV, optional JSON, and provenance manifest JSON.
func WriteArtifacts(records []alamat.WilayahRecord, manifest *Manifest, outDir string, writeJSONFile bool) (string, string, error) {
	if outDir == "" || strings.ContainsRune(outDir, '\x00') {
		return "", "", errors.New("invalid output directory")
	}
	cleanDir := filepath.Clean(outDir)
	if err := os.MkdirAll(cleanDir, 0750); err != nil {
		return "", "", fmt.Errorf("create output dir: %w", err)
	}

	safeVer := sanitizeVersionTag(manifest.Version)
	csvName := fmt.Sprintf("wilayah-%s.csv", safeVer)
	csvPath := filepath.Join(cleanDir, csvName)

	var csvBuf bytes.Buffer
	cw := csv.NewWriter(&csvBuf)
	header := []string{
		"kemendagri_code", "bps_code", "level",
		"province", "regency", "district", "subdistrict",
		"postal_code", "lat", "lng", "aliases",
	}
	if err := cw.Write(header); err != nil {
		return "", "", fmt.Errorf("write csv header: %w", err)
	}
	for _, r := range records {
		row := []string{
			r.KemendagriCode,
			r.BPSCode,
			r.Level,
			r.Province,
			r.Regency,
			r.District,
			r.Subdistrict,
			r.PostalCode,
			formatCoord(r.Coordinates.Lat),
			formatCoord(r.Coordinates.Lng),
			strings.Join(r.Aliases, "|"),
		}
		if err := cw.Write(row); err != nil {
			return "", "", fmt.Errorf("write csv row: %w", err)
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return "", "", fmt.Errorf("flush csv: %w", err)
	}

	csvBytes := csvBuf.Bytes()
	if err := os.WriteFile(csvPath, csvBytes, 0640); err != nil {
		return "", "", fmt.Errorf("write csv file: %w", err)
	}

	sum := sha256.Sum256(csvBytes)
	manifest.OutputCSV = csvName
	manifest.OutputSHA256 = hex.EncodeToString(sum[:])

	if writeJSONFile {
		jsonPath := filepath.Join(cleanDir, fmt.Sprintf("wilayah-%s.json", safeVer))
		jb, err := json.MarshalIndent(records, "", "  ")
		if err != nil {
			return "", "", fmt.Errorf("marshal records json: %w", err)
		}
		if err := os.WriteFile(jsonPath, jb, 0640); err != nil {
			return "", "", fmt.Errorf("write records json: %w", err)
		}
	}

	manifestPath := filepath.Join(cleanDir, fmt.Sprintf("wilayah-%s.manifest.json", safeVer))
	mb, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("marshal manifest: %w", err)
	}
	if err := os.WriteFile(manifestPath, mb, 0640); err != nil {
		return "", "", fmt.Errorf("write manifest: %w", err)
	}

	return csvPath, manifestPath, nil
}

func formatAdminName(raw, level string) string {
	s := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	if level == "province" {
		switch low {
		case "dki jakarta", "daerah khusus ibukota jakarta":
			return "DKI Jakarta"
		case "di yogyakarta", "daerah istimewa yogyakarta":
			return "DI Yogyakarta"
		}
	}
	if level == "regency" {
		// Expand common Kepmendagri/cahyadsn abbreviations
		switch {
		case strings.HasPrefix(low, "kab. adm. "):
			return "Kabupaten Administrasi " + alamat.TitleCaseID(strings.TrimPrefix(low, "kab. adm. "))
		case strings.HasPrefix(low, "kota adm. "):
			return "Kota Administrasi " + alamat.TitleCaseID(strings.TrimPrefix(low, "kota adm. "))
		case strings.HasPrefix(low, "kab. "):
			return "Kabupaten " + alamat.TitleCaseID(strings.TrimPrefix(low, "kab. "))
		case strings.HasPrefix(low, "kab "):
			return "Kabupaten " + alamat.TitleCaseID(strings.TrimPrefix(low, "kab "))
		}
	}
	return alamat.TitleCaseID(s)
}

func collectAliases(aliasMap map[string][]string, codes ...string) []string {
	if len(aliasMap) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, c := range codes {
		for _, a := range aliasMap[c] {
			low := strings.ToLower(strings.TrimSpace(a))
			if low != "" && !seen[low] {
				seen[low] = true
				out = append(out, low)
			}
		}
	}
	return out
}

func sanitizeVersionTag(v string) string {
	var b strings.Builder
	for _, r := range v {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "latest"
	}
	return b.String()
}

func formatCoord(v float64) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatFloat(v, 'f', 6, 64)
}

func round6(v float64) float64 {
	return math.Round(v*1_000_000) / 1_000_000
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
