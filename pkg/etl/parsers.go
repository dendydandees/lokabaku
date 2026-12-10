package etl

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// safeReadFile validates path, extension allow-list, size limits, and optional directory boundary,
// returning the file bytes, canonical lowercase extension, and SHA-256 hex digest.
func safeReadFile(filePath string, allowedExts []string, allowedBaseDir string) ([]byte, string, string, error) {
	if filePath == "" || strings.ContainsRune(filePath, '\x00') {
		return nil, "", "", errors.New("invalid file path")
	}

	resolved, err := filepath.Abs(filepath.Clean(filePath))
	if err != nil {
		return nil, "", "", fmt.Errorf("resolve path: %w", err)
	}

	if allowedBaseDir != "" {
		baseAbs, err := filepath.Abs(filepath.Clean(allowedBaseDir))
		if err != nil {
			return nil, "", "", fmt.Errorf("resolve allowed base dir: %w", err)
		}
		prefix := baseAbs
		if !strings.HasSuffix(prefix, string(filepath.Separator)) {
			prefix += string(filepath.Separator)
		}
		if !strings.HasPrefix(resolved, prefix) {
			return nil, "", "", errors.New("path escapes allowed base directory")
		}
	}

	ext := strings.ToLower(filepath.Ext(resolved))
	allowed := false
	for _, a := range allowedExts {
		if ext == a {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, "", "", fmt.Errorf("unsupported file extension %q (allowed: %v)", ext, allowedExts)
	}

	info, err := os.Stat(resolved)
	if err != nil {
		return nil, "", "", fmt.Errorf("stat file: %w", err)
	}
	if info.IsDir() {
		return nil, "", "", errors.New("path is a directory")
	}
	if info.Size() > MaxSourceFileSizeBytes {
		return nil, "", "", fmt.Errorf("file size %d exceeds max limit %d", info.Size(), MaxSourceFileSizeBytes)
	}

	f, err := os.Open(resolved)
	if err != nil {
		return nil, "", "", fmt.Errorf("open file: %w", err)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxSourceFileSizeBytes+1))
	if err != nil {
		return nil, "", "", fmt.Errorf("read file: %w", err)
	}
	if len(data) > MaxSourceFileSizeBytes {
		return nil, "", "", fmt.Errorf("file exceeds max limit %d", MaxSourceFileSizeBytes)
	}

	sum := sha256.Sum256(data)
	return data, ext, hex.EncodeToString(sum[:]), nil
}

// NormalizeKemendagriCode converts both dotted ("35.09.20.1001") and compact ("3509201001")
// Kemendagri codes into canonical dot-separated format ("PP", "PP.KK", "PP.KK.CC", "PP.KK.CC.DDDD").
func NormalizeKemendagriCode(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Strip anything other than digits and dots
	var digits strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	switch len(d) {
	case 2:
		return d
	case 4:
		return d[0:2] + "." + d[2:4]
	case 6:
		return d[0:2] + "." + d[2:4] + "." + d[4:6]
	case 10:
		return d[0:2] + "." + d[2:4] + "." + d[4:6] + "." + d[6:10]
	default:
		return s
	}
}

// parseKemendagri loads Kemendagri code->name pairs from .sql (cahyadsn/wilayah dump) or .csv.
func parseKemendagri(path, allowedBaseDir string) (map[string]string, SourceProvenance, error) {
	data, ext, digest, err := safeReadFile(path, []string{".sql", ".csv"}, allowedBaseDir)
	if err != nil {
		return nil, SourceProvenance{}, err
	}

	names := make(map[string]string, 90000)
	switch ext {
	case ".sql":
		tuples := extractSQLTuples(data)
		for _, t := range tuples {
			if len(t) < 2 {
				continue
			}
			code := NormalizeKemendagriCode(t[0])
			name := strings.TrimSpace(t[1])
			if code != "" && name != "" {
				names[code] = name
			}
		}
	case ".csv":
		cr := csv.NewReader(bytes.NewReader(data))
		cr.FieldsPerRecord = -1
		cr.Comment = '#'
		rows, err := cr.ReadAll()
		if err != nil {
			return nil, SourceProvenance{}, fmt.Errorf("parse kemendagri csv: %w", err)
		}
		codeIdx, nameIdx, startRow := detectTwoColHeader(rows,
			[]string{"kemendagri_code", "kode_dagri", "kode", "code", "id"},
			[]string{"nama", "name", "nama_dagri", "wilayah"},
		)
		for _, row := range rows[startRow:] {
			if codeIdx >= len(row) || nameIdx >= len(row) {
				continue
			}
			code := NormalizeKemendagriCode(row[codeIdx])
			name := strings.TrimSpace(row[nameIdx])
			if code != "" && name != "" {
				names[code] = name
			}
		}
	}

	prov := SourceProvenance{
		Path:    path,
		Format:  strings.TrimPrefix(ext, "."),
		SHA256:  digest,
		Records: len(names),
	}
	return names, prov, nil
}

