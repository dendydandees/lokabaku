package alamat

import (
	"regexp"
	"strings"
)

// Pre-compiled RE2-safe (linear-time, ReDoS-free) regexes for Indonesian address parsing.
var (
	// Parenthetical landmarks e.g. "(dekat Indomaret)", "(depan masjid)"
	reParenLandmark = regexp.MustCompile(`\(([^()]{2,120})\)`)

	// Explicit landmark prefixes at end or comma-delimited
	reExplicitLandmark = regexp.MustCompile(`(?i)(?:^|[,\s])((?:patokan|ancer[- ]?ancer|dekat|dkt\.?|depan|dpn\.?|sebelah|sblh\.?|samping|belakang|blkg\.?|seberang|sebrang)\s*:?\s*[^,;]{2,90})`)

	// Indonesian 5-digit postal code (10000 - 99999)
	rePostalCode = regexp.MustCompile(`\b([1-9][0-9]{4})\b`)

	// RT/RW combined: RT01/02, RT 01 RW 02, RT.001/RW.002, RT 1 / 2
	reRTRW = regexp.MustCompile(`(?i)\bRT\.?\s*0*(\d{1,3})\s*(?:/\s*(?:RW\.?\s*)?|RW\.?\s+)0*(\d{1,3})\b`)
	reRT   = regexp.MustCompile(`(?i)\bRT\.?\s*0*(\d{1,3})\b`)
	reRW   = regexp.MustCompile(`(?i)\bRW\.?\s*0*(\d{1,3})\b`)

	// Prefix triggers for boundary-scanned fields
	rePrefixKel     = regexp.MustCompile(`(?i)\b(?:kelurahan|kel\.?|desa|ds\.?)\s+`)
	rePrefixKec     = regexp.MustCompile(`(?i)\b(?:kecamatan|kec\.?)\s+`)
	rePrefixReg     = regexp.MustCompile(`(?i)\b(?:kabupaten|kab\.?|kota\s+adm(?:inistrasi)?\.?|kota|kodya)\s+`)
	rePrefixProv    = regexp.MustCompile(`(?i)\b(?:provinsi|propinsi|prov\.?|prop\.?)\s+`)
	rePrefixStreet  = regexp.MustCompile(`(?i)\b(?:jalan|jln\.?|jl\.?)\s+`)
	rePrefixComplex = regexp.MustCompile(`(?i)\b(perumahan|perum\.?|kompleks|komplek|komp\.?|cluster|residence|apartemen|apt\.?|ruko|rukan|tower|gedung|menara)\s+`)

	// Floor & Unit (common in apartments/offices)
	reFloor = regexp.MustCompile(`(?i)\b(?:lantai|lt\.?)\s*([0-9]{1,3}[a-zA-Z]?|GF|UG|LG|B[0-9])\b`)
	reUnit  = regexp.MustCompile(`(?i)\b(?:unit|kamar|kmr\.?|suite)\s*#?\s*([a-zA-Z0-9\-/]{1,12})\b`)

	// Kavling, Block, House Number, Alley
	reKavling = regexp.MustCompile(`(?i)\b(?:kavling|kav\.?)\s*([a-zA-Z0-9\-/]{1,14})\b`)
	reBlock   = regexp.MustCompile(`(?i)\b(?:blok|blk\.?)\s*([a-zA-Z0-9]{1,5}(?:\s*-\s*[a-zA-Z0-9]{1,5})?)\b`)
	reHouseNo = regexp.MustCompile(`(?i)\b(?:nomor|no\.?)\s*([0-9]{1,5}[a-zA-Z]?(?:[-/][0-9a-zA-Z]{1,4})?)\b`)
	reAlley   = regexp.MustCompile(`(?i)\b(?:gang|gg\.?)\s+([a-zA-Z0-9][a-zA-Z0-9\-]{0,20}(?:\s+[0-9a-zA-Z]{1,10})?)\b`)

	// Standalone slash number e.g. "III/18" or "IV/12A"
	reSlashNum = regexp.MustCompile(`\b([IVX]{1,4}/[0-9]{1,4}[a-zA-Z]?)\b`)
)

