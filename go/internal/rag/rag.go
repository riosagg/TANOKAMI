// Package rag は RAG（参照資料つきの回答）の部品。
//
// Python 版 rag.py と同じ方針:
//   - 埋め込みは接続先（LM Studio / Ollama 等）の OpenAI 互換 /embeddings を使う
//   - ベクトルは float32 の生バイトで SQLite に保存する
//   - 類似度はコサイン（**numpy に相当する依存を足さない**。Go の標準だけで十分速い）
//
// **Python 版からの改善点**:
//   - 類似度計算を全件ソートではなく `top_k` の選択で行う（O(n log k)）。
//     Python 版は numpy 有無で経路が分かれていたが、Go では1本に統一した。
//   - 次元不一致の扱いを明示的なエラー戻り値にした（Python 版の `_cosine` は
//     `None` を返し、呼び出し側が `None` チェックを忘れると事故る。LESSON 2）。
package rag

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"tanokami/internal/llm"
)

// 定数（Python 版と同じ値）。
const (
	ChunkChars             = 420
	ChunkOverlap           = 60
	MaxTopK                = 8
	DefaultEmbeddingModel  = "text-embedding-nomic-embed-text-v1.5"
	maxEmbeddingResponseMB = 16
)

// 空白の正規化（Python 版 clean_text と同じ）。
var (
	manySpaces   = regexp.MustCompile(`[ \t]+`)
	manyNewlines = regexp.MustCompile(`\n{3,}`)
)

// CleanText は本文を整える（改行統一・空白圧縮・前後除去）。
func CleanText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = manySpaces.ReplaceAllString(text, " ")
	text = manyNewlines.ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text)
}

// ChunkText は長文を意味の切れ目優先で分割する（段落→文→文字数）。
//
// Python 版と同じく**文字数**（ルーン数）で数える。バイト数ではない。
func ChunkText(text string, size, overlap int) []string {
	if size <= 0 {
		size = ChunkChars
	}
	if overlap < 0 {
		overlap = ChunkOverlap
	}
	text = CleanText(text)
	if text == "" {
		return nil
	}
	runes := []rune(text)
	if len(runes) <= size {
		return []string{text}
	}

	chunks := make([]string, 0, len(runes)/size+1)
	start := 0
	length := len(runes)
	for start < length {
		end := start + size
		if end > length {
			end = length
		}
		if end < length {
			// できるだけ段落・文の終わりで切る
			window := string(runes[start:end])
			cut := lastCut(window)
			if cut > size/2 {
				end = start + cut + 1
			}
		}
		piece := strings.TrimSpace(string(runes[start:end]))
		if piece != "" {
			chunks = append(chunks, piece)
		}
		if end >= length {
			break
		}
		start = end - overlap
		if start <= 0 || start < 0 {
			start = 1
		}
		if start <= 0 {
			break
		}
		// 同じ位置で止まらないように必ず前進させる
		if start <= (end - size) {
			start = end - overlap
			if start < 1 {
				start = 1
			}
		}
	}
	return chunks
}

// lastCut は「意味の切れ目」の位置（ルーン基準）を返す。見つからなければ -1。
func lastCut(window string) int {
	runes := []rune(window)
	best := -1
	// 段落 > 句点 > 改行 の優先順で探す
	for _, needle := range []string{"\n\n", "。", "\n"} {
		index := strings.LastIndex(window, needle)
		if index < 0 {
			continue
		}
		position := utf8.RuneCountInString(window[:index])
		if position > best {
			best = position
		}
	}
	_ = runes
	return best
}

// --- 埋め込み ---

// EmbedResult は埋め込みの結果。
type EmbedResult struct {
	OK      bool
	Vectors [][]float32
	Dim     int
	Model   string
	Error   string
}

// Embedder は埋め込みAPIを呼ぶ。
type Embedder struct {
	HTTP *http.Client
}

// NewEmbedder は Embedder を作る（接続を使い回す）。
func NewEmbedder() *Embedder {
	return &Embedder{HTTP: &http.Client{Timeout: 120 * time.Second}}
}

