package alamat

// Coordinates represents WGS84 latitude and longitude for an administrative area.
type Coordinates struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// WilayahRecord represents a single administrative region entry from Kemendagri/BPS.
type WilayahRecord struct {
	KemendagriCode string      `json:"kemendagri_code"`
	BPSCode        string      `json:"bps_code"`
	Level          string      `json:"level"` // "province", "regency", "district", "subdistrict"
	Province       string      `json:"province"`
	Regency        string      `json:"regency"`
	District       string      `json:"district"`
	Subdistrict    string      `json:"subdistrict,omitempty"`
	PostalCode     string      `json:"postal_code,omitempty"`
	Coordinates    Coordinates `json:"coordinates"`
	Aliases        []string    `json:"aliases,omitempty"`
}

// AddressComponents holds the parsed micro-level parts of an Indonesian address.
type AddressComponents struct {
	Street      string `json:"street,omitempty"`
	Alley       string `json:"alley,omitempty"`
	HouseNumber string `json:"house_number,omitempty"`
	Block       string `json:"block,omitempty"`
	Kavling     string `json:"kavling,omitempty"`
	Floor       string `json:"floor,omitempty"`
	Unit        string `json:"unit,omitempty"`
	RT          string `json:"rt,omitempty"`
	RW          string `json:"rw,omitempty"`
	Complex     string `json:"complex,omitempty"`
	Landmark    string `json:"landmark,omitempty"`
	PostalCode  string `json:"postal_code,omitempty"`
	Extra       string `json:"extra,omitempty"`
}

// AdminHints holds explicit administrative labels extracted from the raw address
// (e.g., "Kel. Kaliwates", "Kec. Lowokwaru", "Kab. Jember").
type AdminHints struct {
	Subdistrict string `json:"subdistrict,omitempty"`
	District    string `json:"district,omitempty"`
	Regency     string `json:"regency,omitempty"`
	Province    string `json:"province,omitempty"`
}

// MatchedWilayah represents the best-matching administrative region.
type MatchedWilayah struct {
	MatchedLevel   string      `json:"matched_level"`
	Province       string      `json:"province"`
	Regency        string      `json:"regency,omitempty"`
	District       string      `json:"district,omitempty"`
	Subdistrict    string      `json:"subdistrict,omitempty"`
	PostalCode     string      `json:"postal_code,omitempty"`
	KemendagriCode string      `json:"kemendagri_code"`
	BPSCode        string      `json:"bps_code"`
	Coordinates    Coordinates `json:"coordinates"`
}

// WilayahCandidate represents a ranked wilayah match candidate.
type WilayahCandidate struct {
	Wilayah     MatchedWilayah `json:"wilayah"`
	Score       float64        `json:"score"`
	MatchMethod string         `json:"match_method"`
	MatchedBy   []string       `json:"matched_by,omitempty"`
}

// ConfidenceMetrics summarizes parser and wilayah matching confidence.
type ConfidenceMetrics struct {
	Overall           float64 `json:"overall"`
	WilayahMatch      float64 `json:"wilayah_match"`
	ParseCompleteness float64 `json:"parse_completeness"`
	MatchMethod       string  `json:"match_method"`
}

// ParseResult is the structured output returned for a single Indonesian address.
type ParseResult struct {
	Raw        string             `json:"raw"`
	Normalized string             `json:"normalized"`
	Components AddressComponents  `json:"components"`
	AdminHints *AdminHints        `json:"admin_hints,omitempty"`
	Wilayah    *MatchedWilayah    `json:"wilayah,omitempty"`
	Confidence ConfidenceMetrics  `json:"confidence"`
	Candidates []WilayahCandidate `json:"candidates,omitempty"`
	Warnings   []string           `json:"warnings,omitempty"`
	LatencyUS  int64              `json:"latency_us"`
}

// ParseOptions configures behavior for a single Parse invocation.
type ParseOptions struct {
	TopCandidates int  // Number of alternative candidates to include (default 3)
	IncludeHints  bool // Whether to include raw extracted admin_hints in output
}
