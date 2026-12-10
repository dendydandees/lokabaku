# lokabaku

**Lokabaku** *(loka + baku)* — **Indonesian Address Normalizer & Administrative Wilayah Engine**

Library & CLI Go **zero-dependency, offline-first, dan sub-millisecond** (tanpa bergantung LLM mahal) untuk parsing, fuzzy matching, dan pembakuan alamat Indonesia tidak terstruktur menjadi JSON terstruktur + koordinat WGS84 + kode wilayah **Kemendagri / BPS** + **Kode Pos**.

---

## Masalah & Solusi
- **Masalah**: Alamat e-commerce dan logistik di Indonesia sangat tidak terstruktur (contoh: `"Jl. Gajah Mada Gg. 2 No 14B RT01/02 Kaliwates Jember"`, typo `"Kebyoran Baru"`, singkatan `"Jaksel"`/`"Sby"`/`"Jogja"`, patokan `"depan Alfamart"`). Pencocokan ke kode wilayah Kemendagri/BPS/Kode Pos sering gagal, sementara memakai LLM untuk jutaan transaksi terlalu mahal dan lambat.
- **Solusi**: Engine deterministik + two-stage fuzzy inverted index murni di RAM (**p50 ~0,13 ms pada 83.000 kelurahan/desa**) lengkap dengan pipeline ETL ter-versi (`lokabaku-etl`) dan Quality Gate otomatis untuk update data pemerintah.

---

## Fitur Utama
- **Zero-LLM & Zero External Dependencies**: 100% Go standard library, 100% offline, compile menjadi single binary dengan dataset kurasi tertanam (`go:embed`).
- **Indonesian Structural Address Parser**:
  - Ekstraksi `street` (`Jl.`, `Jln.`), `alley` (`Gg.`), `house_number` (`No.`, `III/18`), `block`, `kavling`, `floor`, `unit`, `rt`/`rw` (auto zero-pad `001`/`002`), `complex` (`Perum`, `Komp`, `Cluster`, `Apt`, `Tower`), `landmark` (`(...)`, `patokan ...`), `postal_code`, dan label eksplisit (`Kel.`, `Kec.`, `Kab.`, `Kota`, `Prov.`).
  - Ekspansi singkatan & slang lokal (`Jaksel`, `Jakpus`, `Tangsel`, `Sby`, `Bdg`, `Mlg`, `Jbr`, `Jogja`, `Solo`, `Jatim`, `Jabar`, `BSD`, `PIK`, `SCBD`, dll.).
- **Two-Stage Fuzzy Wilayah Matcher**:
  - Inverted index (`byPostal` + `byToken` + `triToVocab`) + stack-based Damerau-Levenshtein fuzzy similarity.
  - **Auto-rollup hierarki**: tidak menghalusinasi kelurahan jika input hanya menyebut nama kota/kabupaten.
  - **Validasi kode pos**: memberi warning `postal_code_mismatch` jika kode pos tidak cocok dengan wilayah tertulis.
- **Unified Master Dataset ETL & Quality Gate (`lokabaku-etl`)**:
  - Menggabungkan 4 sumber terpisah (**Kemendagri + SIG BPS Bridging + Kode Pos + BIG GeoJSON/Centroids + Alias Overlay**) menjadi 1 master dataset ter-versi + `manifest.json` (SHA-256 & metrik coverage).
  - Verifikasi diff antar-versi & **Golden Address Regression Suite** dengan exit code `0` (lolos) / `2` (gagal) siap CI/CD.

---

## Quick Start

### Build & Test
```bash
make build
make test
make verify
```

### 1. Parse Satu Alamat
```bash
./bin/lokabaku parse "Jl. Gajah Mada Gg. 2 No 14B RT01/02 Kaliwates Jember"
```
Contoh output:
```json
{
  "raw": "Jl. Gajah Mada Gg. 2 No 14B RT01/02 Kaliwates Jember",
  "normalized": "Jalan Gajah Mada Gang 2 No. 14B, RT 001/RW 002, Kel. Kaliwates, Kec. Kaliwates, Kabupaten Jember, Jawa Timur 68131",
  "components": {
    "street": "Jalan Gajah Mada",
    "alley": "Gang 2",
    "house_number": "14B",
    "rt": "001",
    "rw": "002",
    "postal_code": "68131"
  },
  "wilayah": {
    "matched_level": "subdistrict",
    "province": "Jawa Timur",
    "regency": "Kabupaten Jember",
    "district": "Kaliwates",
    "subdistrict": "Kaliwates",
    "postal_code": "68131",
    "kemendagri_code": "35.09.20.1001",
    "bps_code": "3509190006",
    "coordinates": { "lat": -8.1806, "lng": 113.6681 }
  },
  "confidence": {
    "overall": 0.99,
    "wilayah_match": 0.99,
    "parse_completeness": 1,
    "match_method": "exact_hierarchy"
  }
}
```

