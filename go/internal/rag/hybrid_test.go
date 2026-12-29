package rag

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHybridMergesWithoutDuplicates(t *testing.T) {
	rows := []Chunk{
		{DocumentID: 1, Text: "水やり 育苗"},
		{DocumentID: 2, Text: "灌水", Embedding: Pack([]float32{1, 0})},
		{DocumentID: 3, Text: "水やり", Embedding: Pack([]float32{.9, .1})},
		{DocumentID: 4, Text: "覆い", Embedding: Pack([]float32{1, 1, 1})},
		{DocumentID: -1, Text: "添付"},
	}
	hits := HybridSearch(rows, map[string]int{"水やり": 3, "育苗": 2}, []float32{1, 0}, 4, false)
	if len(hits) != 4 || hits[0].DocumentID != -1 || hits[1].Method != "hybrid" || hits[1].DocumentID != 3 || hits[2].Method != "keyword" || hits[3].Method != "vector" {
		t.Fatal(hits)
	}
}

func TestEmbeddingResponseOrderAndValidation(t *testing.T) {
	tests := []struct {
		data  string
		valid bool
	}{
		{`[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]`, true},
		{`[{"embedding":[1,0]}]`, false},
		{`[{"embedding":[1,0]},{"embedding":[0]}]`, false},
		{`[{"index":0,"embedding":[1,0]},{"index":0,"embedding":[0,1]}]`, false},
		{`[{"embedding":[1,0]},{"embedding":[0,0]}]`, false},
	}
	for _, test := range tests {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{"data":%s}`, test.data) }))
		result := NewEmbedder().EmbedTexts(context.Background(), "lmstudio", server.URL, "emb", []string{"a", "b"}, "", 2, nil)
		server.Close()
		if result.OK != test.valid || result.OK && result.Vectors[0][0] != 1 {
			t.Fatal(result)
		}
	}
}
