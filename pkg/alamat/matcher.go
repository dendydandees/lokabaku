package alamat

import (
	"math"
	"sort"
	"strings"
)

// indexedRecord pre-computes normalized names for zero-allocation-heavy matching.
type indexedRecord struct {
	rec         WilayahRecord
	normProv    string
	normReg     string
	normDist    string
	normSub     string
	normAliases []string
}

// wilayahIndex is an in-memory two-stage inverted index designed for sub-millisecond
// lookup even at full Indonesian national scale (~83,000+ kelurahan/desa).
// Stage 1: Exact token -> record IDs (`byToken`) + postal code -> record IDs (`byPostal`).
// Stage 2: Trigram -> unique vocabulary words (`triToVocab`), so fuzzy typo lookups
// resolve to the closest known place tokens in O(vocab) without scanning huge posting lists.
type wilayahIndex struct {
	records    []indexedRecord
	byPostal   map[string][]int
	byToken    map[string][]int
	triToVocab map[string][]string
}

func newWilayahIndex(records []WilayahRecord) *wilayahIndex {
	idx := &wilayahIndex{
		records:    make([]indexedRecord, len(records)),
		byPostal:   make(map[string][]int, len(records)),
		byToken:    make(map[string][]int, minInt(len(records)*4, 65536)),
		triToVocab: make(map[string][]string, 16384),
	}

	addToken := func(tok string, recID int) {
		if len(tok) < 2 {
			return
		}
		list, exists := idx.byToken[tok]
		if !exists {
			// Register unique vocabulary word in trigram index once (not per record!)
			if len(tok) >= 4 {
				for _, tri := range CharTrigrams(tok) {
					idx.triToVocab[tri] = append(idx.triToVocab[tri], tok)
				}
			}
			idx.byToken[tok] = []int{recID}
			return
		}
		if list[len(list)-1] != recID {
			idx.byToken[tok] = append(list, recID)
		}
	}

	for i, r := range records {
		ir := indexedRecord{
			rec:      r,
			normProv: NormalizeForMatch(r.Province),
			normReg:  NormalizeForMatch(r.Regency),
			normDist: NormalizeForMatch(r.District),
			normSub:  NormalizeForMatch(r.Subdistrict),
		}
		for _, a := range r.Aliases {
			na := NormalizeForMatch(a)
			if na != "" {
				ir.normAliases = append(ir.normAliases, na)
			}
		}
		idx.records[i] = ir

		if r.PostalCode != "" {
			idx.byPostal[r.PostalCode] = append(idx.byPostal[r.PostalCode], i)
		}

		// Index tokens from all administrative levels and aliases
		allNames := []string{ir.normProv, ir.normReg, ir.normDist, ir.normSub}
		allNames = append(allNames, ir.normAliases...)
		for _, name := range allNames {
			for _, tok := range strings.Fields(name) {
				addToken(tok, i)
			}
			// Also index spaceless form for multi-word names like "buahbatu", "tegalbesar"
			if strings.Contains(name, " ") {
				addToken(strings.ReplaceAll(name, " ", ""), i)
			}
		}
	}

	return idx
}

type matchOutcome struct {
	Best       *MatchedWilayah
	Candidates []WilayahCandidate
	Score      float64
	Method     string
	Warnings   []string
	MatchedTok map[string]bool
}