// Boundary marker sets used by extractFieldAfterPrefix (zero-backtracking, O(n)).
var (
	adminBoundaries = map[string]bool{
		"kel": true, "kelurahan": true, "desa": true, "ds": true,
		"kec": true, "kecamatan": true,
		"kab": true, "kabupaten": true, "kota": true, "kodya": true,
		"prov": true, "provinsi": true, "prop": true, "propinsi": true,
	}
	streetBoundaries = map[string]bool{
		"gang": true, "gg": true,
		"no": true, "nomor": true,
		"blok": true, "blk": true,
		"kav": true, "kavling": true,
		"lt": true, "lantai": true,
		"unit": true, "kamar": true, "kmr": true,
		"rt": true, "rw": true,
		"kel": true, "kelurahan": true, "desa": true, "ds": true,
		"kec": true, "kecamatan": true,
		"kab": true, "kabupaten": true, "kota": true, "kodya": true,
		"prov": true, "provinsi": true, "prop": true, "propinsi": true,
	}
	complexBoundaries = map[string]bool{
		"perumahan": true, "perum": true, "kompleks": true, "komplek": true, "komp": true,
		"cluster": true, "residence": true, "apartemen": true, "apt": true,
		"ruko": true, "rukan": true, "tower": true, "gedung": true, "menara": true,
		"jalan": true, "jln": true, "jl": true,
		"gang": true, "gg": true,
		"no": true, "nomor": true,
		"blok": true, "blk": true,
		"kav": true, "kavling": true,
		"lt": true, "lantai": true,
		"unit": true, "rt": true, "rw": true,
		"kel": true, "kelurahan": true, "desa": true, "ds": true,
		"kec": true, "kecamatan": true,
		"kab": true, "kabupaten": true, "kota": true, "kodya": true,
		"prov": true, "provinsi": true,
	}
)

// parsedRaw holds intermediate extraction output before wilayah matching.
type parsedRaw struct {
	Components AddressComponents
	Hints      AdminHints
	Residual   string   // Remaining text likely containing administrative region names
	Segments   []string // Comma/semicolon segments for fallback matching
	Warnings   []string
	StreetSpan string // Raw street text before wilayah tail-trimming
}

