package alamat

import (
	"fmt"
	"sort"
	"testing"
	"time"
)

// generateSyntheticNational83K builds an 83,000-subdistrict dataset combining our real curated records
// plus realistic Indonesian village/district/regency names (with typical Indonesian syllable overlaps
// like Sukamaju, Karanganyar, Tanjung, Sumberrejo, Kalibaru) to stress-test full national scale!
func generateSyntheticNational83K() []WilayahRecord {
	realRecs, _ := LoadEmbeddedDataset()
	total := 83000
	recs := make([]WilayahRecord, 0, total)
	recs = append(recs, realRecs...)

	prefixes := []string{"Suka", "Karang", "Sumber", "Tanjung", "Batu", "Pulo", "Cika", "Wono", "Sido", "Banyu", "Kali", "Gunung", "Padang", "Pasir", "Rawa", "Kerta", "Marga", "Mekar", "Jaya", "Purwo"}
	suffixes := []string{"maju", "anyar", "rejo", "sari", "baru", "jaya", "mulya", "makmur", "indah", "harjo", "kerta", "wangi", "agung", "luhur", "damai", "asih", "tama", "bakti", "karya", "sentosa"}
	provinces := []string{"Aceh", "Sumatera Utara", "Sumatera Barat", "Riau", "Jambi", "Sumatera Selatan", "Bengkulu", "Lampung", "Jawa Barat", "Jawa Tengah", "Jawa Timur", "Banten", "Bali", "Kalimantan Barat", "Kalimantan Timur", "Sulawesi Selatan", "Sulawesi Utara", "Maluku", "Papua"}

	needed := total - len(recs)
	for i := 0; i < needed; i++ {
		pIdx := i % len(provinces)
		regIdx := (i / 170) % 99
		distIdx := (i / 12) % 99
		subIdx := (i % 12) + 1

		pref := prefixes[i%len(prefixes)]
		suff := suffixes[(i/len(prefixes))%len(suffixes)]
		subName := fmt.Sprintf("%s%s %d", pref, suff, (i/400)%50+1)
		distName := fmt.Sprintf("%s%s", prefixes[(i/12)%len(prefixes)], suffixes[(i/240)%len(suffixes)])
		regName := fmt.Sprintf("Kabupaten Wilayah%02d", regIdx+1)

		kemCode := fmt.Sprintf("%02d.%02d.%02d.%04d", pIdx+11, regIdx+1, distIdx+1, 2000+subIdx)
		bpsCode := fmt.Sprintf("%02d%02d%03d%03d", pIdx+11, regIdx+1, distIdx+1, subIdx)
		postal := fmt.Sprintf("%05d", 10100+(i%88000))

		recs = append(recs, WilayahRecord{
			KemendagriCode: kemCode,
			BPSCode:        bpsCode,
			Level:          "subdistrict",
			Province:       provinces[pIdx],
			Regency:        regName,
			District:       distName,
			Subdistrict:    subName,
			PostalCode:     postal,
			Coordinates:    Coordinates{Lat: -6.5 + float64(i%100)*0.01, Lng: 106.5 + float64(i%200)*0.01},
		})
	}
	return recs
}

func TestScale83K_NationalIndonesianDataset(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 83K scale test in -short mode")
	}

	t0 := time.Now()
	recs := generateSyntheticNational83K()
	eng := NewEngine(recs)
	indexDur := time.Since(t0)

	t.Logf("Indexed %d records in %v", eng.RecordCount(), indexDur)

	queries := []struct {
		raw            string
		wantKemendagri string
	}{
		{"Jl. Gajah Mada Gg. 2 No 14B RT01/02 Kaliwates Jember", "35.09.20.1001"},
		{"Perum Griya Shanta Blok H-12 RT 04 RW 07 Mojolangu Lowokwaru Malang 65142", "35.73.05.1004"},
		{"Jln. Sudirmn Kav 52-53 Senayan Kebyoran Baru Jaksel (dekat MRT Istora)", "31.74.07.1003"},
		{"Jl Malioboro no. 10 Suryatmajan Danurejan Jogja", "34.71.04.1001"},
		{"Jl. Darmo Permai Selatan III/18 Pradahkalikendal Dukuhpakis Sby 60226", "35.78.21.1003"},
		{"Jl Hayam Wuruk No 7 Kalwates Jbr", "35.09.20.1001"},
	}

	const runs = 300
	latencies := make([]int64, 0, runs)
	for i := 0; i < runs; i++ {
		q := queries[i%len(queries)]
		s := time.Now()
		res := eng.Parse(q.raw, nil)
		latencies = append(latencies, time.Since(s).Microseconds())

		if res.Wilayah == nil || res.Wilayah.KemendagriCode != q.wantKemendagri {
			t.Fatalf("83K scale mismatch for %q: got %+v, want %q", q.raw, res.Wilayah, q.wantKemendagri)
		}
	}

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p50 := latencies[len(latencies)*50/100]
	p95 := latencies[len(latencies)*95/100]
	t.Logf("83K Scale Parse Latency (%d runs): p50=%dµs, p95=%dµs", runs, p50, p95)
}
