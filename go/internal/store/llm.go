package store

// LLM 設定・参照資料・RAG チャンクの読み書き（API_CONTRACT.md §4.7）。

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"strings"
)

// LLMProfile は設定のプロファイル名（単一）。
const LLMProfile = "default"

// EmbeddingSettings is independent of the answer model. "off" selects keyword-only search.
type EmbeddingSettings struct {
	Provider string `json:"provider"`
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
}

// LLMSettings は llm_settings の1行。
type LLMSettings struct {
	Embedding       EmbeddingSettings
	Mode            string
	Provider        string
	Model           string
	Endpoint        any
	ReasoningEffort string
	TimeoutSec      int
	MaxTokens       int
	Temperature     float64
	LocalPriority   bool
	Fallback        any
	NodeScope       any
	Metrics         []string
	Period          any
	Aggregate       any
	Prompt          any
	Language        any
	Tone            any
	Citations       bool
}

// GetLLMSettings は保存済みの LLM 設定を返す（無ければ nil）。
func (s *Store) GetLLMSettings(ctx context.Context) (*LLMSettings, error) {
	rows, err := s.queryRows(ctx,
		"SELECT * FROM llm_settings WHERE profile = ?", LLMProfile)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	row := rows[0]
	out := &LLMSettings{
		Embedding:       EmbeddingSettings{Provider: strVal(row, "embedding_provider"), Endpoint: strVal(row, "embedding_endpoint"), Model: strVal(row, "embedding_model")},
		Mode:            strVal(row, "mode"),
		Provider:        strVal(row, "provider"),
		Model:           strVal(row, "model"),
		Endpoint:        row["endpoint"],
		ReasoningEffort: strVal(row, "reasoning_effort"),
		TimeoutSec:      int(intVal(row, "timeout_sec", 30)),
		MaxTokens:       int(intVal(row, "max_tokens", 2048)),
		Temperature:     floatVal(row, "temperature", 0.2),
		LocalPriority:   boolVal(row, "local_priority"),
		Fallback:        row["fallback"],
		NodeScope:       row["node_scope"],
		Metrics:         jsonStrings(strVal(row, "metrics_json")),
		Period:          row["period"],
		Aggregate:       row["aggregate"],
		Prompt:          row["prompt"],
		Language:        row["language"],
		Tone:            row["tone"],
		Citations:       boolVal(row, "citations"),
	}
	return out, nil
}