func (idx *wilayahIndex) match(parsed parsedRaw, topK int) matchOutcome {
	if topK <= 0 {
		topK = 3
	}

	// Build query text sources: residual + hints + complex (for aliases like BSD City / Kalibata City)
	var queryParts []string
	if parsed.Residual != "" {
		queryParts = append(queryParts, parsed.Residual)
	}
	if parsed.Hints.Subdistrict != "" {
		queryParts = append(queryParts, parsed.Hints.Subdistrict)
	}
	if parsed.Hints.District != "" {
		queryParts = append(queryParts, parsed.Hints.District)
	}
	if parsed.Hints.Regency != "" {
		queryParts = append(queryParts, parsed.Hints.Regency)
	}
	if parsed.Hints.Province != "" {
		queryParts = append(queryParts, parsed.Hints.Province)
	}
	if parsed.Components.Complex != "" {
		queryParts = append(queryParts, parsed.Components.Complex)
	}
	// If residual + hints are very short, also inspect street tail tokens (handles comma-less "Jl. Gajah Mada Kaliwates Jember")
	if len(strings.Fields(parsed.Residual)) < 2 && parsed.StreetSpan != "" {
		queryParts = append(queryParts, parsed.StreetSpan)
	}

	rawQuery := strings.Join(queryParts, " ")
	normQuery := NormalizeForMatch(rawQuery)
	expandedQuery := ExpandAliases(normQuery)

	queryTokens := uniqueStrings(append(TokenizeClean(normQuery), TokenizeClean(expandedQuery)...))
	queryPhrases := buildNGrams(strings.Fields(expandedQuery), 3)
	// Also include unexpanded phrases so aliases like "bsd city" or "jaksel" match directly
	queryPhrases = uniqueStrings(append(queryPhrases, buildNGrams(strings.Fields(normQuery), 3)...))
	queryPhraseSet := make(map[string]struct{}, len(queryPhrases))
	for _, p := range queryPhrases {
		queryPhraseSet[p] = struct{}{}
	}

	// 1. Candidate generation via two-stage inverted index:
	//    - Exact postal code lookup
	//    - Exact token lookup (rare/specific tokens weighted higher; huge generic tokens skipped when specific ones exist)
	//    - Fuzzy typo expansion via trigram -> unique vocabulary words -> exact posting lists
	candHits := make(map[int]int, 64)
	if parsed.Components.PostalCode != "" {
		for _, id := range idx.byPostal[parsed.Components.PostalCode] {
			candHits[id] += 20
		}
	}

	type tokPostings struct {
		ids    []int
		weight int
	}
	var specificPostings []tokPostings
	var broadPostings []tokPostings
	const broadCutoff = 1500

	for _, tok := range queryTokens {
		if len(tok) < 2 {
			continue
		}
		if ids, ok := idx.byToken[tok]; ok {
			if len(ids) <= broadCutoff {
				// IDF-style weight: rarer tokens (subdistrict/district) get higher retrieval priority
				w := 10
				if len(ids) <= 50 {
					w = 15
				} else if len(ids) <= 250 {
					w = 12
				}
				specificPostings = append(specificPostings, tokPostings{ids: ids, weight: w})
			} else {
				broadPostings = append(broadPostings, tokPostings{ids: ids, weight: 2})
			}
		} else if len(tok) >= 4 {
			// Stage-2 fuzzy lookup: resolve typo token -> closest vocabulary words via triToVocab
			for _, matchedVocab := range idx.fuzzyLookupVocab(tok, 3) {
				ids := idx.byToken[matchedVocab]
				if len(ids) <= broadCutoff {
					specificPostings = append(specificPostings, tokPostings{ids: ids, weight: 9})
				} else {
					broadPostings = append(broadPostings, tokPostings{ids: ids, weight: 2})
				}
			}
		}
	}

	// Sort specific postings rarest-first so we accumulate crisp candidate intersections fast
	sort.Slice(specificPostings, func(i, j int) bool {
		return len(specificPostings[i].ids) < len(specificPostings[j].ids)
	})
	for _, tp := range specificPostings {
		for _, id := range tp.ids {
			candHits[id] += tp.weight
		}
	}
	// Only scan broad postings (like "jawa", "timur", "selatan") if no specific token/postal matched
	if len(candHits) == 0 {
		for _, tp := range broadPostings {
			limit := minInt(len(tp.ids), 200)
			for _, id := range tp.ids[:limit] {
				candHits[id] += tp.weight
			}
		}
	}

	if len(candHits) == 0 {
		return matchOutcome{Method: "unmatched"}
	}

	// Keep top 120 candidates by index hits for detailed hierarchical scoring (keeps latency sub-ms even at 83k rows)
	type idHit struct {
		id  int
		hit int
	}
	hitList := make([]idHit, 0, len(candHits))
	for id, h := range candHits {
		hitList = append(hitList, idHit{id: id, hit: h})
	}
	sort.Slice(hitList, func(i, j int) bool {
		if hitList[i].hit != hitList[j].hit {
			return hitList[i].hit > hitList[j].hit
		}
		return hitList[i].id < hitList[j].id
	})
	if len(hitList) > 40 {
		hitList = hitList[:40]
	}

	// Build secondary phrases from StreetSpan (e.g. "Jl. Raya Canggu" -> helps disambiguate subdistrict "Canggu"
	// within matched district "Kuta Utara" without overriding explicit residual regions).
	var streetPhrases []string
	var streetPhraseSet map[string]struct{}
	if parsed.StreetSpan != "" {
		normStreet := ExpandAliases(NormalizeForMatch(parsed.StreetSpan))
		streetPhrases = buildNGrams(strings.Fields(normStreet), 2)
		streetPhraseSet = make(map[string]struct{}, len(streetPhrases))
		for _, p := range streetPhrases {
			streetPhraseSet[p] = struct{}{}
		}
	}

	// Pre-normalize explicit hints
	hintSub := ExpandAliases(NormalizeForMatch(parsed.Hints.Subdistrict))
	hintDist := ExpandAliases(NormalizeForMatch(parsed.Hints.District))
	hintReg := ExpandAliases(NormalizeForMatch(parsed.Hints.Regency))
	hintProv := ExpandAliases(NormalizeForMatch(parsed.Hints.Province))

	type scoredRec struct {
		ir            indexedRecord
		score         float64
		subSim        float64
		distSim       float64
		regSim        float64
		provSim       float64
		aliasSim      float64
		subAliasMatch bool
		postalExact   bool
		matchedBy     []string
		usedTokens    []string
	}

	scored := make([]scoredRec, 0, len(hitList))
	for _, h := range hitList {
		ir := idx.records[h.id]
		var sr scoredRec
		sr.ir = ir

		// Compute best phrase similarity for each administrative level
		var subTok, distTok, regTok, provTok, aliasTok string
		sr.subSim, subTok = bestPhraseMatch(ir.normSub, queryPhrases, queryPhraseSet)
		sr.distSim, distTok = bestPhraseMatch(ir.normDist, queryPhrases, queryPhraseSet)
		sr.regSim, regTok = bestPhraseMatch(ir.normReg, queryPhrases, queryPhraseSet)
		sr.provSim, provTok = bestPhraseMatch(ir.normProv, queryPhrases, queryPhraseSet)

		// Street-name subdistrict disambiguation (e.g. "Jl. Raya Canggu, Kuta Utara, Badung")
		if sr.subSim < 0.80 && len(streetPhrases) > 0 && (sr.distSim >= 0.80 || sr.regSim >= 0.80) {
			if stSim, stTok := bestPhraseMatch(ir.normSub, streetPhrases, streetPhraseSet); stSim >= 0.92 {
				sr.subSim = stSim * 0.95
				subTok = stTok
			}
		}

		subAliasMatch := false
		for _, al := range ir.normAliases {
			sim, tok := bestPhraseMatch(al, queryPhrases, queryPhraseSet)
			if sim > sr.aliasSim {
				sr.aliasSim = sim
				aliasTok = tok
			}
			// Track whether matched alias is a specific locality alias (like "scbd", "bsd city", "kalibata city")
			// rather than a city/province-level abbreviation (like "jaksel", "sby", "jatim").
			if sim >= 0.92 && !isBroadRegionAlias(al) {
				subAliasMatch = true
			}
		}
		sr.subAliasMatch = subAliasMatch

		// Require strong threshold to count as a match
		const thresh = 0.80
		total := 0.0
		levelsMatched := 0

		// Prevent single-word self-named subdistrict+district double-counting when the word is
		// only a prefix of a multi-word district present in the query (e.g., "Kuta" vs "Kuta Utara").
		subWordCount := len(strings.Fields(ir.normSub))
		distWordCount := len(strings.Fields(ir.normDist))
		regWordCount := len(strings.Fields(ir.normReg))

		if sr.subSim >= thresh {
			total += sr.subSim * 0.38
			if subWordCount > 1 {
				total += 0.06 * float64(subWordCount-1)
			}
			levelsMatched++
			sr.matchedBy = append(sr.matchedBy, "subdistrict:"+ir.rec.Subdistrict)
			sr.usedTokens = append(sr.usedTokens, strings.Fields(subTok)...)
		}
		if sr.distSim >= thresh {
			total += sr.distSim * 0.32
			if distWordCount > 1 {
				total += 0.08 * float64(distWordCount-1)
			}
			levelsMatched++
			sr.matchedBy = append(sr.matchedBy, "district:"+ir.rec.District)
			sr.usedTokens = append(sr.usedTokens, strings.Fields(distTok)...)
		}
		if sr.regSim >= thresh {
			total += sr.regSim * 0.22
			if regWordCount > 1 {
				total += 0.04 * float64(regWordCount-1)
			}
			levelsMatched++
			sr.matchedBy = append(sr.matchedBy, "regency:"+ir.rec.Regency)
			sr.usedTokens = append(sr.usedTokens, strings.Fields(regTok)...)
		}
		if sr.provSim >= thresh {
			total += sr.provSim * 0.08
			levelsMatched++
			sr.matchedBy = append(sr.matchedBy, "province:"+ir.rec.Province)
			sr.usedTokens = append(sr.usedTokens, strings.Fields(provTok)...)
		}
		if sr.aliasSim >= 0.90 {
			total += sr.aliasSim * 0.16
			sr.matchedBy = append(sr.matchedBy, "alias:"+aliasTok)
			sr.usedTokens = append(sr.usedTokens, strings.Fields(aliasTok)...)
		}

		// Slight penalty when a 1-word subdistrict == 1-word district is matched via the exact
		// same single token, so a distinct 2-level match (e.g. Canggu + Kuta Utara) wins cleanly.
		if sr.subSim >= thresh && sr.distSim >= thresh && ir.normSub == ir.normDist && subTok == distTok {
			total -= 0.10
		}

		// Postal code cross-validation
		if parsed.Components.PostalCode != "" && ir.rec.PostalCode != "" {
			if parsed.Components.PostalCode == ir.rec.PostalCode {
				sr.postalExact = true
				total += 0.25
				sr.matchedBy = append(sr.matchedBy, "postal_code:"+ir.rec.PostalCode)
			} else if levelsMatched >= 2 {
				// Mild penalty if postal code disagrees with text hierarchy
				total -= 0.03
			}
		}

		// Multi-level hierarchy agreement bonus (prevents single-word coincidence beating full hierarchy)
		if levelsMatched >= 2 {
			total += 0.12 * float64(levelsMatched-1)
		}

		// Explicit hint validation (e.g. "Kec. Lowokwaru", "Kel. Mojolangu")
		if hintSub != "" {
			if Similarity(hintSub, ir.normSub) >= 0.80 {
				total += 0.20
			} else {
				total -= 0.15
			}
		}
		if hintDist != "" {
			if Similarity(hintDist, ir.normDist) >= 0.80 {
				total += 0.18
			} else {
				total -= 0.12
			}
		}
		if hintReg != "" {
			if Similarity(hintReg, ir.normReg) >= 0.80 {
				total += 0.15
			} else {
				total -= 0.12
			}
		}
		if hintProv != "" {
			if Similarity(hintProv, ir.normProv) >= 0.80 {
				total += 0.10
			} else {
				total -= 0.10
			}
		}

		if total > 0.18 {
			sr.score = total
			scored = append(scored, sr)
		}
	}

	if len(scored) == 0 {
		return matchOutcome{Method: "unmatched"}
	}

	sort.Slice(scored, func(i, j int) bool {
		if math.Abs(scored[i].score-scored[j].score) > 1e-6 {
			return scored[i].score > scored[j].score
		}
		// Tie-breaker: prefer postal exact, then more matched signals, then Kemendagri code order
		if scored[i].postalExact != scored[j].postalExact {
			return scored[i].postalExact
		}
		if len(scored[i].matchedBy) != len(scored[j].matchedBy) {
			return len(scored[i].matchedBy) > len(scored[j].matchedBy)
		}
		return scored[i].ir.rec.KemendagriCode < scored[j].ir.rec.KemendagriCode
	})

	best := scored[0]
	matchedWilayah, method := buildMatchedWilayah(best.ir.rec, best.subSim, best.distSim, best.regSim, best.provSim, best.subAliasMatch, best.postalExact)

	// Normalize confidence score into [0, 1]
	conf := normalizeConfidence(best.score, best.subSim, best.distSim, best.regSim, best.postalExact, matchedWilayah.MatchedLevel)

	var warnings []string
	if parsed.Components.PostalCode != "" && matchedWilayah.PostalCode != "" && parsed.Components.PostalCode != matchedWilayah.PostalCode {
		warnings = append(warnings, "postal_code_mismatch: input "+parsed.Components.PostalCode+" differs from matched wilayah "+matchedWilayah.PostalCode)
	}
	if len(scored) > 1 && matchedWilayah.MatchedLevel == "subdistrict" && math.Abs(scored[0].score-scored[1].score) < 0.04 {
		warnings = append(warnings, "ambiguous_wilayah: multiple close candidates found, inspect candidates list")
	}

	// Build top-K unique candidates
	var candidates []WilayahCandidate
	seenCodes := make(map[string]bool)
	for _, s := range scored {
		mw, m := buildMatchedWilayah(s.ir.rec, s.subSim, s.distSim, s.regSim, s.provSim, s.subAliasMatch, s.postalExact)
		if seenCodes[mw.KemendagriCode] {
			continue
		}
		seenCodes[mw.KemendagriCode] = true
		candidates = append(candidates, WilayahCandidate{
			Wilayah:     mw,
			Score:       round2(normalizeConfidence(s.score, s.subSim, s.distSim, s.regSim, s.postalExact, mw.MatchedLevel)),
			MatchMethod: m,
			MatchedBy:   s.matchedBy,
		})
		if len(candidates) >= topK {
			break
		}
	}

	usedTokMap := make(map[string]bool, len(best.usedTokens))
	for _, t := range best.usedTokens {
		usedTokMap[t] = true
	}

	return matchOutcome{
		Best:       &matchedWilayah,
		Candidates: candidates,
		Score:      round2(conf),
		Method:     method,
		Warnings:   warnings,
		MatchedTok: usedTokMap,
	}
}