// parseAddressStructure extracts structured micro-components, explicit admin hints,
// and residual administrative tokens from an Indonesian address string.
func parseAddressStructure(raw string) parsedRaw {
	var out parsedRaw
	clean, truncated := SanitizeInput(raw)
	if truncated {
		out.Warnings = append(out.Warnings, "input exceeded maximum length and was truncated")
	}
	if clean == "" {
		return out
	}

	work := clean

	// 1. Extract parenthetical landmarks/notes
	if loc := reParenLandmark.FindStringSubmatchIndex(work); loc != nil {
		inner := strings.TrimSpace(work[loc[2]:loc[3]])
		if inner != "" {
			out.Components.Landmark = inner
			work = collapseSpaces(work[:loc[0]] + " " + work[loc[1]:])
		}
	}

	// 2. Extract explicit landmark clauses (e.g., "patokan depan Alfamart")
	if out.Components.Landmark == "" {
		if loc := reExplicitLandmark.FindStringSubmatchIndex(work); loc != nil {
			full := strings.TrimSpace(work[loc[2]:loc[3]])
			if full != "" {
				out.Components.Landmark = full
				work = collapseSpaces(work[:loc[0]] + " " + work[loc[1]:])
			}
		}
	}

	// 3. Extract 5-digit Indonesian postal code (prefer the last valid 5-digit match)
	if all := rePostalCode.FindAllStringSubmatchIndex(work, -1); len(all) > 0 {
		last := all[len(all)-1]
		out.Components.PostalCode = work[last[2]:last[3]]
		work = collapseSpaces(work[:last[0]] + " " + work[last[1]:])
	}

	// 4. Extract RT / RW
	if loc := reRTRW.FindStringSubmatchIndex(work); loc != nil {
		out.Components.RT = pad3(work[loc[2]:loc[3]])
		out.Components.RW = pad3(work[loc[4]:loc[5]])
		work = collapseSpaces(work[:loc[0]] + " , " + work[loc[1]:])
	} else {
		if loc := reRT.FindStringSubmatchIndex(work); loc != nil {
			out.Components.RT = pad3(work[loc[2]:loc[3]])
			work = collapseSpaces(work[:loc[0]] + " , " + work[loc[1]:])
		}
		if loc := reRW.FindStringSubmatchIndex(work); loc != nil {
			out.Components.RW = pad3(work[loc[2]:loc[3]])
			work = collapseSpaces(work[:loc[0]] + " , " + work[loc[1]:])
		}
	}

	// 5. Extract explicit administrative labels (Kel/Desa, Kec, Kab/Kota, Prov)
	if val, next := extractFieldAfterPrefix(work, rePrefixKel, adminBoundaries, 4); val != "" {
		out.Hints.Subdistrict = val
		work = next
	}
	if val, next := extractFieldAfterPrefix(work, rePrefixKec, adminBoundaries, 4); val != "" {
		out.Hints.District = val
		work = next
	}
	if val, next := extractFieldAfterPrefix(work, rePrefixReg, adminBoundaries, 4); val != "" {
		out.Hints.Regency = val
		work = next
	}
	if val, next := extractFieldAfterPrefix(work, rePrefixProv, adminBoundaries, 4); val != "" {
		out.Hints.Province = val
		work = next
	}

	// 6. Extract Street first (while Gang/No/Blok/Kav markers are still present as boundaries!)
	if val, next := extractFieldAfterPrefix(work, rePrefixStreet, streetBoundaries, 8); val != "" {
		// Also split off Roman-slash numbers like "III/18" if embedded in street name
		if sloc := reSlashNum.FindStringSubmatchIndex(val); sloc != nil {
			out.Components.HouseNumber = strings.ToUpper(val[sloc[2]:sloc[3]])
			afterSlash := strings.TrimSpace(val[sloc[1]:])
			val = strings.TrimSpace(val[:sloc[0]])
			if afterSlash != "" {
				next = collapseSpaces(next + " , " + afterSlash)
			}
		}
		out.StreetSpan = val
		out.Components.Street = "Jalan " + TitleCaseID(val)
		work = next
	}

	// 7. Extract Complex / Housing / Apartment / Tower (up to 3 chained segments)
	var complexParts []string
	for i := 0; i < 3; i++ {
		loc := rePrefixComplex.FindStringSubmatchIndex(work)
		if loc == nil {
			break
		}
		prefix := normalizeComplexPrefix(work[loc[2]:loc[3]])
		val, consumedEnd := scanUntilBoundary(work[loc[1]:], complexBoundaries, 6)
		val = strings.TrimRight(collapseSpaces(val), ".,")
		if val == "" {
			break
		}
		complexParts = append(complexParts, prefix+" "+TitleCaseID(val))
		work = collapseSpaces(work[:loc[0]] + " , " + work[loc[1]+consumedEnd:])
	}
	if len(complexParts) > 0 {
		out.Components.Complex = strings.Join(complexParts, ", ")
	}

	// 8. Extract Alley / Gang
	if loc := reAlley.FindStringSubmatchIndex(work); loc != nil {
		alleyVal := trimAlleyBoundary(work[loc[2]:loc[3]])
		if alleyVal != "" {
			out.Components.Alley = "Gang " + TitleCaseID(alleyVal)
			consumedEnd := loc[2] + len(alleyVal)
			work = collapseSpaces(work[:loc[0]] + " , " + work[consumedEnd:])
		}
	}

	// 9. Extract Floor & Unit
	if loc := reFloor.FindStringSubmatchIndex(work); loc != nil {
		out.Components.Floor = strings.ToUpper(strings.TrimSpace(work[loc[2]:loc[3]]))
		work = collapseSpaces(work[:loc[0]] + " , " + work[loc[1]:])
	}
	if loc := reUnit.FindStringSubmatchIndex(work); loc != nil {
		out.Components.Unit = strings.ToUpper(strings.TrimSpace(work[loc[2]:loc[3]]))
		work = collapseSpaces(work[:loc[0]] + " , " + work[loc[1]:])
	}

	// 10. Extract Kavling, Block, House Number
	if loc := reKavling.FindStringSubmatchIndex(work); loc != nil {
		out.Components.Kavling = strings.ToUpper(strings.TrimSpace(work[loc[2]:loc[3]]))
		work = collapseSpaces(work[:loc[0]] + " , " + work[loc[1]:])
	}
	if loc := reBlock.FindStringSubmatchIndex(work); loc != nil {
		blk := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(work[loc[2]:loc[3]]), " ", ""))
		out.Components.Block = blk
		work = collapseSpaces(work[:loc[0]] + " , " + work[loc[1]:])
	}
	if out.Components.HouseNumber == "" {
		if loc := reHouseNo.FindStringSubmatchIndex(work); loc != nil {
			out.Components.HouseNumber = strings.ToUpper(strings.TrimSpace(work[loc[2]:loc[3]]))
			work = collapseSpaces(work[:loc[0]] + " , " + work[loc[1]:])
		} else if loc := reSlashNum.FindStringSubmatchIndex(work); loc != nil {
			out.Components.HouseNumber = strings.ToUpper(strings.TrimSpace(work[loc[2]:loc[3]]))
			work = collapseSpaces(work[:loc[0]] + " , " + work[loc[1]:])
		}
	}

	// Clean residual segments
	rawSegs := strings.FieldsFunc(work, func(r rune) bool {
		return r == ',' || r == ';'
	})
	var segs []string
	for _, s := range rawSegs {
		trimmed := strings.Trim(collapseSpaces(s), ".,-:/ ")
		if trimmed != "" {
			segs = append(segs, trimmed)
		}
	}
	out.Segments = segs
	out.Residual = strings.Join(segs, " ")

	return out
}

