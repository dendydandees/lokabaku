package alamat

import "math"

// DamerauLevenshtein computes the optimal string alignment (restricted Damerau-Levenshtein)
// distance between two strings using stack-allocated rolling rows (zero heap allocations
// for typical Indonesian place names up to 63 runes).
func DamerauLevenshtein(a, b string) int {
	if a == b {
		return 0
	}

	var bufA, bufB [64]rune
	ra := appendRunes(bufA[:0], a)
	rb := appendRunes(bufB[:0], b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	// Fast exit for large length difference
	diff := la - lb
	if diff < 0 {
		diff = -diff
	}
	if diff > 4 && diff > maxInt(la, lb)/2 {
		return diff
	}

	var row0Buf, row1Buf, row2Buf [65]int
	var prev2, prev1, curr []int
	if lb < 65 {
		prev2 = row0Buf[:lb+1]
		prev1 = row1Buf[:lb+1]
		curr = row2Buf[:lb+1]
	} else {
		prev2 = make([]int, lb+1)
		prev1 = make([]int, lb+1)
		curr = make([]int, lb+1)
	}

	for j := 0; j <= lb; j++ {
		prev1[j] = j
	}

	for i := 1; i <= la; i++ {
		curr[0] = i
		ai := ra[i-1]
		for j := 1; j <= lb; j++ {
			cost := 1
			if ai == rb[j-1] {
				cost = 0
			}
			del := prev1[j] + 1
			ins := curr[j-1] + 1
			sub := prev1[j-1] + cost
			best := minInt(del, minInt(ins, sub))
			if i > 1 && j > 1 && ai == rb[j-2] && ra[i-2] == rb[j-1] {
				trans := prev2[j-2] + cost
				if trans < best {
					best = trans
				}
			}
			curr[j] = best
		}
		prev2, prev1, curr = prev1, curr, prev2
	}
	return prev1[lb]
}

func appendRunes(dst []rune, s string) []rune {
	for _, r := range s {
		dst = append(dst, r)
	}
	return dst
}

// Similarity returns a normalized [0.0, 1.0] fuzzy similarity combining
// Damerau-Levenshtein similarity and prefix bonus (Jaro-Winkler style).
func Similarity(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1.0
	}
	la, lb := len(a), len(b)
	maxLen := maxInt(la, lb)
	// Fast length-bound prune for ASCII strings (Indonesian place names are ASCII)
	if absInt(la-lb) > maxInt(3, maxLen/3) {
		return 0
	}

	dist := DamerauLevenshtein(a, b)
	base := 1.0 - float64(dist)/float64(maxLen)
	if base <= 0 {
		return 0
	}

	// Small prefix boost (up to 4 matching leading bytes/runes)
	prefix := 0
	limit := minInt(4, minInt(la, lb))
	for i := 0; i < limit; i++ {
		if a[i] == b[i] {
			prefix++
		} else {
			break
		}
	}
	score := base + float64(prefix)*0.025*(1.0-base)
	return math.Min(1.0, score)
}

// CharTrigrams returns unique 3-character grams for fast inverted-index fuzzy retrieval.
func CharTrigrams(s string) []string {
	n := len(s)
	if n < 3 {
		if n == 0 {
			return nil
		}
		return []string{s}
	}
	out := make([]string, 0, n-2)
	for i := 0; i <= n-3; i++ {
		g := s[i : i+3]
		dup := false
		for _, prev := range out {
			if prev == g {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, g)
		}
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