// Search performs a free-text fuzzy search across the administrative wilayah index.
func (idx *wilayahIndex) search(query string, limit int) []WilayahCandidate {
	if limit <= 0 {
		limit = 5
	}
	pr := parsedRaw{Residual: query}
	if loc := rePostalCode.FindStringSubmatch(query); len(loc) > 1 {
		pr.Components.PostalCode = loc[1]
	}
	res := idx.match(pr, limit)
	return res.Candidates
}

// fuzzyLookupVocab resolves a misspelled query token (e.g. "kebyoran", "kalwates")
// to the top-K closest known place vocabulary words using trigram overlap + Similarity().
func (idx *wilayahIndex) fuzzyLookupVocab(tok string, topK int) []string {
	tris := CharTrigrams(tok)
	if len(tris) == 0 {
		return nil
	}

	tokLen := len(tok)
	maxLenDiff := maxInt(2, tokLen/4)
	counts := make(map[string]int, 32)
	for _, tri := range tris {
		vocabList := idx.triToVocab[tri]
		if len(vocabList) > 1500 {
			continue
		}
		for _, w := range vocabList {
			if absInt(len(w)-tokLen) <= maxLenDiff {
				counts[w]++
			}
		}
	}
	if len(counts) == 0 {
		return nil
	}

	minOverlap := maxInt(2, len(tris)/3)
	type vocabScore struct {
		word string
		sim  float64
	}
	var best []vocabScore
	for w, cnt := range counts {
		if cnt < minOverlap {
			continue
		}
		sim := Similarity(tok, w)
		if sim >= 0.78 {
			best = append(best, vocabScore{word: w, sim: sim})
		}
	}
	if len(best) == 0 {
		return nil
	}
	sort.Slice(best, func(i, j int) bool {
		if best[i].sim != best[j].sim {
			return best[i].sim > best[j].sim
		}
		return best[i].word < best[j].word
	})
	if len(best) > topK {
		best = best[:topK]
	}
	out := make([]string, len(best))
	for i, b := range best {
		out[i] = b.word
	}
	return out
}