// extractFieldAfterPrefix finds prefixRe in work and scans forward until comma, semicolon,
// boundary keyword, or maxWords. Returns the extracted value and the remaining work string.
func extractFieldAfterPrefix(work string, prefixRe *regexp.Regexp, boundaries map[string]bool, maxWords int) (string, string) {
	loc := prefixRe.FindStringIndex(work)
	if loc == nil {
		return "", work
	}
	val, consumed := scanUntilBoundary(work[loc[1]:], boundaries, maxWords)
	val = strings.TrimRight(collapseSpaces(val), ".,")
	if val == "" {
		return "", work
	}
	next := collapseSpaces(work[:loc[0]] + " , " + work[loc[1]+consumed:])
	return val, next
}

// scanUntilBoundary linearly scans s word-by-word stopping before ',', ';',
// boundary tokens, or maxWords. Returns extracted slice and bytes consumed in s.
func scanUntilBoundary(s string, boundaries map[string]bool, maxWords int) (string, int) {
	n := len(s)
	i := 0
	words := 0
	lastValidEnd := 0

	for i < n && words < maxWords {
		// Skip spaces
		for i < n && s[i] == ' ' {
			i++
		}
		if i >= n {
			break
		}
		// Stop at comma/semicolon
		if s[i] == ',' || s[i] == ';' {
			break
		}
		// Read next token
		start := i
		for i < n && s[i] != ' ' && s[i] != ',' && s[i] != ';' {
			i++
		}
		rawTok := s[start:i]
		cleanTok := strings.ToLower(strings.Trim(rawTok, ".,:;"))
		if words > 0 && boundaries[cleanTok] {
			break
		}
		// Also stop if token looks like RT01/02 or a 5-digit postal code
		if words > 0 && (strings.HasPrefix(cleanTok, "rt0") || strings.HasPrefix(cleanTok, "rt1") || strings.HasPrefix(cleanTok, "rw0")) {
			break
		}
		words++
		lastValidEnd = i
	}
	return s[:lastValidEnd], lastValidEnd
}

func normalizeComplexPrefix(p string) string {
	low := strings.ToLower(strings.TrimRight(strings.TrimSpace(p), "."))
	switch low {
	case "perum", "perumahan":
		return "Perumahan"
	case "komp", "komplek", "kompleks":
		return "Komplek"
	case "apt", "apartemen":
		return "Apartemen"
	case "cluster":
		return "Cluster"
	case "residence":
		return "Residence"
	case "ruko":
		return "Ruko"
	case "rukan":
		return "Rukan"
	case "tower":
		return "Tower"
	case "gedung":
		return "Gedung"
	case "menara":
		return "Menara"
	default:
		return TitleCaseID(low)
	}
}

func trimAlleyBoundary(s string) string {
	fields := strings.Fields(s)
	if len(fields) <= 1 {
		return strings.TrimSpace(s)
	}
	stopWords := map[string]bool{
		"no": true, "no.": true, "nomor": true,
		"blok": true, "blk": true, "blk.": true,
		"kav": true, "kav.": true, "kavling": true,
		"rt": true, "rw": true, "lt": true, "lt.": true, "unit": true,
	}
	var kept []string
	for i, f := range fields {
		if i > 0 && stopWords[strings.ToLower(f)] {
			break
		}
		kept = append(kept, f)
	}
	return strings.Join(kept, " ")
}
