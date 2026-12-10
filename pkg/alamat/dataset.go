package alamat

import (
	"embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

//go:embed data/wilayah_mvp.json
var embeddedDataFS embed.FS

// MaxDatasetFileSizeBytes limits custom dataset files to 50 MB to prevent memory DoS.
const MaxDatasetFileSizeBytes = 50 * 1024 * 1024

// LoadEmbeddedDataset loads the curated MVP Kemendagri/BPS dataset embedded in the binary.
func LoadEmbeddedDataset() ([]WilayahRecord, error) {
	raw, err := embeddedDataFS.ReadFile("data/wilayah_mvp.json")
	if err != nil {
		return nil, fmt.Errorf("read embedded dataset: %w", err)
	}
	var records []WilayahRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, fmt.Errorf("unmarshal embedded dataset: %w", err)
	}
	return records, nil
}

// LoadDatasetFile loads a custom Wilayah dataset from a local .json or .csv file.
// If allowedBaseDir is non-empty, filePath is strictly verified to reside within allowedBaseDir.
func LoadDatasetFile(filePath string, allowedBaseDir string) ([]WilayahRecord, error) {
	if filePath == "" || strings.ContainsRune(filePath, '\x00') {
		return nil, errors.New("invalid dataset file path")
	}

	cleaned := filepath.Clean(filePath)
	resolved, err := filepath.Abs(cleaned)
	if err != nil {
		return nil, fmt.Errorf("resolve dataset path: %w", err)
	}

	if allowedBaseDir != "" {
		baseAbs, err := filepath.Abs(filepath.Clean(allowedBaseDir))
		if err != nil {
			return nil, fmt.Errorf("resolve allowed base dir: %w", err)
		}
		basePrefix := baseAbs
		if !strings.HasSuffix(basePrefix, string(filepath.Separator)) {
			basePrefix += string(filepath.Separator)
		}
		if !strings.HasPrefix(resolved, basePrefix) {
			return nil, errors.New("dataset path escapes allowed base directory")
		}
	}

	ext := strings.ToLower(filepath.Ext(resolved))
	if ext != ".json" && ext != ".csv" {
		return nil, fmt.Errorf("unsupported dataset extension %q (allowed: .json, .csv)", ext)
	}

	info, err := os.Stat(resolved)
	if err != nil {
		return nil, fmt.Errorf("stat dataset file: %w", err)
	}
	if info.IsDir() {
		return nil, errors.New("dataset path is a directory")
	}
	if info.Size() > MaxDatasetFileSizeBytes {
		return nil, fmt.Errorf("dataset file exceeds max size limit (%d bytes)", MaxDatasetFileSizeBytes)
	}

	f, err := os.Open(resolved)
	if err != nil {
		return nil, fmt.Errorf("open dataset file: %w", err)
	}
	defer f.Close()

	limited := io.LimitReader(f, MaxDatasetFileSizeBytes+1)
	switch ext {
	case ".json":
		return decodeJSONDataset(limited)
	case ".csv":
		return decodeCSVDataset(limited)
	default:
		return nil, fmt.Errorf("unsupported dataset extension %q", ext)
	}
}

func decodeJSONDataset(r io.Reader) ([]WilayahRecord, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read json dataset: %w", err)
	}
	if len(data) > MaxDatasetFileSizeBytes {
		return nil, errors.New("json dataset exceeds max size limit")
	}
	var records []WilayahRecord
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, fmt.Errorf("parse json dataset: %w", err)
	}
	return normalizeDatasetRecords(records), nil
}

// decodeCSVDataset parses a CSV dataset with header columns:
// kemendagri_code,bps_code,level,province,regency,district,subdistrict,postal_code,lat,lng,aliases
// (aliases optional, pipe-separated e.g. "jaksel|scbd").
func decodeCSVDataset(r io.Reader) ([]WilayahRecord, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1

	headers, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("read csv header: %w", err)
	}

	colIdx := make(map[string]int, len(headers))
	for i, h := range headers {
		colIdx[strings.ToLower(strings.TrimSpace(h))] = i
	}

	get := func(row []string, key string) string {
		idx, ok := colIdx[key]
		if !ok || idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	var records []WilayahRecord
	for {
		row, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read csv row: %w", err)
		}
		lat, _ := strconv.ParseFloat(get(row, "lat"), 64)
		lng, _ := strconv.ParseFloat(get(row, "lng"), 64)

		var aliases []string
		if rawAlias := get(row, "aliases"); rawAlias != "" {
			for _, a := range strings.Split(rawAlias, "|") {
				if trimmed := strings.TrimSpace(a); trimmed != "" {
					aliases = append(aliases, trimmed)
				}
			}
		}

		level := get(row, "level")
		sub := get(row, "subdistrict")
		dist := get(row, "district")
		reg := get(row, "regency")
		if level == "" {
			switch {
			case sub != "":
				level = "subdistrict"
			case dist != "":
				level = "district"
			case reg != "":
				level = "regency"
			default:
				level = "province"
			}
		}

		records = append(records, WilayahRecord{
			KemendagriCode: get(row, "kemendagri_code"),
			BPSCode:        get(row, "bps_code"),
			Level:          level,
			Province:       get(row, "province"),
			Regency:        reg,
			District:       dist,
			Subdistrict:    sub,
			PostalCode:     get(row, "postal_code"),
			Coordinates:    Coordinates{Lat: lat, Lng: lng},
			Aliases:        aliases,
		})
	}
	return normalizeDatasetRecords(records), nil
}

func normalizeDatasetRecords(records []WilayahRecord) []WilayahRecord {
	out := make([]WilayahRecord, 0, len(records))
	for _, r := range records {
		if r.Province == "" && r.Regency == "" && r.District == "" && r.Subdistrict == "" {
			continue
		}
		if r.Level == "" {
			switch {
			case r.Subdistrict != "":
				r.Level = "subdistrict"
			case r.District != "":
				r.Level = "district"
			case r.Regency != "":
				r.Level = "regency"
			default:
				r.Level = "province"
			}
		}
		out = append(out, r)
	}
	return out
}