// buildMatchedWilayah determines the true resolution granularity (subdistrict vs district vs regency vs province)
// so the engine never hallucinates a subdistrict when only a city name was provided.
func buildMatchedWilayah(rec WilayahRecord, subSim, distSim, regSim, provSim float64, subAliasMatch bool, postalExact bool) (MatchedWilayah, string) {
	const thresh = 0.80
	hasSub := subSim >= thresh || postalExact || subAliasMatch
	hasDist := distSim >= thresh
	hasReg := regSim >= thresh
	hasProv := provSim >= thresh

	// Determine match method label
	isExact := (subSim == 1.0 || !hasSub) && (distSim == 1.0 || !hasDist) && (regSim == 1.0 || !hasReg)
	method := "fuzzy_hierarchy"
	switch {
	case postalExact && (hasDist || hasReg || subSim >= thresh):
		method = "exact_postal_and_hierarchy"
	case postalExact:
		method = "exact_postal_code"
	case isExact && (hasSub || hasDist):
		method = "exact_hierarchy"
	case isExact && hasReg:
		method = "exact_regency"
	case subAliasMatch:
		method = "alias_match"
	}

	if hasSub {
		return MatchedWilayah{
			MatchedLevel:   "subdistrict",
			Province:       rec.Province,
			Regency:        rec.Regency,
			District:       rec.District,
			Subdistrict:    rec.Subdistrict,
			PostalCode:     rec.PostalCode,
			KemendagriCode: rec.KemendagriCode,
			BPSCode:        rec.BPSCode,
			Coordinates:    rec.Coordinates,
		}, method
	}
	if hasDist {
		return MatchedWilayah{
			MatchedLevel:   "district",
			Province:       rec.Province,
			Regency:        rec.Regency,
			District:       rec.District,
			KemendagriCode: truncateKemendagri(rec.KemendagriCode, 3),
			BPSCode:        truncateBPS(rec.BPSCode, 7),
			Coordinates:    rec.Coordinates,
		}, method
	}
	if hasReg {
		return MatchedWilayah{
			MatchedLevel:   "regency",
			Province:       rec.Province,
			Regency:        rec.Regency,
			KemendagriCode: truncateKemendagri(rec.KemendagriCode, 2),
			BPSCode:        truncateBPS(rec.BPSCode, 4),
			Coordinates:    rec.Coordinates,
		}, method
	}
	if hasProv {
		return MatchedWilayah{
			MatchedLevel:   "province",
			Province:       rec.Province,
			KemendagriCode: truncateKemendagri(rec.KemendagriCode, 1),
			BPSCode:        truncateBPS(rec.BPSCode, 2),
			Coordinates:    rec.Coordinates,
		}, method
	}

	return MatchedWilayah{
		MatchedLevel:   rec.Level,
		Province:       rec.Province,
		Regency:        rec.Regency,
		District:       rec.District,
		Subdistrict:    rec.Subdistrict,
		PostalCode:     rec.PostalCode,
		KemendagriCode: rec.KemendagriCode,
		BPSCode:        rec.BPSCode,
		Coordinates:    rec.Coordinates,
	}, method
}