// UpdateEmbedding writes only the search settings on an existing installation.
// The initial save still needs a complete row to satisfy the profile schema.
func (s *Store) UpdateEmbedding(ctx context.Context, e EmbeddingSettings) (bool, error) {
	result, err := s.db.ExecContext(ctx, "UPDATE llm_settings SET embedding_provider=?, embedding_endpoint=?, embedding_model=?, updated_at=? WHERE profile=?", e.Provider, e.Endpoint, e.Model, nowMS(), LLMProfile)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

// SaveLLMSettings は LLM 設定を保存する（api_key は保存しない）。
//
// **秘密情報は DB に書かない**（不変条件）。キーは環境変数のみ。
func (s *Store) SaveLLMSettings(ctx context.Context, settings LLMSettings) (*LLMSettings, error) {
	metrics := pyJSON(settings.Metrics)
	if settings.Metrics == nil {
		metrics = "[]"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO llm_settings
			(profile, mode, provider, model, endpoint, api_key_enc, timeout_sec, max_tokens,
			 temperature, local_priority, fallback, node_scope, metrics_json, period,
			 aggregate, prompt, language, tone, citations, reasoning_effort, embedding_provider, embedding_endpoint, embedding_model, updated_at)
		VALUES (:profile, :mode, :provider, :model, :endpoint, NULL, :timeout_sec, :max_tokens,
		        :temperature, :local_priority, :fallback, :node_scope, :metrics_json, :period,
		        :aggregate, :prompt, :language, :tone, :citations, :reasoning_effort, :embedding_provider, :embedding_endpoint, :embedding_model, :updated_at)
		ON CONFLICT(profile) DO UPDATE SET
			mode = excluded.mode, provider = excluded.provider, model = excluded.model,
			endpoint = excluded.endpoint, timeout_sec = excluded.timeout_sec,
			max_tokens = excluded.max_tokens, temperature = excluded.temperature,
			local_priority = excluded.local_priority, fallback = excluded.fallback,
			node_scope = excluded.node_scope, metrics_json = excluded.metrics_json,
			period = excluded.period, aggregate = excluded.aggregate, prompt = excluded.prompt,
			language = excluded.language, tone = excluded.tone, citations = excluded.citations,
			embedding_provider=excluded.embedding_provider, embedding_endpoint=excluded.embedding_endpoint,
			embedding_model=excluded.embedding_model, reasoning_effort = excluded.reasoning_effort, updated_at = excluded.updated_at`,
		sql.Named("profile", LLMProfile),
		sql.Named("mode", settings.Mode),
		sql.Named("provider", settings.Provider),
		sql.Named("model", settings.Model),
		sql.Named("endpoint", settings.Endpoint),
		sql.Named("timeout_sec", settings.TimeoutSec),
		sql.Named("max_tokens", settings.MaxTokens),
		sql.Named("temperature", settings.Temperature),
		sql.Named("local_priority", boolToInt(settings.LocalPriority)),
		sql.Named("fallback", settings.Fallback),
		sql.Named("node_scope", settings.NodeScope),
		sql.Named("metrics_json", metrics),
		sql.Named("period", settings.Period),
		sql.Named("aggregate", settings.Aggregate),
		sql.Named("prompt", settings.Prompt),
		sql.Named("language", settings.Language),
		sql.Named("tone", settings.Tone),
		sql.Named("citations", boolToInt(settings.Citations)),
		sql.Named("reasoning_effort", settings.ReasoningEffort),
		sql.Named("embedding_provider", settings.Embedding.Provider),
		sql.Named("embedding_endpoint", settings.Embedding.Endpoint),
		sql.Named("embedding_model", settings.Embedding.Model),
		sql.Named("updated_at", nowMS()))
	if err != nil {
		return nil, err
	}
	return s.GetLLMSettings(ctx)
}

// Document は参照資料のメタ情報（本文を含まない一覧用）。
type Document struct {
	ID         int64
	Name       string
	Kind       string
	SourceURL  any
	SizeBytes  any
	Enabled    bool
	ChunkCount int64
	AddedAt    int64
	Error      any
}

// DocumentSource is safe to expose through the unauthenticated document list.
func DocumentSource(raw any) any {
	text, ok := raw.(string)
	if !ok {
		return nil
	}
	u, err := url.Parse(text)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil
	}
	u.User, u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = nil, "", "", "", false
	return u.String()
}

func DocumentName(name string) string {
	if !strings.HasPrefix(strings.ToLower(name), "https://") && !strings.HasPrefix(strings.ToLower(name), "http://") {
		return name
	}
	u, err := url.Parse(name)
	if err != nil || u.Hostname() == "" {
		return "URL の資料"
	}
	return u.Hostname()
}

// ListDocuments は資料の一覧（新しい順）。
func (s *Store) ListDocuments(ctx context.Context) ([]Document, error) {
	rows, err := s.queryRows(ctx,
		"SELECT id, name, kind, source_url, size_bytes, enabled, chunk_count, added_at, error "+
			"FROM documents ORDER BY added_at DESC, id DESC")
	if err != nil {
		return nil, err
	}
	out := make([]Document, 0, len(rows))
	for _, row := range rows {
		out = append(out, Document{
			ID:         intVal(row, "id", 0),
			Name:       DocumentName(strVal(row, "name")),
			Kind:       strVal(row, "kind"),
			SourceURL:  DocumentSource(row["source_url"]),
			SizeBytes:  row["size_bytes"],
			Enabled:    boolVal(row, "enabled"),
			ChunkCount: intVal(row, "chunk_count", 0),
			AddedAt:    intVal(row, "added_at", 0),
			Error:      row["error"],
		})
	}
	return out, nil
}

// GetDocument は資料を1件返す（本文込み）。
func (s *Store) GetDocument(ctx context.Context, docID int64) (Row, error) {
	rows, err := s.queryRows(ctx, "SELECT * FROM documents WHERE id = ?", docID)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// AddDocument は資料を追加する。同名・同種・同本文が既にあれば再利用する（冪等）。
//
// 戻り値は (document_id, created)。
func (s *Store) AddDocument(ctx context.Context, name, kind, content string, sourceURL any, sizeBytes any) (int64, bool, error) {
	// Check every revision in the INSERT itself so concurrent uploads cannot
	// both create a row for the same file. Keep different revisions distinct.
	var id int64
	err := s.db.QueryRowContext(ctx, `
        INSERT INTO documents (name, kind, source_url, content, size_bytes, enabled, chunk_count, added_at)
        SELECT ?1, ?2, ?3, ?4, ?5, 1, 0, ?6
        WHERE NOT EXISTS (SELECT 1 FROM documents WHERE name=?1 AND kind=?2 AND content=?4)
        RETURNING id`, name, kind, sourceURL, content, sizeBytes, nowMS()).Scan(&id)
	if err != sql.ErrNoRows {
		return id, err == nil, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT id FROM documents WHERE name=? AND kind=? AND content=? ORDER BY id LIMIT 1`, name, kind, content).Scan(&id)
	return id, false, err
}

// SetDocumentEnabled は資料の有効/無効を切り替える。
func (s *Store) SetDocumentEnabled(ctx context.Context, docID int64, enabled bool) (Row, error) {
	if _, err := s.db.ExecContext(ctx,
		"UPDATE documents SET enabled = ? WHERE id = ?", boolToInt(enabled), docID); err != nil {
		return nil, err
	}
	rows, err := s.queryRows(ctx,
		"SELECT id, name, kind, source_url, size_bytes, enabled, chunk_count, added_at "+
			"FROM documents WHERE id = ?", docID)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// DeleteDocument は資料とそのチャンクを削除する。
func (s *Store) DeleteDocument(ctx context.Context, docID int64) (bool, error) {
	if _, err := s.db.ExecContext(ctx,
		"DELETE FROM rag_chunks WHERE document_id = ?", docID); err != nil {
		return false, err
	}
	result, err := s.db.ExecContext(ctx, "DELETE FROM documents WHERE id = ?", docID)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected > 0, err
}

// SetDocumentError は資料のエラー欄を更新する。
func (s *Store) SetDocumentError(ctx context.Context, docID int64, message any) error {
	_, err := s.db.ExecContext(ctx,
		"UPDATE documents SET error = ? WHERE id = ?", message, docID)
	return err
}

// ChunkInput は保存するチャンク。
type ChunkInput struct {
	Page      int
	Seq       int
	Text      string
	Embedding []byte
	Dim       int
	Model     string
}

// ReplaceChunks は資料のチャンクを置き換える（1トランザクション）。
func (s *Store) ReplaceChunks(ctx context.Context, docID int64, chunks []ChunkInput) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"DELETE FROM rag_chunks WHERE document_id = ?", docID); err != nil {
		return 0, err
	}
	for _, chunk := range chunks {
		var dim any
		if chunk.Dim > 0 {
			dim = chunk.Dim
		}
		var model any
		if chunk.Model != "" {
			model = chunk.Model
		}
		var embedding any
		if len(chunk.Embedding) > 0 {
			embedding = chunk.Embedding
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO rag_chunks (document_id, seq, text, embedding, dim, model,pdf_page)
			VALUES (?, ?, ?, ?, ?, ?, NULLIF(?,0))`,
			docID, chunk.Seq, chunk.Text, embedding, dim, model, chunk.Page); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE documents SET chunk_count = ?, error = NULL WHERE id = ?",
		len(chunks), docID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(chunks), nil
}

// EnabledChunks は有効な資料のチャンクを返す（埋め込み込み）。
func (s *Store) EnabledChunks(ctx context.Context) ([]Row, error) {
	return s.queryRows(ctx, `
		SELECT c.id, c.document_id, c.seq, c.text, c.embedding, c.dim, c.model,
		       d.name AS document_name, d.kind AS document_kind
		  FROM rag_chunks c
		  JOIN documents d ON d.id = c.document_id
		 WHERE d.enabled = 1
		 ORDER BY c.document_id ASC, c.seq ASC`)
}

// floatVal は float64 を取り出す。
func floatVal(row Row, key string, def float64) float64 {
	if row == nil {
		return def
	}
	switch v := row[key].(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	}
	return def
}

// intVal / boolVal / strVal / jsonStrings は writes.go / queries.go の共通ヘルパを使う。
// （intVal は引数違いのものをここで定義する）

// intVal は整数を取り出す。
func intVal(row Row, key string, def int64) int64 {
	if row == nil {
		return def
	}
	switch v := row[key].(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	}
	return def
}

// boolVal は 0/1 を bool にする。
func boolVal(row Row, key string) bool {
	if row == nil {
		return false
	}
	switch v := row[key].(type) {
	case int64:
		return v != 0
	case bool:
		return v
	}
	return false
}

// jsonStrings keeps quoted punctuation and Unicode escapes intact.
func jsonStrings(raw string) []string {
	var items []string
	if json.Unmarshal([]byte(raw), &items) != nil || items == nil {
		return []string{}
	}
	return items
}