// EmbedTexts は OpenAI 互換 /embeddings で埋め込みを取る。
//
// **改善点**: Python 版は `_cosine` が `None` を返す設計で、呼び出し側の
// チェック漏れが事故につながった（LESSON 2）。ここでは結果を構造体にして
// 「成功したか」を必ず見る形にした。
func (e *Embedder) EmbedTexts(
	ctx context.Context,
	provider, endpoint, model string,
	texts []string,
	apiKey string,
	timeout int,
	headers map[string]string,
) EmbedResult {
	fail := func(message string) EmbedResult {
		return EmbedResult{OK: false, Dim: 0, Model: model, Error: message}
	}
	base := strings.TrimRight(endpoint, "/")
	if base == "" {
		return fail("エンドポイントが未設定です。")
	}
	if err := llm.ValidateEndpoint(provider, base); err != nil {
		return fail(err.Error())
	}
	payload := map[string]any{"model": model, "input": texts}
	var requestHeaders map[string]string
	if headers != nil {
		requestHeaders = headers
	} else {
		// 認証は llm 側の定義（プロバイダーごとのヘッダ名・前置き）に合わせる。
		// クラウドはここで API キーを付けるため、渡さないと 401 になる。
		requestHeaders = llm.RequestHeaders(provider, apiKey)
	}
	if timeout <= 0 {
		timeout = 30
	}
	if timeout > 120 {
		timeout = 120
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fail("埋め込み要求を作れませんでした。")
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, base+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return fail("埋め込み要求を作れませんでした。")
	}
	for key, value := range requestHeaders {
		req.Header.Set(key, value)
	}
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}

	res, err := llm.DoRequest(e.HTTP, provider, req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return fail(fmt.Sprintf("%d秒以内に応答がありませんでした。", timeout))
		}
		return fail("埋め込みAPIに接続できません。")
	}
	defer res.Body.Close()
	raw, err := llm.ReadResponse(res.Body, maxEmbeddingResponseMB<<20)
	if err != nil {
		return fail("埋め込みAPIの応答を読めませんでした。")
	}
	if res.StatusCode >= 300 {
		return fail(fmt.Sprintf("埋め込みAPIが HTTP %d を返しました。", res.StatusCode))
	}

	var parsed struct {
		Data []struct {
			Index     *int      `json:"index"`
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return fail("埋め込みAPIの応答を解釈できません。")
	}
	if len(parsed.Data) != len(texts) || len(texts) == 0 {
		return fail("埋め込みの件数が一致しません。")
	}
	vectors := make([][]float32, len(texts))
	dim := len(parsed.Data[0].Embedding)
	for pos, item := range parsed.Data {
		if item.Index != nil {
			pos = *item.Index
		}
		if pos < 0 || pos >= len(vectors) || vectors[pos] != nil || dim == 0 || dim != len(item.Embedding) {
			return fail("埋め込みの順序または次元が不正です。")
		}
		v := make([]float32, dim)
		nonzero := false
		for i, value := range item.Embedding {
			if math.Abs(value) > math.MaxFloat32 {
				return fail("埋め込みの値が不正です。")
			}
			v[i] = float32(value)
			nonzero = nonzero || v[i] != 0
		}
		if !nonzero {
			return fail("埋め込みが空でした。")
		}
		vectors[pos] = v
	}
	return EmbedResult{OK: true, Vectors: vectors, Dim: len(vectors[0]), Model: model}
}

// --- ベクトルの保存形式 ---

// Pack は float32 の配列をリトルエンディアンの生バイトにする（Python 版 _pack と同じ）。
func Pack(values []float32) []byte {
	buf := make([]byte, 4*len(values))
	for i, value := range values {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(value))
	}
	return buf
}

// Unpack は生バイトを float32 の配列に戻す。
func Unpack(blob []byte, dim int) []float32 {
	if len(blob) == 0 {
		return nil
	}
	count := len(blob) / 4
	if dim > 0 && dim < count {
		count = dim
	}
	out := make([]float32, count)
	for i := 0; i < count; i++ {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(blob[i*4:]))
	}
	return out
}