func truncateKemendagri(code string, parts int) string {
	segs := strings.Split(code, ".")
	if len(segs) <= parts {
		return code
	}
	return strings.Join(segs[:parts], ".")
}

func truncateBPS(code string, length int) string {
	if len(code) <= length {
		return code
	}
	return code[:length]
}

func bestPhraseMatch(target string, phrases []string, phraseSet map[string]struct{}) (float64, string) {
	if target == "" {
		return 0, ""
	}
	// Fast O(1) exact match path (avoids scanning or running edit distance)
	if _, ok := phraseSet[target]; ok {
		return 1.0, target
	}
	targetLen := len(target)
	if targetLen < 4 {
		return 0, ""
	}
	targetWords := countWords(target)
	maxDiff := maxInt(2, targetLen/4)
	best := 0.0
	bestPhrase := ""
	for _, p := range phrases {
		plen := len(p)
		if plen < 4 || absInt(plen-targetLen) > maxDiff {
			continue
		}
		if absInt(countWords(p)-targetWords) > 1 {
			continue
		}
		sim := Similarity(target, p)
		if sim > best {
			best = sim
			bestPhrase = p
		}
	}
	return best, bestPhrase
}

func countWords(s string) int {
	if s == "" {
		return 0
	}
	n := 1
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' {
			n++
		}
	}
	return n
}

