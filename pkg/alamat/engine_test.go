package alamat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseUserExample_JemberKaliwates(t *testing.T) {
	eng, err := NewDefaultEngine()
	if err != nil {
		t.Fatalf("NewDefaultEngine failed: %v", err)
	}

	raw := "Jl. Gajah Mada Gg. 2 No 14B RT01/02 Kaliwates Jember"
	res := eng.Parse(raw, &ParseOptions{TopCandidates: 3, IncludeHints: true})

	if res.Components.Street != "Jalan Gajah Mada" {
		t.Errorf("expected Street 'Jalan Gajah Mada', got %q", res.Components.Street)
	}
	if res.Components.Alley != "Gang 2" {
		t.Errorf("expected Alley 'Gang 2', got %q", res.Components.Alley)
	}
	if res.Components.HouseNumber != "14B" {
		t.Errorf("expected HouseNumber '14B', got %q", res.Components.HouseNumber)
	}
	if res.Components.RT != "001" || res.Components.RW != "002" {
		t.Errorf("expected RT 001 / RW 002, got RT=%q RW=%q", res.Components.RT, res.Components.RW)
	}
	if res.Wilayah == nil {
		t.Fatalf("expected non-nil Wilayah")
	}
	if res.Wilayah.KemendagriCode != "35.09.20.1001" {
		t.Errorf("expected Kemendagri 35.09.20.1001, got %q", res.Wilayah.KemendagriCode)
	}
	if res.Wilayah.BPSCode != "3509190006" {
		t.Errorf("expected BPS 3509190006, got %q", res.Wilayah.BPSCode)
	}
	if res.Wilayah.PostalCode != "68131" {
		t.Errorf("expected PostalCode 68131, got %q", res.Wilayah.PostalCode)
	}
	if res.Confidence.Overall < 0.85 {
		t.Errorf("expected high overall confidence >= 0.85, got %.2f", res.Confidence.Overall)
	}
}

func TestParseMessyIndonesianAddresses(t *testing.T) {
	eng, err := NewDefaultEngine()
	if err != nil {
		t.Fatalf("NewDefaultEngine failed: %v", err)
	}

	tests := []struct {
		name           string
		input          string
		wantKemendagri string
		wantLevel      string
		wantStreet     string
		wantComplex    string
		wantLandmark   string
	}{
		{
			name:           "Perumahan + Blok + RT/RW + Postal Code (Malang)",
			input:          "Perum Griya Shanta Blok H-12 RT 04 RW 07 Mojolangu Lowokwaru Malang 65142",
			wantKemendagri: "35.73.05.1004",
			wantLevel:      "subdistrict",
			wantComplex:    "Perumahan Griya Shanta",
		},
		{
			name:           "Typo District + Abbreviation Jaksel + Parenthetical Landmark",
			input:          "Jln. Sudirmn Kav 52-53 Senayan Kebyoran Baru Jaksel (dekat MRT Istora)",
			wantKemendagri: "31.74.07.1003",
			wantLevel:      "subdistrict",
			wantStreet:     "Jalan Sudirmn",
			wantLandmark:   "dekat MRT Istora",
		},
		{
			name:           "Apartment + Tower + Floor + Unit",
			input:          "Apt. Kalibata City Tower Damar Lt. 12 Unit 12AB Pancoran Jaksel",
			wantKemendagri: "31.74.08.1001",
			wantLevel:      "subdistrict",
			wantComplex:    "Apartemen Kalibata City, Tower Damar",
		},
		{
			name:           "Colloquial Jogja + Street No",
			input:          "Jl Malioboro no. 10 Suryatmajan Danurejan Jogja",
			wantKemendagri: "34.71.04.1001",
			wantLevel:      "subdistrict",
			wantStreet:     "Jalan Malioboro",
		},
		{
			name:           "Surabaya Abbreviation Sby + Roman Slash Number",
			input:          "Jl. Darmo Permai Selatan III/18 Pradahkalikendal Dukuhpakis Sby 60226",
			wantKemendagri: "35.78.21.1003",
			wantLevel:      "subdistrict",
		},
		{
			name:           "BSD City Tangsel Cluster",
			input:          "Komp. BSD City Cluster The Zora Blok C2 No. 5 Serpong Tangsel",
			wantKemendagri: "36.74.01.1004",
			wantLevel:      "subdistrict",
		},
		{
			name:           "Explicit Patokan Landmark Bali",
			input:          "Jl. Raya Canggu No. 88 Kuta Utara Badung Bali, patokan depan Alfamart",
			wantKemendagri: "51.03.06.2002",
			wantLevel:      "subdistrict",
			wantLandmark:   "patokan depan Alfamart",
		},
		{
			name:           "City-only address rolls up to regency without hallucinating subdistrict",
			input:          "Jl. Ahmad Yani No. 15 Surabaya",
			wantKemendagri: "35.78",
			wantLevel:      "regency",
			wantStreet:     "Jalan Ahmad Yani",
		},
		{
			name:           "Typo Kaliwates (Kalwates) in Jember",
			input:          "Jl Hayam Wuruk No 7 Kalwates Jbr",
			wantKemendagri: "35.09.20.1001",
			wantLevel:      "subdistrict",
			wantStreet:     "Jalan Hayam Wuruk",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := eng.Parse(tc.input, nil)
			if res.Wilayah == nil {
				t.Fatalf("expected Wilayah match for %q, got nil", tc.input)
			}
			if res.Wilayah.KemendagriCode != tc.wantKemendagri {
				t.Errorf("KemendagriCode = %q, want %q (matched: %+v)", res.Wilayah.KemendagriCode, tc.wantKemendagri, res.Wilayah)
			}
			if res.Wilayah.MatchedLevel != tc.wantLevel {
				t.Errorf("MatchedLevel = %q, want %q", res.Wilayah.MatchedLevel, tc.wantLevel)
			}
			if tc.wantStreet != "" && res.Components.Street != tc.wantStreet {
				t.Errorf("Street = %q, want %q", res.Components.Street, tc.wantStreet)
			}
			if tc.wantComplex != "" && res.Components.Complex != tc.wantComplex {
				t.Errorf("Complex = %q, want %q", res.Components.Complex, tc.wantComplex)
			}
			if tc.wantLandmark != "" && res.Components.Landmark != tc.wantLandmark {
				t.Errorf("Landmark = %q, want %q", res.Components.Landmark, tc.wantLandmark)
			}
		})
	}
}