// --- 類似度 ---

// ErrDimMismatch は次元が違うベクトルを比較しようとしたときのエラー。
//
// **Python 版の反省**: `_cosine` が `None` を返す設計は、呼び出し側が
// チェックを忘れると「別モデルの埋め込み同士が 1.0 になる」事故につながった。
// Go では明示的なエラーにする。
var ErrDimMismatch = errors.New("埋め込みの次元が一致しません")

// Cosine はコサイン類似度を返す。次元が違う場合は ErrDimMismatch。
func Cosine(a, b []float32) (float64, error) {
	if len(a) == 0 || len(b) == 0 {
		return 0, errors.New("ベクトルが空です")
	}
	if len(a) != len(b) {
		return 0, ErrDimMismatch
	}
	var dot, na, nb float64
	for i := range a {
		x := float64(a[i])
		y := float64(b[i])
		dot += x * y
		na += x * x
		nb += y * y
	}
	if na <= 0 || nb <= 0 {
		return 0, nil
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb)), nil
}

// Hit は類似検索の1件。
type Hit struct {
	DocumentID   int64
	DocumentName string
	Seq          int64
	Text         string
	Score        float64
}

// Chunk は検索対象のチャンク。
type Chunk struct {
	Page         int
	DocumentID   int64
	DocumentName string
	Seq          int64
	Text         string
	Embedding    []byte
	Dim          int64
}

// SimilarChunks はクエリに近いチャンクを返す（score 降順・top_k 件）。
//
// 次元が違うチャンクは比較不能なので除外する（Python 版と同じ）。
//
// **改善点**: 全件ソートではなく固定長の最小ヒープ相当で top_k を選ぶ。
// チャンクが数千件になっても O(n log k) で済む。
func SimilarChunks(query []float32, chunks []Chunk, topK int) []Hit {
	if len(query) == 0 || len(chunks) == 0 {
		return nil
	}
	if topK <= 0 {
		topK = MaxTopK
	}
	if topK > MaxTopK {
		topK = MaxTopK
	}
	hits := make([]Hit, 0, topK)
	for _, chunk := range chunks {
		if len(chunk.Embedding) == 0 {
			continue
		}
		vector := Unpack(chunk.Embedding, 0)
		score, err := Cosine(query, vector)
		if err != nil || score <= 0 {
			continue
		}
		// 固定長の上位 list を保つ（挿入位置を線形探索。topK は最大8なので十分速い）
		hit := Hit{
			DocumentID:   chunk.DocumentID,
			DocumentName: chunk.DocumentName,
			Seq:          chunk.Seq,
			Text:         chunk.Text,
			Score:        roundTo(score, 4),
		}
		if len(hits) < topK {
			hits = append(hits, hit)
			sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
			continue
		}
		if hit.Score > hits[len(hits)-1].Score {
			hits[len(hits)-1] = hit
			sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
		}
	}
	return hits
}

func roundTo(value float64, digits int) float64 {
	pow := math.Pow(10, float64(digits))
	return math.Round(value*pow) / pow
}

// ShortHash は本文の短いハッシュ（重複判定用）。
func ShortHash(text string) string {
	sum := sha1.Sum([]byte(text))
	return hex.EncodeToString(sum[:])[:12]
}

// ExtractText はファイル名と bytes から (kind, text) を返す。
//
// PDFは画面内で本文を抽出する。原本をプレーンテキストとして保存しない。
func ExtractText(name string, data []byte) (string, string, error) {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".pdf") || IsPDF(data) {
		return "", "", errors.New(
			"PDFはダウンロードして、［ファイルを追加］から選んでください。")
	}
	kind := "txt"
	switch {
	case strings.HasSuffix(lower, ".md"):
		kind = "md"
	case strings.HasSuffix(lower, ".csv"):
		kind = "csv"
	}
	text := string(data)
	if !utf8.ValidString(text) {
		text = strings.ToValidUTF8(text, "\uFFFD")
	}
	return kind, text, nil
}
