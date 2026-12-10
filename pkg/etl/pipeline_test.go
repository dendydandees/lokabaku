package etl

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dendydandees/lokabaku/pkg/alamat"
)

func TestETLBuildAndEndToEndAlamatEngine(t *testing.T) {
	root := filepath.Join("..", "..")
	outDir := t.TempDir()

	records, manifest, err := Build(SourceInput{
		Version:        "2025.1-test",
		KemendagriPath: filepath.Join(root, "testdata", "etl", "kemendagri.sql"),
		BPSPath:        filepath.Join(root, "testdata", "etl", "bps_bridging.json"),
		PostalPath:     filepath.Join(root, "testdata", "etl", "kodepos.sql"),
		CoordsPath:     filepath.Join(root, "testdata", "etl", "big_centroids.geojson"),
		AliasesPath:    filepath.Join(root, "data", "aliases_id.csv"),
	})
	if err != nil {
		t.Fatalf("etl.Build failed: %v", err)
	}

	if len(records) != 4 {
		t.Fatalf("expected 4 subdistrict records, got %d", len(records))
	}
	if manifest.Coverage.BPSCoveragePct != 100 || manifest.Coverage.PostalCoveragePct != 100 || manifest.Coverage.CoordsCoveragePct != 100 {
		t.Errorf("expected 100%% coverage across BPS/Postal/Coords, got %+v", manifest.Coverage)
	}
	// Sempusari (35.09.20.1002) has no exact feature in big_centroids.geojson, so it should inherit district 35.09.20
	if manifest.Coverage.FallbackParentCoords != 1 {
		t.Errorf("expected 1 fallback_parent_coords (Sempusari), got %d", manifest.Coverage.FallbackParentCoords)
	}

	// Verify Jakarta Kemendagri vs BPS swap is preserved accurately:
	// Kemendagri 31.71 = Jakarta Pusat -> BPS 3173...
	// Kemendagri 31.74 = Jakarta Selatan -> BPS 3171...
	byCode := make(map[string]alamat.WilayahRecord)
	for _, r := range records {
		byCode[r.KemendagriCode] = r
	}
	if r := byCode["31.71.06.1001"]; r.Regency != "Kota Administrasi Jakarta Pusat" || r.BPSCode != "3173020001" {
		t.Errorf("unexpected Jakarta Pusat record: %+v", r)
	}
	if r := byCode["31.74.07.1003"]; r.Regency != "Kota Administrasi Jakarta Selatan" || r.BPSCode != "3171060008" {
		t.Errorf("unexpected Jakarta Selatan record: %+v", r)
	}
	// Verify BIG Polygon centroid calculation for Kaliwates: avg(-8.1900, -8.1712) = -8.1806, avg(113.6600, 113.6762) = 113.6681
	if r := byCode["35.09.20.1001"]; r.Coordinates.Lat != -8.1806 || r.Coordinates.Lng != 113.6681 {
		t.Errorf("unexpected Kaliwates polygon centroid: %+v", r.Coordinates)
	}

	// Write CSV + Manifest and load directly into alamat.Engine!
	csvPath, manifestPath, err := WriteArtifacts(records, &manifest, outDir, true)
	if err != nil {
		t.Fatalf("WriteArtifacts failed: %v", err)
	}
	if _, err := os.Stat(manifestPath); err != nil {
		t.Fatalf("manifest file missing: %v", err)
	}
	if manifest.OutputSHA256 == "" {
		t.Errorf("expected non-empty output SHA256")
	}

	eng, err := alamat.NewEngineFromFile(csvPath, outDir)
	if err != nil {
		t.Fatalf("NewEngineFromFile on ETL output failed: %v", err)
	}

	res := eng.Parse("Jl. Gajah Mada Gg. 2 No 14B RT01/02 Kaliwates Jember", nil)
	if res.Wilayah == nil || res.Wilayah.KemendagriCode != "35.09.20.1001" || res.Wilayah.BPSCode != "3509190006" {
		t.Fatalf("unexpected parse result from ETL-generated dataset: %+v", res.Wilayah)
	}

	res2 := eng.Parse("Jl. Sudirman Kav 52 Senayan Kebyoran Baru Jaksel", nil)
	if res2.Wilayah == nil || res2.Wilayah.KemendagriCode != "31.74.07.1003" || res2.Wilayah.BPSCode != "3171060008" {
		t.Fatalf("unexpected Jaksel parse result from ETL-generated dataset: %+v", res2.Wilayah)
	}
}

func TestETLSecurityPathBoundaries(t *testing.T) {
	tmpDir := t.TempDir()
	// Attempt path traversal outside AllowedBaseDir
	_, _, err := Build(SourceInput{
		KemendagriPath: filepath.Join(tmpDir, "..", "etc", "passwd"),
		AllowedBaseDir: tmpDir,
	})
	if err == nil {
		t.Fatalf("expected security error for path traversal outside AllowedBaseDir")
	}

	// Unsupported extension
	badFile := filepath.Join(tmpDir, "bad.exe")
	_ = os.WriteFile(badFile, []byte("evil"), 0600)
	_, _, err = Build(SourceInput{
		KemendagriPath: badFile,
		AllowedBaseDir: tmpDir,
	})
	if err == nil {
		t.Fatalf("expected error for disallowed file extension .exe")
	}
}