// parseBPSBridging loads Kemendagri -> BPS code mappings from SIG BPS JSON or CSV.
func parseBPSBridging(path, allowedBaseDir string) (map[string]string, SourceProvenance, error) {
	data, ext, digest, err := safeReadFile(path, []string{".json", ".csv"}, allowedBaseDir)
	if err != nil {
		return nil, SourceProvenance{}, err
	}

	mapping := make(map[string]string, 90000)
	switch ext {
	case ".json":
		if err := decodeBPSJSON(data, mapping); err != nil {
			return nil, SourceProvenance{}, err
		}
	case ".csv":
		cr := csv.NewReader(bytes.NewReader(data))
		cr.FieldsPerRecord = -1
		cr.Comment = '#'
		rows, err := cr.ReadAll()
		if err != nil {
			return nil, SourceProvenance{}, fmt.Errorf("parse bps csv: %w", err)
		}
		dagriIdx, bpsIdx, startRow := detectTwoColHeader(rows,
			[]string{"kode_dagri", "kemendagri_code", "kode_kemendagri", "dagri"},
			[]string{"kode_bps", "bps_code", "bps"},
		)
		for _, row := range rows[startRow:] {
			if dagriIdx >= len(row) || bpsIdx >= len(row) {
				continue
			}
			dagri := NormalizeKemendagriCode(row[dagriIdx])
			bps := stripNonDigits(row[bpsIdx])
			if dagri != "" && bps != "" {
				mapping[dagri] = bps
			}
		}
	}

	prov := SourceProvenance{
		Path:    path,
		Format:  strings.TrimPrefix(ext, "."),
		SHA256:  digest,
		Records: len(mapping),
	}
	return mapping, prov, nil
}

func decodeBPSJSON(data []byte, out map[string]string) error {
	// Support both direct array `[...]` and wrapped `{"data": [...]}`
	trimmed := bytes.TrimSpace(data)
	var rawItems []map[string]any
	if len(trimmed) > 0 && trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &rawItems); err != nil {
			return fmt.Errorf("parse bps json array: %w", err)
		}
	} else {
		var wrapper struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(trimmed, &wrapper); err != nil {
			return fmt.Errorf("parse bps json object: %w", err)
		}
		rawItems = wrapper.Data
	}

	for _, item := range rawItems {
		dagri := firstStringField(item, "kode_dagri", "kemendagri_code", "kode_kemendagri", "dagri")
		bps := firstStringField(item, "kode_bps", "bps_code", "bps")
		dagri = NormalizeKemendagriCode(dagri)
		bps = stripNonDigits(bps)
		if dagri != "" && bps != "" {
			out[dagri] = bps
		}
	}
	return nil
}

