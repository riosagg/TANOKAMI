package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"tanokami/internal/llm"
	"tanokami/internal/rag"
	"tanokami/internal/store"
)

// A legacy installation used the answer provider's default embedding model.
// Resolve that once, before merging edits to the answer provider.
func priorEmbedding(cfg store.LLMSettings) store.EmbeddingSettings {
	if m := llm.EmbeddingModelFor(cfg.Provider); m != nil {
		e := store.EmbeddingSettings{Provider: cfg.Provider, Endpoint: firstNonEmptyString(anyToString(cfg.Endpoint), llm.Meta(cfg.Provider).Endpoint), Model: *m}
		if validEmbedding(e) {
			return e
		}
	}
	return store.EmbeddingSettings{Provider: "off"}
}

func validEmbedding(e store.EmbeddingSettings) bool {
	p, ok := llm.Providers[e.Provider]
	if !ok || p.EmbeddingModel == nil || e.Endpoint == "" || len(e.Endpoint) > 2048 || e.Model == "" || len(e.Model) > 512 || strings.ContainsAny(e.Model, "\r\n\x00") {
		return false
	}
	_, ok = weatherTarget(store.LLMSettings{Provider: e.Provider, Model: e.Model, Endpoint: e.Endpoint})
	return ok
}

func embeddingExternal(e store.EmbeddingSettings) bool {
	if e.Provider == "off" || e.Provider == "" {
		return false
	}
	target, ok := weatherTarget(store.LLMSettings{Provider: e.Provider, Model: e.Model, Endpoint: e.Endpoint})
	return ok && !target.Local
}

func parseEmbedding(raw any) (store.EmbeddingSettings, error) {
	obj, ok := raw.(map[string]any)
	e := store.EmbeddingSettings{}
	invalid := errors.New("埋め込み用プロバイダー、接続先、モデル名を確認してください。受信PC以外はHTTPSが必要です。")
	if !ok {
		return e, invalid
	}
	for k, v := range obj {
		if _, ok := v.(string); !ok || k != "provider" && k != "model" && k != "endpoint" {
			return e, invalid
		}
	}
	e.Provider = strings.TrimSpace(stringOf(obj["provider"]))
	if e.Provider == "off" {
		return e, nil
	}
	e.Model = strings.TrimSpace(stringOf(obj["model"]))
	e.Endpoint = strings.TrimRight(strings.TrimSpace(stringOf(obj["endpoint"])), "/")
	if !validEmbedding(e) {
		return e, invalid
	}
	return e, nil
}

// A model name alone cannot identify the vector space of a custom server.
// Pre-upgrade rows without provider and endpoint are keyword-only until rebuilt.
func embeddingSpace(e store.EmbeddingSettings) string {
	data, _ := json.Marshal([]string{e.Provider, strings.TrimRight(e.Endpoint, "/"), e.Model})
	return string(data)
}

func (s *Server) embed(ctx context.Context, e store.EmbeddingSettings, texts []string, timeout int) rag.EmbedResult {
	if !validEmbedding(e) {
		return rag.EmbedResult{Error: "埋め込みの設定が無効です。"}
	}
	key := LLMKeyFor(e.Provider)
	if llm.Meta(e.Provider).Auth && key == "" {
		return rag.EmbedResult{Error: "埋め込み用プロバイダーのAPIキーが未設定です。"}
	}
	if timeout <= 0 {
		timeout = 30
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	var vectors [][]float32
	dim := 0
	// Bound each response and the total time even for a long attachment.
	for i := 0; i < len(texts); i += 32 {
		batch := texts[i:min(len(texts), i+32)]
		result := s.Embedder.EmbedTexts(ctx, e.Provider, e.Endpoint, e.Model, batch, key, timeout, nil)
		if !result.OK {
			return result
		}
		if dim != 0 && dim != result.Dim {
			return rag.EmbedResult{Error: "埋め込みの次元が一致しません。"}
		}
		dim = result.Dim
		vectors = append(vectors, result.Vectors...)
	}
	return rag.EmbedResult{OK: true, Dim: dim, Model: e.Model, Vectors: vectors}
}

func (s *Server) testEmbedding(w http.ResponseWriter, r *http.Request, raw any) {
	e, err := parseEmbedding(raw)
	if err != nil || e.Provider == "off" {
		s.writeDetailString(w, 422, "埋め込み用の接続設定を確認してください。")
		return
	}
	result := s.embed(r.Context(), e, []string{"資料検索の接続テスト"}, 30)
	writeJSON(w, 200, map[string]any{"ok": result.OK, "method": "embedding", "model": e.Model, "dimension": result.Dim, "error": result.Error})
}

func (s *Server) indexDocument(ctx context.Context, docID int64, text string, pdf bool, cfg store.LLMSettings, existing int64) (indexResult, error) {
	pieces, pages := rag.DocumentChunks(text, pdf)
	e := cfg.Embedding
	var result rag.EmbedResult
	if e.Provider != "off" && len(pieces) > 0 {
		result = s.embed(ctx, e, pieces, cfg.TimeoutSec)
	}
	// A failed refresh must not discard a usable index.
	if existing > 0 && !result.OK {
		return indexResult{Chunks: int(existing), Error: result.Error}, nil
	}
	chunks := make([]store.ChunkInput, len(pieces))
	space := embeddingSpace(e)
	for i, piece := range pieces {
		chunks[i] = store.ChunkInput{Seq: i, Text: piece, Page: pages[i]}
		if result.OK {
			chunks[i].Model = space
			chunks[i].Dim = result.Dim
			chunks[i].Embedding = rag.Pack(result.Vectors[i])
		}
	}
	if _, err := s.Store.ReplaceChunks(ctx, docID, chunks); err != nil {
		return indexResult{}, err
	}
	if result.Error != "" {
		if err := s.Store.SetDocumentError(ctx, docID, result.Error+" キーワード検索で利用します。"); err != nil {
			return indexResult{}, err
		}
	}
	return indexResult{Chunks: len(chunks), Embedded: result.OK, Error: result.Error}, nil
}
