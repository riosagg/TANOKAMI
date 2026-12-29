package rag

import (
	"math"
	"sort"
	"strings"
)

type Match struct {
	Chunk
	Method   string
	Score    float64
	lexical  int
	semantic float64
}

// HybridSearch merges two rankings with reciprocal rank fusion. Keyword counts
// and cosine similarity have different scales. Each source chunk appears once.
func HybridSearch(chunks []Chunk, terms map[string]int, query []float32, limit int, manual bool) []Match {
	if limit <= 0 {
		return nil
	}
	rows := make([]Match, len(chunks))
	var words, vectors []*Match
	for i, c := range chunks {
		row := &rows[i]
		row.Chunk = c
		body := strings.ToLower(c.DocumentName + " " + c.Text)
		for term, weight := range terms {
			if strings.Contains(body, term) {
				row.lexical += weight
			}
		}
		if row.lexical > 0 {
			words = append(words, row)
		}
		if len(query) > 0 && len(c.Embedding) == 4*len(query) {
			score, err := Cosine(query, Unpack(c.Embedding, len(query)))
			if err == nil && score > 0 && !math.IsInf(score, 0) {
				row.semantic = score
				vectors = append(vectors, row)
			}
		}
	}
	sort.SliceStable(words, func(i, j int) bool { return words[i].lexical > words[j].lexical })
	sort.SliceStable(vectors, func(i, j int) bool { return vectors[i].semantic > vectors[j].semantic })
	for _, ranking := range [][]*Match{words, vectors} {
		for i, row := range ranking {
			row.Score += 1 / float64(60+i+1)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Score > rows[j].Score })
	// Even a file without a literal match gets one excerpt when explicitly selected.
	chosen := map[int64]bool{}
	selected := map[int]bool{}
	var result []Match
	for _, reserve := range []bool{true, false} {
		for i, row := range rows {
			if len(result) >= limit {
				return result
			}
			if reserve {
				if (!manual && row.DocumentID >= 0) || chosen[row.DocumentID] {
					continue
				}
			} else if selected[i] || row.Score == 0 {
				continue
			}
			selected[i] = true
			chosen[row.DocumentID] = true
			switch {
			case row.lexical > 0 && row.semantic > 0:
				row.Method = "hybrid"
			case row.semantic > 0:
				row.Method = "vector"
			case row.lexical > 0:
				row.Method = "keyword"
			default:
				row.Method = "selected"
			}
			row.Score = roundTo(row.Score, 6)
			result = append(result, row)
		}
	}
	return result
}
