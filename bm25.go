package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
)

// BM25Result pairs a matching row with its relevance score.
type BM25Result struct {
	Score float64 `json:"score"`
	Row   Row     `json:"row"`
}

// BM25Index holds a lightweight in-memory inverted index over a Table.
type BM25Index struct {
	rows   Table
	docLen []int
	avgDL  float64
	df     map[string]int
	tf     []map[string]int
	k1     float64
	b      float64
}

// tokenize splits text into lowercase alphanumeric terms.
func tokenize(s string) []string {
	s = strings.ToLower(s)
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}

// extractSearchText pulls string representations of the requested fields (or all fields if none specified).
func extractSearchText(row Row, fields []string) string {
	var sb strings.Builder
	if len(fields) == 0 {
		for _, v := range row {
			if v != nil {
				sb.WriteString(fmt.Sprint(v))
				sb.WriteByte(' ')
			}
		}
		return sb.String()
	}
	for _, f := range fields {
		if v, ok := row[f]; ok && v != nil {
			sb.WriteString(fmt.Sprint(v))
			sb.WriteByte(' ')
		}
	}
	return sb.String()
}

// BuildBM25Index builds a BM25 index over the given Table and fields.
func BuildBM25Index(rows Table, fields []string) *BM25Index {
	n := len(rows)
	idx := &BM25Index{
		rows:   rows,
		docLen: make([]int, n),
		df:     make(map[string]int),
		tf:     make([]map[string]int, n),
		k1:     1.5,
		b:      0.75,
	}

	totalLen := 0
	for i, row := range rows {
		tokens := tokenize(extractSearchText(row, fields))
		idx.docLen[i] = len(tokens)
		totalLen += len(tokens)

		termCounts := make(map[string]int)
		seen := make(map[string]bool)
		for _, t := range tokens {
			termCounts[t]++
			if !seen[t] {
				idx.df[t]++
				seen[t] = true
			}
		}
		idx.tf[i] = termCounts
	}
	if n > 0 {
		idx.avgDL = float64(totalLen) / float64(n)
	}
	return idx
}

// Search ranks documents against queryText and returns up to topK matching rows (Score > 0).
func (idx *BM25Index) Search(queryText string, topK int) []BM25Result {
	if len(idx.rows) == 0 || idx.avgDL == 0 {
		return nil
	}
	qTerms := tokenize(queryText)
	if len(qTerms) == 0 {
		return nil
	}

	n := float64(len(idx.rows))
	var results []BM25Result

	for i := range idx.rows {
		score := 0.0
		dl := float64(idx.docLen[i])
		for _, term := range qTerms {
			df := float64(idx.df[term])
			if df == 0 {
				continue
			}
			tf := float64(idx.tf[i][term])
			if tf == 0 {
				continue
			}
			// Standard Okapi BM25 IDF and TF saturation
			idf := math.Log(1.0 + (n-df+0.5)/(df+0.5))
			num := tf * (idx.k1 + 1.0)
			den := tf + idx.k1*(1.0-idx.b+idx.b*(dl/idx.avgDL))
			score += idf * (num / den)
		}
		if score > 0 {
			results = append(results, BM25Result{
				Score: math.Round(score*10000) / 10000,
				Row:   idx.rows[i],
			})
		}
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	if topK > 0 && len(results) > topK {
		results = results[:topK]
	}
	return results
}