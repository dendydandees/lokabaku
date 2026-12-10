# Architecture — Lokabaku

Lokabaku dirancang sebagai **zero-dependency, offline-first, sub-millisecond** Indonesian Address Normalizer & Administrative Wilayah Engine yang bisa dipakai sebagai Go library maupun standalone CLI.

## 1. Address Normalization Pipeline

```mermaid
flowchart LR
    A["Raw Address String"] --> B["Sanitize & Structural Parser\n(RE2 Linear-Time + Boundary Scanner)"]
    B --> C["Micro Components\nJalan, Gg, No, Blok, RT/RW, Patokan, Kodepos"]
    B --> D["Residual & Admin Hints"]
    D --> E["Normalize & Slang Expansion\n(Jaksel, Tangsel, Sby, Jbr, Jogja)"]
    E --> F["Two-Stage Inverted Index\nbyPostal + byToken + triToVocab"]
    F --> G["Hierarchical Fuzzy Scorer\nDamerau-Levenshtein + Rollup + Postal Check"]
    C --> H["Canonical Formatter & JSON Output\nStructured Fields + Kemendagri/BPS + WGS84"]
    G --> H
```

## 2. Two-Stage Inverted Index (83,000+ Kelurahan Scale)

Di skala nasional penuh (~83.000 kelurahan/desa Kemendagri), token umum seperti `"jawa"`, `"barat"`, `"timur"`, atau trigram umum seperti `"kal"` / `"tan"` muncul di puluhan ribu baris. Lokabaku menghindari scan besar lewat dua mekanisme:

1. **Trigram-to-Vocabulary (`triToVocab`)**: Trigram hanya mengindeks **kata unik dalam kosakata tempat** (~25 ribu kata), bukan seluruh record ID. Saat ada typo seperti `"kebyoran"` atau `"kalwates"`, tahap 1 mencari top-3 kata kosakata terdekat (`"kebayoran"`, `"kaliwates"`), lalu tahap 2 langsung mengambil posting list `byToken` yang sangat kecil.
2. **Rare-First IDF Candidate Generation**: Token dengan posting list kecil (`<= 1.500` baris, misalnya nama kelurahan/kecamatan/kota) diprioritaskan. Token generik (`> 1.500` baris, seperti nama provinsi/arah mata angin) tidak memicu scan kandidat ketika token spesifik sudah ditemukan, namun tetap ikut dihitung pada scoring hierarki akhir.

Hasil benchmark lokal pada 83.000 baris sintetis realistis:
- **Indexing time**: ~385 ms
- **Parse + Fuzzy Match latency**: **p50 = 135 µs (0,13 ms)**, **p95 = 408 µs (0,40 ms)**

## 3. Unified Master Dataset ETL (`lokabaku-etl`)

Data wilayah resmi Indonesia terpecah di 4 lembaga:
1. **Kemendagri (Kepmendagri)** — backbone kode administratif (`PP.KK.CC.DDDD`)
2. **SIG BPS (`sig.bps.go.id`)** — kode statistik + tabel *bridging* (mencegah jebakan kode berbeda seperti `3171` Kemendagri = Jakarta Pusat vs `3171` BPS = Jakarta Selatan)
3. **PT Pos / Kode Pos** — kode pos 5 digit (`10000`–`99999`)
4. **BIG (Ina-Geoportal)** — GeoJSON batas wilayah (dihitung centroid `Point`/`Polygon`/`MultiPolygon` + validasi bounding box Indonesia + fallback ke centroid kecamatan/kabupaten)

```mermaid
flowchart TD
    S1["Kemendagri (.sql / .csv)"] --> M["lokabaku-etl build"]
    S2["SIG BPS Bridging (.json / .csv)"] --> M
    S3["Kode Pos (.sql / .csv)"] --> M
    S4["BIG GeoJSON / Centroids"] --> M
    S5["Curated Aliases (data/aliases_id.csv)"] --> M
    M --> O1["dist/wilayah-VERSION.csv"]
    M --> O2["dist/wilayah-VERSION.manifest.json\n(SHA-256 + Coverage Audit)"]
    O1 --> G["lokabaku-etl diff / verify\n(Quality Gate + Golden Suite)"]
    G -->|Exit 0| P["Ready for Production\nlokabaku --data wilayah-VERSION.csv"]
    G -->|Exit 2| B["Blocked in CI/CD"]
```

## 4. Security & Reliability Guarantees
- **ReDoS-Free Parsing**: Menggunakan Go `regexp` (RE2, linear-time `O(n)`) + linear boundary scanner.
- **Input Limits**: Batas panjang alamat (`MaxAddressLength = 2048` byte) & sanitasi control characters.
- **Safe File I/O**: Validasi path (menolak NUL byte), allow-list ekstensi (`.json`, `.csv`, `.sql`, `.geojson`), batas ukuran file (50 MB dataset runtime / 256 MB file sumber ETL), serta verifikasi batas direktori `allowedBaseDir` untuk mencegah path traversal.
- **Zero External Dependencies**: Seluruh engine & ETL hanya menggunakan Go standard library.