// parsePostalCodes loads Kemendagri -> 5-digit Indonesian postal code from .sql or .csv.
func parsePostalCodes(path, allowedBaseDir string) (map[string]string, SourceProvenance, []string, error) {
	data, ext, digest, err := safeReadFile(path, []string{".sql", ".csv"}, allowedBaseDir)
	if err != nil {
		return nil, SourceProvenance{}, nil, err
	}

	postals := make(map[string]string, 90000)
	invalidCount := 0

	add := func(rawCode, rawPostal string) {
		code := NormalizeKemendagriCode(rawCode)
		p := stripNonDigits(rawPostal)
		if code == "" || p == "" {
			return
		}
		if !isValidIDPostal(p) {
			invalidCount++
			return
		}
		postals[code] = p
	}

	switch ext {
	case ".sql":
		for _, t := range extractSQLTuples(data) {
			if len(t) >= 2 {
				add(t[0], t[1])
			}
		}
	case ".csv":
		cr := csv.NewReader(bytes.NewReader(data))
		cr.FieldsPerRecord = -1
		cr.Comment = '#'
		rows, err := cr.ReadAll()
		if err != nil {
			return nil, SourceProvenance{}, nil, fmt.Errorf("parse postal csv: %w", err)
		}
		codeIdx, posIdx, startRow := detectTwoColHeader(rows,
			[]string{"kemendagri_code", "kode_dagri", "kode", "code"},
			[]string{"postal_code", "kodepos", "kode_pos", "pos"},
		)
		for _, row := range rows[startRow:] {
			if codeIdx < len(row) && posIdx < len(row) {
				add(row[codeIdx], row[posIdx])
			}
		}
	}

	var warnings []string
	if invalidCount > 0 {
		warnings = append(warnings, fmt.Sprintf("postal: skipped %d invalid non-5-digit Indonesian postal codes", invalidCount))
	}

	prov := SourceProvenance{
		Path:    path,
		Format:  strings.TrimPrefix(ext, "."),
		SHA256:  digest,
		Records: len(postals),
	}
	return postals, prov, warnings, nil
}

// parseCoordinates loads Kemendagri -> WGS84 coordinates from .csv, .sql, or BIG .geojson/.json.
func parseCoordinates(path, allowedBaseDir string) (map[string]RawCoord, SourceProvenance, []string, error) {
	data, ext, digest, err := safeReadFile(path, []string{".csv", ".sql", ".geojson", ".json"}, allowedBaseDir)
	if err != nil {
		return nil, SourceProvenance{}, nil, err
	}

	coords := make(map[string]RawCoord, 90000)
	outOfBounds := 0

	add := func(rawCode string, lat, lng float64) {
		code := NormalizeKemendagriCode(rawCode)
		if code == "" {
			return
		}
		if !isInsideIndonesiaBBox(lat, lng) {
			outOfBounds++
			return
		}
		coords[code] = RawCoord{Lat: lat, Lng: lng}
	}

	switch ext {
	case ".csv":
		cr := csv.NewReader(bytes.NewReader(data))
		cr.FieldsPerRecord = -1
		cr.Comment = '#'
		rows, err := cr.ReadAll()
		if err != nil {
			return nil, SourceProvenance{}, nil, fmt.Errorf("parse coords csv: %w", err)
		}
		if len(rows) > 0 {
			codeIdx, latIdx, lngIdx, startRow := detectCoordHeader(rows)
			for _, row := range rows[startRow:] {
				if codeIdx >= len(row) || latIdx >= len(row) || lngIdx >= len(row) {
					continue
				}
				lat, err1 := strconv.ParseFloat(strings.TrimSpace(row[latIdx]), 64)
				lng, err2 := strconv.ParseFloat(strings.TrimSpace(row[lngIdx]), 64)
				if err1 == nil && err2 == nil {
					add(row[codeIdx], lat, lng)
				}
			}
		}
	case ".sql":
		// Supports ('kode', lat, lng) or ('kode', 'nama', ..., lat, lng)
		for _, t := range extractSQLTuples(data) {
			if len(t) < 3 {
				continue
			}
			// Find first consecutive (lat, lng) pair inside Indonesia bbox
			for i := 1; i+1 < len(t); i++ {
				lat, err1 := strconv.ParseFloat(strings.TrimSpace(t[i]), 64)
				lng, err2 := strconv.ParseFloat(strings.TrimSpace(t[i+1]), 64)
				if err1 == nil && err2 == nil && isInsideIndonesiaBBox(lat, lng) {
					add(t[0], lat, lng)
					break
				}
			}
		}
	case ".geojson", ".json":
		if err := decodeGeoJSONCentroids(data, add); err != nil {
			return nil, SourceProvenance{}, nil, err
		}
	}

	var warnings []string
	if outOfBounds > 0 {
		warnings = append(warnings, fmt.Sprintf("coords: skipped %d coordinates outside Indonesia WGS84 bounding box", outOfBounds))
	}

	prov := SourceProvenance{
		Path:    path,
		Format:  strings.TrimPrefix(ext, "."),
		SHA256:  digest,
		Records: len(coords),
	}
	return coords, prov, warnings, nil
}

