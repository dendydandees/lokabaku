package etl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiffDatasets_SafeUpgradePassesGate(t *testing.T) {
	tmpDir := t.TempDir()
	oldCSV := filepath.Join(tmpDir, "wilayah-2025.1.csv")
	newCSV := filepath.Join(tmpDir, "wilayah-2026.1.csv")
	goldenJSON := filepath.Join(tmpDir, "golden.json")

	oldData := `kemendagri_code,bps_code,level,province,regency,district,subdistrict,postal_code,lat,lng,aliases
35.09.20.1001,3509190006,subdistrict,Jawa Timur,Kabupaten Jember,Kaliwates,Kaliwates,68131,-8.180600,113.668100,jbr|jember
35.09.20.1002,3509190005,subdistrict,Jawa Timur,Kabupaten Jember,Kaliwates,Sempusari,68135,-8.188900,113.658200,jbr
`
	// Safe update: adds 1 new kelurahan (pemekaran) and keeps all existing codes intact
	newData := `kemendagri_code,bps_code,level,province,regency,district,subdistrict,postal_code,lat,lng,aliases
35.09.20.1001,3509190006,subdistrict,Jawa Timur,Kabupaten Jember,Kaliwates,Kaliwates,68131,-8.180600,113.668100,jbr|jember
35.09.20.1002,3509190005,subdistrict,Jawa Timur,Kabupaten Jember,Kaliwates,Sempusari,68135,-8.188900,113.658200,jbr
35.09.20.1003,3509190001,subdistrict,Jawa Timur,Kabupaten Jember,Kaliwates,Mangli,68136,-8.191200,113.643500,jbr
`
	golden := `[
  {
    "name": "Kaliwates Jember",
    "input": "Jl. Gajah Mada Gg. 2 No 14B RT01/02 Kaliwates Jember",
    "expected_kemendagri": "35.09.20.1001",
    "expected_bps": "3509190006",
    "expected_postal": "68131",
    "expected_level": "subdistrict",
    "min_confidence": 0.90
  }
]`
	_ = os.WriteFile(oldCSV, []byte(oldData), 0600)
	_ = os.WriteFile(newCSV, []byte(newData), 0600)
	_ = os.WriteFile(goldenJSON, []byte(golden), 0600)

	rep, err := DiffDatasets(oldCSV, newCSV, DiffOptions{
		GoldenPath:     goldenJSON,
		AllowedBaseDir: tmpDir,
		Gate:           DefaultQualityGateConfig(),
	})
	if err != nil {
		t.Fatalf("DiffDatasets failed: %v", err)
	}
	if !rep.GatePassed {
		t.Errorf("expected GatePassed=true, got failures: %v", rep.GateFailures)
	}
	if rep.Summary.Added != 1 || rep.Summary.Removed != 0 {
		t.Errorf("expected Added=1 Removed=0, got %+v", rep.Summary)
	}
	if rep.Golden == nil || rep.Golden.Passed != 1 || rep.Golden.PassPct != 100 {
		t.Errorf("expected 100%% golden pass, got %+v", rep.Golden)
	}
}

func TestDiffDatasets_DetectsBrokenUpdateAndRegressions(t *testing.T) {
	tmpDir := t.TempDir()
	oldCSV := filepath.Join(tmpDir, "wilayah-2025.1.csv")
	brokenCSV := filepath.Join(tmpDir, "wilayah-broken.csv")
	goldenJSON := filepath.Join(tmpDir, "golden.json")

	oldData := `kemendagri_code,bps_code,level,province,regency,district,subdistrict,postal_code,lat,lng,aliases
35.09.20.1001,3509190006,subdistrict,Jawa Timur,Kabupaten Jember,Kaliwates,Kaliwates,68131,-8.180600,113.668100,jbr|jember
35.09.20.1002,3509190005,subdistrict,Jawa Timur,Kabupaten Jember,Kaliwates,Sempusari,68135,-8.188900,113.658200,jbr
`
	// Broken update: accidentally dropped 50% of records AND wiped out postal_code + bps_code on remaining row!
	brokenData := `kemendagri_code,bps_code,level,province,regency,district,subdistrict,postal_code,lat,lng,aliases
35.09.20.1002,,subdistrict,Jawa Timur,Kabupaten Jember,Kaliwates,Sempusari,,-8.188900,113.658200,jbr
`
	golden := `[
  {
    "name": "Kaliwates Jember",
    "input": "Jl. Gajah Mada Gg. 2 No 14B RT01/02 Kaliwates Jember",
    "expected_kemendagri": "35.09.20.1001",
    "expected_bps": "3509190006",
    "expected_postal": "68131"
  }
]`
	_ = os.WriteFile(oldCSV, []byte(oldData), 0600)
	_ = os.WriteFile(brokenCSV, []byte(brokenData), 0600)
	_ = os.WriteFile(goldenJSON, []byte(golden), 0600)

	rep, err := DiffDatasets(oldCSV, brokenCSV, DiffOptions{
		GoldenPath:     goldenJSON,
		AllowedBaseDir: tmpDir,
		Gate:           DefaultQualityGateConfig(),
	})
	if err != nil {
		t.Fatalf("DiffDatasets failed: %v", err)
	}
	if rep.GatePassed {
		t.Fatalf("expected GatePassed=false for broken dataset, got true")
	}
	joined := strings.Join(rep.GateFailures, " | ")
	for _, want := range []string{"removal rate", "BPS coverage dropped", "postal code coverage dropped", "golden suite pass rate"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected gate failure containing %q, got: %s", want, joined)
		}
	}
}

func TestGoldenSuiteAgainstEmbeddedMVP(t *testing.T) {
	root := filepath.Join("..", "..")
	rep, err := RunGoldenSuite(
		filepath.Join(root, "pkg", "alamat", "data", "wilayah_mvp.json"),
		filepath.Join(root, "testdata", "golden_addresses.json"),
		"",
	)
	if err != nil {
		t.Fatalf("RunGoldenSuite failed: %v", err)
	}
	if rep.Total != 10 || rep.Passed != 10 || rep.Failed != 0 {
		t.Fatalf("expected 10/10 golden pass against MVP dataset, got %+v", rep)
	}
}
