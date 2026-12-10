package alamat

import (
	"strings"
	"unicode"
)

// MaxAddressLength prevents abuse/DoS from pathologically long input strings.
const MaxAddressLength = 2048

// regionAliases maps common Indonesian city/regency/province abbreviations and colloquial names
// to canonical lowercase forms used during wilayah matching.
var regionAliases = map[string]string{
	"jaksel":        "jakarta selatan",
	"jakpus":        "jakarta pusat",
	"jakbar":        "jakarta barat",
	"jaktim":        "jakarta timur",
	"jakut":         "jakarta utara",
	"tangsel":       "tangerang selatan",
	"sby":           "surabaya",
	"bdg":           "bandung",
	"smg":           "semarang",
	"mlg":           "malang",
	"jbr":           "jember",
	"jogja":         "yogyakarta",
	"yogya":         "yogyakarta",
	"solo":          "surakarta",
	"bks":           "bekasi",
	"dpk":           "depok",
	"bgr":           "bogor",
	"tgr":           "tangerang",
	"sda":           "sidoarjo",
	"bwi":           "banyuwangi",
	"dps":           "denpasar",
	"mdn":           "medan",
	"plg":           "palembang",
	"btm":           "batam",
	"pku":           "pekanbaru",
	"pdg":           "padang",
	"bdl":           "bandar lampung",
	"bpp":           "balikpapan",
	"smd":           "samarinda",
	"ptk":           "pontianak",
	"bjm":           "banjarmasin",
	"mks":           "makassar",
	"makasar":       "makassar",
	"mdo":           "manado",
	"jyp":           "jayapura",
	"jabar":         "jawa barat",
	"jateng":        "jawa tengah",
	"jatim":         "jawa timur",
	"dki":           "dki jakarta",
	"diy":           "di yogyakarta",
	"sumut":         "sumatera utara",
	"sumbar":        "sumatera barat",
	"sumsel":        "sumatera selatan",
	"kaltim":        "kalimantan timur",
	"kalbar":        "kalimantan barat",
	"kalsel":        "kalimantan selatan",
	"sulsel":        "sulawesi selatan",
	"sulut":         "sulawesi utara",
	"kepri":         "kepulauan riau",
	"ntb":           "nusa tenggara barat",
	"ntt":           "nusa tenggara timur",
	"benhil":        "bendungan hilir",
	"pik":           "pantai indah kapuk",
	"bsd":           "bsd city",
	"suhat":         "soekarno hatta",
	"rawabuntu":     "rawa buntu",
	"buahbatu":      "buah batu",
	"pasirkaliki":   "pasir kaliki",
	"pondokgede":    "pondok gede",
	"dukuhpakis":    "dukuh pakis",
	"kalirungkut":   "kali rungkut",
	"jemberlor":     "jember lor",
	"jemberkidul":   "jember kidul",
	"tegalbesar":    "tegal besar",
	"bandarlampung": "bandar lampung",
}

// adminStopPrefixes are prefixes stripped when normalizing administrative region names for matching.
var adminStopPrefixes = []string{
	"kota administrasi ",
	"kabupaten administrasi ",
	"kabupaten ",
	"kab. ",
	"kab ",
	"kota ",
	"kodya ",
	"kecamatan ",
	"kec. ",
	"kec ",
	"kelurahan ",
	"kel. ",
	"kel ",
	"desa ",
	"ds. ",
	"ds ",
	"provinsi ",
	"propinsi ",
	"prov. ",
	"prov ",
	"prop. ",
	"prop ",
}

// SanitizeInput strips unsafe control chars and enforces length limits.
func SanitizeInput(raw string) (string, bool) {
	truncated := false
	if len(raw) > MaxAddressLength {
		raw = raw[:MaxAddressLength]
		truncated = true
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if r == '\n' || r == '\r' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return collapseSpaces(b.String()), truncated
}

// NormalizeForMatch lowercases, removes punctuation, collapses whitespace, and strips admin prefixes.
func NormalizeForMatch(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	cleaned := strings.TrimSpace(b.String())
	for _, p := range adminStopPrefixes {
		if strings.HasPrefix(cleaned, p) {
			cleaned = strings.TrimSpace(strings.TrimPrefix(cleaned, p))
		}
	}
	return cleaned
}

// ExpandAliases expands known Indonesian regional abbreviations token-by-token.
func ExpandAliases(normalized string) string {
	tokens := strings.Fields(normalized)
	if len(tokens) == 0 {
		return ""
	}
	out := make([]string, 0, len(tokens)+2)
	for _, tok := range tokens {
		if expanded, ok := regionAliases[tok]; ok {
			out = append(out, strings.Fields(expanded)...)
		} else {
			out = append(out, tok)
		}
	}
	return strings.Join(out, " ")
}

// TokenizeClean splits text into clean lowercase alphanumeric tokens.
func TokenizeClean(s string) []string {
	s = strings.ToLower(s)
	var tokens []string
	var cur strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

// TitleCaseID formats Indonesian street/place names into clean Title Case while preserving acronyms.
func TitleCaseID(s string) string {
	s = collapseSpaces(s)
	if s == "" {
		return ""
	}
	acronyms := map[string]string{
		"dki": "DKI", "diy": "DIY", "bsd": "BSD", "scbd": "SCBD",
		"pik": "PIK", "rt": "RT", "rw": "RW", "km": "KM",
		"rs": "RS", "rsud": "RSUD", "ugm": "UGM", "itb": "ITB",
		"its": "ITS", "ui": "UI", "ub": "UB", "pt": "PT", "cv": "CV",
		"ii": "II", "iii": "III", "iv": "IV", "vi": "VI", "vii": "VII",
		"viii": "VIII", "ix": "IX", "xi": "XI", "xii": "XII",
	}
	words := strings.Fields(s)
	for i, w := range words {
		low := strings.ToLower(w)
		if acr, ok := acronyms[low]; ok {
			words[i] = acr
			continue
		}
		// Keep alphanumeric codes like "14B", "C2", "H-12" uppercased
		if containsDigit(w) {
			words[i] = strings.ToUpper(w)
			continue
		}
		runes := []rune(low)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
		}
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}

func containsDigit(s string) bool {
	for _, r := range s {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func pad3(num string) string {
	num = strings.TrimLeft(strings.TrimSpace(num), "0")
	if num == "" {
		return "000"
	}
	for len(num) < 3 {
		num = "0" + num
	}
	return num
}
