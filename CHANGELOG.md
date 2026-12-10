# Changelog

All notable changes to **Lokabaku** will be documented in this file.

## [0.1.0-mvp] - 2026-12-10

### Added
- **Core Address Parser & Normalizer (`pkg/alamat`)**:
  - Zero-dependency, RE2-safe (anti-ReDoS) Indonesian address structural parser extracting `street`, `alley`, `house_number`, `block`, `kavling`, `floor`, `unit`, `rt`/`rw` (auto zero-padded), `complex`, `landmark`, `postal_code`, and explicit admin hints.
  - Indonesian regional abbreviation & slang expansion (`Jaksel`, `Tangsel`, `Sby`, `Bdg`, `Mlg`, `Jbr`, `Jogja`, `Solo`, `Jatim`, `Jabar`, etc.).
  - Two-stage inverted index (`byToken` + `triToVocab` + rare-first IDF candidate retrieval) with zero-allocation stack-based Damerau-Levenshtein fuzzy matching, hierarchical rollup, and postal code mismatch warnings.
  - Embedded curated MVP dataset (126 subdistricts across Indonesia's major logistics corridors) + pluggable `.csv`/`.json` loader.
- **CLI (`cmd/lokabaku`)**:
  - `parse`, `batch` (JSONL), `search`, `bench`, and `version` subcommands.
- **Unified Master Dataset ETL & Quality Gate (`pkg/etl`, `cmd/lokabaku-etl`)**:
  - Multi-source merger supporting Kemendagri (`.sql`/`.csv`), SIG BPS bridging (`.json`/`.csv`), Kode Pos (`.sql`/`.csv`), BIG GeoJSON/centroid coordinates, and curated alias overlay (`data/aliases_id.csv`).
  - SHA-256 provenance manifest generation with coverage metrics and data quality warnings.
  - `diff` & `verify` quality gate commands with Golden Address Regression Suite (`testdata/golden_addresses.json`) and CI-friendly exit codes (`0` pass, `2` gate failed).
- **Testing & CI**:
  - Unit, race-detector, security boundary, end-to-end ETL, and 83,000-subdistrict national scale tests.
  - GitHub Actions CI workflow (`.github/workflows/ci.yml`) and `Makefile`.