### 2. Batch Processing (JSONL Pipeline)
```bash
cat addresses.txt | ./bin/lokabaku batch
# atau dari file
./bin/lokabaku batch --input addresses.txt
```

### 3. Fuzzy Search Wilayah / Kode Pos
```bash
./bin/lokabaku search "kebyoran baru jaksel"
./bin/lokabaku search "68131"
```

### 4. Benchmark Lokal
```bash
./bin/lokabaku bench -n 10000
make test-scale
```

### 5. Pakai sebagai Go Library
```go
package main

import (
    "fmt"
    "github.com/dendydandees/lokabaku/pkg/alamat"
)

func main() {
    engine, err := alamat.NewDefaultEngine()
    if err != nil {
        panic(err)
    }
    res := engine.Parse("Jl. Gajah Mada Gg. 2 No 14B RT01/02 Kaliwates Jember", nil)
    fmt.Println(res.Normalized)
    fmt.Println(res.Wilayah.KemendagriCode, res.Wilayah.BPSCode, res.Wilayah.Coordinates)
}
```

---

## Unified Master Dataset Pipeline (`lokabaku-etl`)

Satukan sumber Kemendagri, SIG BPS Bridging, Kode Pos, BIG GeoJSON, dan Alias Overlay menjadi satu master CSV ter-versi:

```bash
./bin/lokabaku-etl build \
  --version 2025.1 \
  --kemendagri testdata/etl/kemendagri.sql \
  --bps testdata/etl/bps_bridging.json \
  --postal testdata/etl/kodepos.sql \
  --coords testdata/etl/big_centroids.geojson \
  --aliases data/aliases_id.csv \
  --out dist
```

### Diff, Quality Gate & Golden Regression Suite
Sebelum merilis update data baru (mis. Kepmendagri / SIG BPS terbaru), validasi otomatis dengan:
```bash
# Bandingkan versi lama vs baru + jalankan golden suite (exit 0 = lolos, exit 2 = gagal)
./bin/lokabaku-etl diff \
  --old dist/wilayah-2025.1.csv \
  --new dist/wilayah-2026.1.csv \
  --golden testdata/golden_addresses.json

# Verifikasi standalone terhadap golden suite
./bin/lokabaku-etl verify \
  --data pkg/alamat/data/wilayah_mvp.json \
  --golden testdata/golden_addresses.json
```

Quality Gate otomatis memblokir rilis jika:
- Penghapusan kode Kemendagri melebihi `2%` (`--max-removal-pct`).
- Coverage BPS, Kode Pos, atau Koordinat turun lebih dari `1%`.
- Pass rate pada [testdata/golden_addresses.json](testdata/golden_addresses.json) di bawah `100%`.

---

## Performa Terukur

| Skala Dataset | Waktu Indexing | Parse + Fuzzy Match (p50) | Parse + Fuzzy Match (p95) |
|---|---:|---:|---:|
| Embedded MVP (126 wilayah) | < 2 ms | ~110 µs (0,11 ms) | ~820 µs |
| Full National Scale (83.000 kelurahan/desa) | ~385 ms | **135 µs (0,13 ms)** | **408 µs (0,40 ms)** |

Detail arsitektur lengkap ada di [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

---

## Roadmap
- [ ] Tabel `code_redirects` untuk menangani pemekaran wilayah (kode lama → kode baru)
- [ ] HTTP REST API server opsional (rate-limited + OpenAPI spec)
- [ ] WebAssembly (WASM) / Node.js / Python bindings
- [ ] Scheduled GitHub Action sync untuk update berkala Kepmendagri & SIG BPS
