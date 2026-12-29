package rag

// RAG 部品のテスト（チャンク化・埋め込みの保存形式・類似度）。

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestCleanText は空白の正規化を確認する。
func TestCleanText(t *testing.T) {
	cases := []struct{ input, want string }{
		{"a\r\nb", "a\nb"},
		{"a\rb", "a\nb"},
		{"a   b", "a b"},
		{"a\n\n\n\nb", "a\n\nb"},
		{"  a  ", "a"},
	}
	for _, tc := range cases {
		if got := CleanText(tc.input); got != tc.want {
			t.Fatalf("CleanText(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

// TestChunkTextShort は短い文がそのまま1チャンクになることを確認する。
func TestChunkTextShort(t *testing.T) {
	chunks := ChunkText("短い本文です。", 420, 60)
	if len(chunks) != 1 || chunks[0] != "短い本文です。" {
		t.Fatalf("chunks = %v", chunks)
	}
}

// TestChunkTextSplits は長文が分割されることを確認する。
func TestChunkTextSplits(t *testing.T) {
	// 1,000文字の本文
	text := strings.Repeat("あ", 1000)
	chunks := ChunkText(text, 420, 60)
	if len(chunks) < 2 {
		t.Fatalf("分割されていない: %d チャンク", len(chunks))
	}
	for _, chunk := range chunks {
		if len([]rune(chunk)) > 420 {
			t.Fatalf("チャンクが大きすぎる: %d 文字", len([]rune(chunk)))
		}
	}
	// 全チャンクを連結すると元の文字が含まれる（内容が消えていない）
	joined := strings.Join(chunks, "")
	if !strings.Contains(joined, "あ") {
		t.Fatal("内容が消えた")
	}
}

// TestChunkTextPrefersParagraph は段落の切れ目を優先することを確認する。
func TestChunkTextPrefersParagraph(t *testing.T) {
	// 300文字 + 段落区切り + 300文字
	text := strings.Repeat("あ", 300) + "\n\n" + strings.Repeat("い", 300)
	chunks := ChunkText(text, 420, 60)
	if len(chunks) < 2 {
		t.Fatalf("分割されていない: %v", chunks)
	}
	// 最初のチャンクは段落の切れ目で終わる（「い」を含まない）
	if strings.Contains(chunks[0], "い") {
		t.Fatalf("段落の切れ目で切れていない: %q", chunks[0])
	}
}

// TestPackUnpack は float32 の保存形式を確認する。
func TestPackUnpack(t *testing.T) {
	values := []float32{0.5, -0.25, 1.0, 0.0}
	blob := Pack(values)
	if len(blob) != 16 {
		t.Fatalf("blob 長 = %d, want 16", len(blob))
	}
	restored := Unpack(blob, 0)
	if len(restored) != len(values) {
		t.Fatalf("要素数 = %d, want %d", len(restored), len(values))
	}
	for i := range values {
		if math.Abs(float64(restored[i]-values[i])) > 1e-6 {
			t.Fatalf("[%d] = %v, want %v", i, restored[i], values[i])
		}
	}
}

// TestCosineSameAndOrthogonal はコサイン類似度を確認する。
func TestCosineSameAndOrthogonal(t *testing.T) {
	a := []float32{1, 0, 0}
	b := []float32{1, 0, 0}
	score, err := Cosine(a, b)
	if err != nil || math.Abs(score-1.0) > 1e-6 {
		t.Fatalf("同一ベクトル = %v (%v)", score, err)
	}

	orthogonal := []float32{0, 1, 0}
	score, err = Cosine(a, orthogonal)
	if err != nil || math.Abs(score) > 1e-6 {
		t.Fatalf("直交 = %v (%v)", score, err)
	}
}

// TestCosineDimMismatch は次元不一致が明示的なエラーになることを確認する。
//
// **Python 版の反省**: `_cosine` が `None` を返す設計は、呼び出し側の
// チェック漏れで「別モデルの埋め込み同士が 1.0 になる」事故につながった。
func TestCosineDimMismatch(t *testing.T) {
	_, err := Cosine([]float32{1, 2, 3}, []float32{1, 2})
	if err == nil {
		t.Fatal("次元不一致がエラーにならない")
	}
	if err != ErrDimMismatch {
		t.Fatalf("エラーが ErrDimMismatch でない: %v", err)
	}
}

// TestSimilarChunksFiltersDimMismatch は次元が違うチャンクを除外することを確認する。
func TestSimilarChunksFiltersDimMismatch(t *testing.T) {
	chunks := []Chunk{
		{DocumentID: 1, Text: "一致", Embedding: Pack([]float32{1, 0, 0})},
		{DocumentID: 2, Text: "次元違い", Embedding: Pack([]float32{1, 0})},
	}
	hits := SimilarChunks([]float32{1, 0, 0}, chunks, 4)
	if len(hits) != 1 {
		t.Fatalf("ヒット数 = %d, want 1（次元違いは除外）", len(hits))
	}
	if hits[0].DocumentID != 1 {
		t.Fatalf("document_id = %d", hits[0].DocumentID)
	}
}

// TestSimilarChunksOrdersByScores はスコア降順で返すことを確認する。
func TestSimilarChunksOrdersByScores(t *testing.T) {
	chunks := []Chunk{
		{DocumentID: 1, Text: "低", Embedding: Pack([]float32{0.1, 1, 0})},
		{DocumentID: 2, Text: "高", Embedding: Pack([]float32{1, 0.1, 0})},
	}
	hits := SimilarChunks([]float32{1, 0, 0}, chunks, 4)
	if len(hits) != 2 {
		t.Fatalf("ヒット数 = %d", len(hits))
	}
	if hits[0].DocumentID != 2 {
		t.Fatalf("先頭が高スコアでない: %d", hits[0].DocumentID)
	}
	if hits[0].Score < hits[1].Score {
		t.Fatal("降順になっていない")
	}
}

// TestSimilarChunksRespectsTopK は top_k の上限を守ることを確認する。
func TestSimilarChunksRespectsTopK(t *testing.T) {
	chunks := make([]Chunk, 20)
	for i := range chunks {
		chunks[i] = Chunk{
			DocumentID: int64(i),
			Text:       "x",
			Embedding:  Pack([]float32{0.1 * float32(i+1), 1, 0}),
		}
	}
	hits := SimilarChunks([]float32{1, 0, 0}, chunks, 3)
	if len(hits) != 3 {
		t.Fatalf("ヒット数 = %d, want 3", len(hits))
	}
	// top_k は MAX_TOP_K で頭打ち
	hits = SimilarChunks([]float32{1, 0, 0}, chunks, 100)
	if len(hits) > MaxTopK {
		t.Fatalf("ヒット数 = %d, MAX_TOP_K を超えた", len(hits))
	}
}

// バイナリのまま本文欄に入れない。
func TestExtractTextRejectsPDF(t *testing.T) {
	_, _, err := ExtractText("manual.pdf", []byte("%PDF-1.4"))
	if err == nil {
		t.Fatal("PDF を受理した")
	}
	if !strings.Contains(err.Error(), "ファイルを追加") {
		t.Fatalf("ファイル選択への案内がない: %v", err)
	}
}

// TestExtractTextKinds は拡張子から kind を決めることを確認する。
func TestExtractTextKinds(t *testing.T) {
	cases := []struct{ name, wantKind string }{
		{"memo.md", "md"},
		{"data.csv", "csv"},
		{"note.txt", "txt"},
		{"noext", "txt"},
	}
	for _, tc := range cases {
		kind, _, err := ExtractText(tc.name, []byte("本文"))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if kind != tc.wantKind {
			t.Fatalf("%s: kind = %q, want %q", tc.name, kind, tc.wantKind)
		}
	}
}

// TestEmbedTextsSendsAuthHeaders は埋め込みでも認証ヘッダが送られることを確認する。
//
// 契約 §4.7: 埋め込みAPIもチャットと同じ認証を使う。
func TestEmbedTextsSendsAuthHeaders(t *testing.T) {
	var authHeader string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		inputs, _ := body["input"].([]any)
		data := make([]map[string]any, len(inputs))
		for i := range inputs {
			data[i] = map[string]any{"embedding": []float64{0.5, 0.5, 0.5, 0.5}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer server.Close()

	t.Setenv("TANOKAMI_LLM_ORIGIN_OPENAI", server.URL)
	embedder := NewEmbedder()
	embedder.HTTP = server.Client()
	result := embedder.EmbedTexts(context.Background(), "openai", server.URL,
		"text-embedding-3-small", []string{"テスト"}, "sk-secret", 10, nil)
	if !result.OK {
		t.Fatalf("失敗: %s", result.Error)
	}
	if authHeader != "Bearer sk-secret" {
		t.Fatalf("Authorization = %q", authHeader)
	}
	if result.Dim != 4 {
		t.Fatalf("dim = %d, want 4", result.Dim)
	}
}

// TestEmbedTextsLocalSendsNoAuth はローカルにキーを送らないことを確認する。
func TestEmbedTextsLocalSendsNoAuth(t *testing.T) {
	var authHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"embedding": []float64{1, 0}}},
		})
	}))
	defer server.Close()

	embedder := NewEmbedder()
	result := embedder.EmbedTexts(context.Background(), "lmstudio", server.URL,
		"model", []string{"テスト"}, "unused-key", 10, nil)
	if !result.OK {
		t.Fatalf("失敗: %s", result.Error)
	}
	if authHeader != "" {
		t.Fatalf("ローカルに認証ヘッダが付いた: %q", authHeader)
	}
}

// TestEmbedTextsMissingEndpoint はエンドポイント未設定を明示することを確認する。
func TestEmbedTextsMissingEndpoint(t *testing.T) {
	embedder := NewEmbedder()
	result := embedder.EmbedTexts(context.Background(), "lmstudio", "", "model",
		[]string{"x"}, "", 10, nil)
	if result.OK {
		t.Fatal("エンドポイント未設定を成功として返した")
	}
	if result.Error == "" {
		t.Fatal("エラー理由が空")
	}
}