// decodeGeoJSONCentroids parses a BIG Ina-Geoportal GeoJSON FeatureCollection and computes
// bounding-box centroids for Point, Polygon, and MultiPolygon geometries.
func decodeGeoJSONCentroids(data []byte, add func(code string, lat, lng float64)) error {
	var fc struct {
		Type     string `json:"type"`
		Features []struct {
			Properties map[string]any `json:"properties"`
			Geometry   struct {
				Type        string          `json:"type"`
				Coordinates json.RawMessage `json:"coordinates"`
			} `json:"geometry"`
		} `json:"features"`
	}
	if err := json.Unmarshal(data, &fc); err != nil {
		return fmt.Errorf("parse geojson: %w", err)
	}
	for _, feat := range fc.Features {
		code := firstStringField(feat.Properties,
			"kemendagri_code", "kode_dagri", "KDEPUM", "kdepum", "KDPPUM", "kode", "code", "id",
		)
		if code == "" {
			continue
		}
		lat, lng, ok := computeGeometryCentroid(feat.Geometry.Type, feat.Geometry.Coordinates)
		if ok {
			add(code, lat, lng)
		}
	}
	return nil
}

func computeGeometryCentroid(geomType string, raw json.RawMessage) (float64, float64, bool) {
	switch geomType {
	case "Point":
		var pt []float64
		if err := json.Unmarshal(raw, &pt); err == nil && len(pt) >= 2 {
			return pt[1], pt[0], true // GeoJSON is [lng, lat]
		}
	case "Polygon":
		var rings [][][]float64
		if err := json.Unmarshal(raw, &rings); err == nil && len(rings) > 0 && len(rings[0]) > 0 {
			return ringBBoxCenter(rings[0])
		}
	case "MultiPolygon":
		var polys [][][][]float64
		if err := json.Unmarshal(raw, &polys); err == nil && len(polys) > 0 {
			var all [][]float64
			for _, p := range polys {
				if len(p) > 0 {
					all = append(all, p[0]...)
				}
			}
			return ringBBoxCenter(all)
		}
	}
	return 0, 0, false
}

func ringBBoxCenter(pts [][]float64) (float64, float64, bool) {
	if len(pts) == 0 {
		return 0, 0, false
	}
	minLat, maxLat := 90.0, -90.0
	minLng, maxLng := 180.0, -180.0
	valid := false
	for _, p := range pts {
		if len(p) < 2 {
			continue
		}
		lng, lat := p[0], p[1]
		if lat < minLat {
			minLat = lat
		}
		if lat > maxLat {
			maxLat = lat
		}
		if lng < minLng {
			minLng = lng
		}
		if lng > maxLng {
			maxLng = lng
		}
		valid = true
	}
	if !valid {
		return 0, 0, false
	}
	return (minLat + maxLat) / 2.0, (minLng + maxLng) / 2.0, true
}

// parseAliases loads curated alias overlays keyed by Kemendagri code prefix.
func parseAliases(path, allowedBaseDir string) (map[string][]string, SourceProvenance, error) {
	data, _, digest, err := safeReadFile(path, []string{".csv"}, allowedBaseDir)
	if err != nil {
		return nil, SourceProvenance{}, err
	}

	aliases := make(map[string][]string)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	first := true
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, ",", 2)
		if len(parts) < 2 {
			continue
		}
		if first && strings.EqualFold(strings.TrimSpace(parts[0]), "kemendagri_code") {
			first = false
			continue
		}
		first = false
		code := NormalizeKemendagriCode(parts[0])
		if code == "" {
			continue
		}
		for _, a := range strings.Split(parts[1], "|") {
			if cleaned := strings.TrimSpace(a); cleaned != "" {
				aliases[code] = append(aliases[code], cleaned)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, SourceProvenance{}, fmt.Errorf("scan aliases csv: %w", err)
	}

	prov := SourceProvenance{
		Path:    path,
		Format:  "csv",
		SHA256:  digest,
		Records: len(aliases),
	}
	return aliases, prov, nil
}