func isBroadRegionAlias(al string) bool {
	if _, ok := regionAliases[al]; ok {
		// Locality-level compound aliases in regionAliases are not broad regencies
		switch al {
		case "benhil", "pik", "bsd", "suhat", "rawabuntu", "buahbatu", "pasirkaliki",
			"pondokgede", "dukuhpakis", "kalirungkut", "jemberlor", "jemberkidul", "tegalbesar":
			return false
		default:
			return true
		}
	}
	switch al {
	case "jember", "jakarta selatan", "surakarta", "sidoarjo", "bali", "batu", "cikarang", "lombok":
		return true
	}
	return false
}

func buildNGrams(tokens []string, maxN int) []string {
	if len(tokens) == 0 {
		return nil
	}
	var out []string
	for n := 1; n <= maxN; n++ {
		for i := 0; i+n <= len(tokens); i++ {
			out = append(out, strings.Join(tokens[i:i+n], " "))
		}
	}
	return out
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

func normalizeConfidence(rawScore, subSim, distSim, regSim float64, postalExact bool, level string) float64 {
	// Calibrated confidence mapping per matched administrative granularity
	c := rawScore
	switch level {
	case "subdistrict":
		if subSim >= 0.95 && (distSim >= 0.90 || regSim >= 0.90 || postalExact) {
			c = math.Max(c, 0.96)
		}
		if postalExact && subSim >= 0.90 && distSim >= 0.90 {
			c = 0.99
		}
	case "district":
		if distSim >= 0.95 {
			c = math.Max(c, 0.82)
		}
		c = math.Min(c, 0.88)
	case "regency":
		if regSim >= 0.95 {
			c = math.Max(c, 0.68)
		}
		c = math.Min(c, 0.72)
	case "province":
		c = math.Min(c, 0.50)
	}
	if c > 0.99 {
		c = 0.99
	}
	if c < 0.0 {
		c = 0.0
	}
	return c
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