func TestPostalCodeMismatchWarning(t *testing.T) {
	eng, err := NewDefaultEngine()
	if err != nil {
		t.Fatalf("NewDefaultEngine failed: %v", err)
	}
	// Correct wilayah is Kaliwates Jember (68131), but user typed wrong postal code 68199
	res := eng.Parse("Jl. Gajah Mada No 14B Kel. Kaliwates Kec. Kaliwates Jember 68199", nil)
	if res.Wilayah == nil || res.Wilayah.KemendagriCode != "35.09.20.1001" {
		t.Fatalf("expected Kaliwates match despite wrong postal code, got %+v", res.Wilayah)
	}
	foundWarning := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "postal_code_mismatch") {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Errorf("expected postal_code_mismatch warning, got %v", res.Warnings)
	}
}

func TestCustomCSVLoaderAndSecurityBoundaries(t *testing.T) {
	tmpDir := t.TempDir()
	csvPath := filepath.Join(tmpDir, "custom.csv")
	csvContent := `kemendagri_code,bps_code,level,province,regency,district,subdistrict,postal_code,lat,lng,aliases
35.09.20.1001,3509190006,subdistrict,Jawa Timur,Kabupaten Jember,Kaliwates,Kaliwates,68131,-8.1806,113.6681,jbr|jember
`
	if err := os.WriteFile(csvPath, []byte(csvContent), 0600); err != nil {
		t.Fatalf("write temp csv: %v", err)
	}

	// Valid load within allowedBaseDir
	eng, err := NewEngineFromFile(csvPath, tmpDir)
	if err != nil {
		t.Fatalf("NewEngineFromFile valid CSV failed: %v", err)
	}
	if eng.RecordCount() != 1 {
		t.Errorf("expected 1 record, got %d", eng.RecordCount())
	}

	// Security test 1: Path traversal escaping allowedBaseDir must fail
	escapePath := filepath.Join(tmpDir, "..", "etc", "passwd")
	if _, err := LoadDatasetFile(escapePath, tmpDir); err == nil {
		t.Errorf("expected error for path traversal outside allowedBaseDir")
	}

	// Security test 2: Partial directory prefix bypass (/tmp/abc-malicious vs /tmp/abc)
	siblingDir := tmpDir + "-malicious"
	_ = os.MkdirAll(siblingDir, 0700)
	defer os.RemoveAll(siblingDir)
	maliciousFile := filepath.Join(siblingDir, "evil.json")
	_ = os.WriteFile(maliciousFile, []byte("[]"), 0600)
	if _, err := LoadDatasetFile(maliciousFile, tmpDir); err == nil {
		t.Errorf("expected error for partial directory prefix bypass")
	}

	// Security test 3: Disallowed file extension
	badExt := filepath.Join(tmpDir, "data.txt")
	_ = os.WriteFile(badExt, []byte("hello"), 0600)
	if _, err := LoadDatasetFile(badExt, tmpDir); err == nil {
		t.Errorf("expected error for disallowed file extension .txt")
	}

	// Security test 4: Oversized input truncation & control char sanitization
	huge := "Jl. Gajah Mada " + strings.Repeat("A", MaxAddressLength+500) + "\x00\x07 Kaliwates Jember"
	res := eng.Parse(huge, nil)
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "truncated") {
		t.Errorf("expected truncation warning for oversized address, got %v", res.Warnings)
	}
}

func BenchmarkEngineParse(b *testing.B) {
	eng, err := NewDefaultEngine()
	if err != nil {
		b.Fatal(err)
	}
	addr := "Jl. Gajah Mada Gg. 2 No 14B RT01/02 Kaliwates Jember"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = eng.Parse(addr, nil)
	}
}