// extractSQLTuples extracts value tuples from SQL INSERT statements like
// `('35.09.20.1001','Kaliwates'),('35.09.20.1002','Sempusari')` using a fast state machine.
func extractSQLTuples(data []byte) [][]string {
	var tuples [][]string
	n := len(data)
	i := 0
	for i < n {
		if data[i] != '(' {
			i++
			continue
		}
		// Check if inside a tuple starting with a quoted string or digit
		j := i + 1
		for j < n && (data[j] == ' ' || data[j] == '\t') {
			j++
		}
		if j >= n || (data[j] != '\'' && (data[j] < '0' || data[j] > '9')) {
			i++
			continue
		}

		var fields []string
		var cur strings.Builder
		inQuote := false
		k := i + 1
		validTuple := false
		for k < n {
			ch := data[k]
			if inQuote {
				if ch == '\\' && k+1 < n {
					cur.WriteByte(data[k+1])
					k += 2
					continue
				}
				if ch == '\'' {
					if k+1 < n && data[k+1] == '\'' {
						cur.WriteByte('\'')
						k += 2
						continue
					}
					inQuote = false
					k++
					continue
				}
				cur.WriteByte(ch)
				k++
				continue
			}

			switch ch {
			case '\'':
				inQuote = true
			case ',':
				fields = append(fields, strings.TrimSpace(cur.String()))
				cur.Reset()
			case ')':
				fields = append(fields, strings.TrimSpace(cur.String()))
				validTuple = true
				k++
				goto doneTuple
			default:
				cur.WriteByte(ch)
			}
			k++
		}
	doneTuple:
		if validTuple && len(fields) >= 2 {
			tuples = append(tuples, fields)
		}
		i = k
	}
	return tuples
}

func detectTwoColHeader(rows [][]string, colA, colB []string) (int, int, int) {
	if len(rows) == 0 {
		return 0, 1, 0
	}
	header := rows[0]
	idxA, idxB := -1, -1
	for i, h := range header {
		low := strings.ToLower(strings.TrimSpace(h))
		for _, ca := range colA {
			if low == ca {
				idxA = i
			}
		}
		for _, cb := range colB {
			if low == cb {
				idxB = i
			}
		}
	}
	if idxA >= 0 && idxB >= 0 {
		return idxA, idxB, 1
	}
	return 0, 1, 0
}

func detectCoordHeader(rows [][]string) (int, int, int, int) {
	header := rows[0]
	codeIdx, latIdx, lngIdx := -1, -1, -1
	for i, h := range header {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "kemendagri_code", "kode_dagri", "kode", "code", "id":
			codeIdx = i
		case "lat", "latitude":
			latIdx = i
		case "lng", "lon", "long", "longitude":
			lngIdx = i
		}
	}
	if codeIdx >= 0 && latIdx >= 0 && lngIdx >= 0 {
		return codeIdx, latIdx, lngIdx, 1
	}
	return 0, 1, 2, 0
}

func firstStringField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch tv := v.(type) {
			case string:
				if s := strings.TrimSpace(tv); s != "" {
					return s
				}
			case float64:
				return strconv.FormatInt(int64(tv), 10)
			}
		}
	}
	return ""
}

func stripNonDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isValidIDPostal(p string) bool {
	return len(p) == 5 && p[0] >= '1' && p[0] <= '9'
}

func isInsideIndonesiaBBox(lat, lng float64) bool {
	return lat >= -11.5 && lat <= 6.5 && lng >= 94.5 && lng <= 141.5
}
