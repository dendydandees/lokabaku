package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dendydandees/lokabaku/pkg/alamat"
)

const version = "0.1.0-mvp"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	subcmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch subcmd {
	case "parse":
		err = cmdParse(args)
	case "batch":
		err = cmdBatch(args)
	case "search":
		err = cmdSearch(args)
	case "bench":
		err = cmdBench(args)
	case "version", "-v", "--version":
		err = cmdVersion(args)
	case "help", "-h", "--help":
		printUsage()
		return
	default:
		// Convenience: allow passing an address directly as `lokabaku "Jl. ..."`
		if !strings.HasPrefix(subcmd, "-") {
			err = cmdParse(os.Args[1:])
		} else {
			printUsage()
			os.Exit(1)
		}
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func loadEngine(dataPath string) (*alamat.Engine, error) {
	if dataPath != "" {
		return alamat.NewEngineFromFile(dataPath, "")
	}
	return alamat.NewDefaultEngine()
}

func cmdParse(args []string) error {
	fs := flag.NewFlagSet("parse", flag.ContinueOnError)
	dataPath := fs.String("data", "", "Path to custom Kemendagri/BPS .json or .csv dataset")
	compact := fs.Bool("compact", false, "Output compact single-line JSON")
	topK := fs.Int("candidates", 3, "Maximum number of wilayah candidates to return")
	hints := fs.Bool("hints", false, "Include raw extracted admin_hints in JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}

	input := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if input == "" {
		return errors.New("please provide an Indonesian address string to parse")
	}

	engine, err := loadEngine(*dataPath)
	if err != nil {
		return err
	}

	res := engine.Parse(input, &alamat.ParseOptions{
		TopCandidates: *topK,
		IncludeHints:  *hints,
	})

	return writeJSON(os.Stdout, res, !*compact)
}

func cmdBatch(args []string) error {
	fs := flag.NewFlagSet("batch", flag.ContinueOnError)
	dataPath := fs.String("data", "", "Path to custom Kemendagri/BPS .json or .csv dataset")
	inputPath := fs.String("input", "", "Path to newline-delimited address file (defaults to stdin)")
	topK := fs.Int("candidates", 1, "Maximum number of wilayah candidates per line")
	if err := fs.Parse(args); err != nil {
		return err
	}

	engine, err := loadEngine(*dataPath)
	if err != nil {
		return err
	}

	var reader io.Reader = os.Stdin
	if *inputPath != "" {
		if strings.ContainsRune(*inputPath, '\x00') {
			return errors.New("invalid input file path")
		}
		cleaned := filepath.Clean(*inputPath)
		info, err := os.Stat(cleaned)
		if err != nil {
			return fmt.Errorf("stat input file: %w", err)
		}
		if info.IsDir() {
			return errors.New("input path is a directory")
		}
		f, err := os.Open(cleaned)
		if err != nil {
			return fmt.Errorf("open input file: %w", err)
		}
		defer f.Close()
		reader = f
	}

	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), alamat.MaxAddressLength*2)
	enc := json.NewEncoder(os.Stdout)
	opts := &alamat.ParseOptions{TopCandidates: *topK}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		res := engine.Parse(line, opts)
		if err := enc.Encode(res); err != nil {
			return fmt.Errorf("encode result: %w", err)
		}
	}
	return scanner.Err()
}

func cmdSearch(args []string) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	dataPath := fs.String("data", "", "Path to custom Kemendagri/BPS .json or .csv dataset")
	limit := fs.Int("limit", 5, "Maximum search results")
	compact := fs.Bool("compact", false, "Output compact JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if query == "" {
		return errors.New("please provide a wilayah query or postal code")
	}

	engine, err := loadEngine(*dataPath)
	if err != nil {
		return err
	}

	results := engine.SearchWilayah(query, *limit)
	return writeJSON(os.Stdout, results, !*compact)
}

