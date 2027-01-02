package similar

import (
	"iter"
	"strings"
)

func Closest(name string, candidates iter.Seq[string]) (string, bool) {
	best, bestDistance := "", 0
	for candidate := range candidates {
		distance, ok := Distance(name, candidate)
		if !ok {
			continue
		}
		if best == "" || distance < bestDistance || (distance == bestDistance && candidate < best) {
			best, bestDistance = candidate, distance
		}
	}
	return best, best != ""
}

func Distance(name, candidate string) (int, bool) {
	distance := 1
	if !strings.EqualFold(name, candidate) {
		distance = levenshtein(name, candidate)
	}
	if distance > allowedDistance(len(candidate)) {
		return 0, false
	}
	return distance, true
}

const maxDistance = 2

func allowedDistance(candidateLength int) int {
	switch {
	case candidateLength > 7:
		return maxDistance
	case candidateLength > 3:
		return 1
	}
	return 0
}

func levenshtein(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		diagonal := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			diagonal, row[j] = row[j], min(row[j]+1, row[j-1]+1, diagonal+cost)
		}
	}
	return row[len(b)]
}