func cmdBench(args []string) error {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	dataPath := fs.String("data", "", "Path to custom Kemendagri/BPS .json or .csv dataset")
	iterations := fs.Int("n", 10000, "Number of address parses to run")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *iterations <= 0 || *iterations > 1_000_000 {
		return errors.New("iterations (-n) must be between 1 and 1000000")
	}

	engine, err := loadEngine(*dataPath)
	if err != nil {
		return err
	}

	samples := []string{
		"Jl. Gajah Mada Gg. 2 No 14B RT01/02 Kaliwates Jember",
		"Perum Griya Shanta Blok H-12 RT 04 RW 07 Mojolangu Lowokwaru Malang 65142",
		"Jln. Sudirmn Kav 52-53 Senayan Kebyoran Baru Jaksel (dekat MRT Istora)",
		"Apt. Kalibata City Tower Damar Lt. 12 Unit 12AB Pancoran Jaksel",
		"Jl Malioboro no. 10 Suryatmajan Danurejan Jogja",
		"Jl. Darmo Permai Selatan III/18 Pradahkalikendal Dukuhpakis Sby 60226",
		"Komp. BSD City Cluster The Zora Blok C2 No. 5 Serpong Tangsel",
		"Jl. Braga No. 99 Kel. Braga Kec. Sumur Bandung Kota Bandung 40111",
		"Jl. Raya Canggu No. 88 Kuta Utara Badung Bali patokan depan Alfamart",
		"Jl. Diponegoro No 25 Kel. Airlangga Kec. Gubeng Surabaya",
	}

	opts := &alamat.ParseOptions{TopCandidates: 3}
	latencies := make([]int64, *iterations)

	totalStart := time.Now()
	for i := 0; i < *iterations; i++ {
		t0 := time.Now()
		_ = engine.Parse(samples[i%len(samples)], opts)
		latencies[i] = time.Since(t0).Nanoseconds()
	}
	elapsed := time.Since(totalStart)

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p50 := float64(latencies[len(latencies)*50/100]) / 1000.0
	p95 := float64(latencies[len(latencies)*95/100]) / 1000.0
	p99 := float64(latencies[len(latencies)*99/100]) / 1000.0
	throughput := float64(*iterations) / elapsed.Seconds()

	report := map[string]any{
		"records_indexed":    engine.RecordCount(),
		"iterations":         *iterations,
		"total_duration_ms":  fmt.Sprintf("%.2f", float64(elapsed.Microseconds())/1000.0),
		"throughput_per_sec": int(throughput),
		"latency_p50_us":     fmt.Sprintf("%.1f", p50),
		"latency_p95_us":     fmt.Sprintf("%.1f", p95),
		"latency_p99_us":     fmt.Sprintf("%.1f", p99),
	}
	return writeJSON(os.Stdout, report, true)
}

func cmdVersion(args []string) error {
	engine, err := alamat.NewDefaultEngine()
	if err != nil {
		return err
	}
	fmt.Printf("lokabaku %s (embedded wilayah records: %d)\n", version, engine.RecordCount())
	return nil
}

func writeJSON(w io.Writer, v any, pretty bool) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(v)
}

func printUsage() {
	fmt.Println(`lokabaku - Indonesian Address Normalizer & Administrative Wilayah Engine

Usage:
  lokabaku parse [flags] "<address>"    Parse & normalize a single Indonesian address to JSON
  lokabaku batch [flags]                Stream newline-delimited addresses (stdin or --input) -> JSONL
  lokabaku search [flags] "<query>"     Fuzzy search Kemendagri/BPS wilayah or postal code
  lokabaku bench [flags]                Run local throughput & latency benchmark
  lokabaku version                      Show version and embedded dataset info

Examples:
  lokabaku parse "Jl. Gajah Mada Gg. 2 No 14B RT01/02 Kaliwates Jember"
  lokabaku parse --hints "Perum Griya Shanta Blok H-12 RT 04 RW 07 Mojolangu Lowokwaru Malang"
  lokabaku search "kebyoran baru jaksel"
  echo "Jl. Malioboro No 10 Suryatmajan Danurejan Jogja" | lokabaku batch
  lokabaku bench -n 10000`)
}
