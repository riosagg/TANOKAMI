package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"tanokami/internal/store"
)

func TestHybridSelectionAndIndependentProviders(t *testing.T) {
	s, db := newWriteServer(t)
	defer db.Close()
	ctx := context.Background()
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	for _, key := range []string{"TANOKAMI_ADMIN_KEY", "TANOKAMI_API_KEY", "TANOKAMI_DEVICE_KEY_HASHES"} {
		t.Setenv(key, "")
	}
	if err := s.Store.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	handler := s.Routes()
	post := func(path, body string, want int) {
		t.Helper()
		status, resp := doRequest(t, handler, "POST", "/api/v1/llm/"+path, body, nil)
		if status != want {
			t.Fatalf("%s: %d %.160s", path, status, resp)
		}
	}
	calls := 0
	fail := false
	s.Embedder.HTTP.Transport = chatTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "http://127.0.0.1:1234/v1/embeddings" || r.Header.Get("Authorization") != "" {
			t.Fatal("wrong embedding endpoint or key")
		}
		if fail {
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		var body struct {
			Input []string
			Model string
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || !strings.HasPrefix(body.Model, "emb-") {
			t.Fatal(body)
		}
		data := []map[string]any{}
		for i, item := range body.Input {
			v := []float32{1, 0}
			if strings.Contains(item, "記録用") {
				v = []float32{0, 1}
			}
			data = append([]map[string]any{{"index": i, "embedding": v}}, data...)
		}
		b, _ := json.Marshal(map[string]any{"data": data})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})
	const e = `{"embedding":{"provider":"lmstudio","model":"emb-a","endpoint":"http://127.0.0.1:1234/v1"}}`
	for _, bad := range []string{"http://example.org/v1", "http://user:pass@localhost/v1", "https://example.org/v1", "http://localhost/v1?key=bad"} {
		post("config", strings.Replace(e, "http://127.0.0.1:1234/v1", bad, 1), 422)
	}
	post("config", e, 200)
	post("test", e, 200)
	post("documents", `{"name":"資料1","text":"水やりの記録用"}`, 200)
	post("documents", `{"name":"資料2","text":"灌水時期の目安"}`, 200)
	post("config", `{"provider":"unsloth","model":"reply-b","mode":"local"}`, 200)
	cfg := s.loadLLMSettings(ctx)
	if cfg.Embedding.Model != "emb-a" || cfg.Provider != "unsloth" || calls != 3 {
		t.Fatal("answer change altered index")
	}
	var docs []int64
	rows, err := s.Store.ListDocuments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range rows {
		docs = append(docs, d.ID)
	}
	if len(docs) != 2 {
		t.Fatal("missing documents")
	}
	search := func(c *consultation, method string) searchResult {
		t.Helper()
		result, err := s.searchContext(ctx, c, "水やり", cfg, 4)
		if err != nil || result.Method != method {
			t.Fatalf("%s %s %v", result.Method, result.Note, err)
		}
		return result
	}
	for _, c := range []*consultation{nil, {Mode: "auto", IDs: docs}} {
		result := search(c, "hybrid")
		if len(result.Refs) != 2 || !strings.Contains(result.Block, "灌水") || !strings.Contains(result.Block, "記録用") {
			t.Fatal(result)
		}
	}
	c := &consultation{Mode: "manual", IDs: docs[:1]}
	if len(search(c, "hybrid").Refs) != 1 {
		t.Fatal("manual selection leaked")
	}
	fail = true
	if r := search(nil, "keyword"); len(r.Refs) != 1 || r.Note == "" {
		t.Fatal(r)
	}
	post("reindex", "{}", 200)
	fail = false
	search(nil, "hybrid")
	before := calls
	post("config", strings.Replace(e, "emb-a", "emb-b", 1), 200)
	cfg = s.loadLLMSettings(ctx)
	if r := search(nil, "keyword"); calls != before || len(r.Refs) != 1 || r.Note == "" {
		t.Fatal("stale index used")
	}
	post("reindex", "{}", 200)
	search(nil, "hybrid")
	before = calls
	cfg.Embedding = store.EmbeddingSettings{Provider: "lmstudio", Endpoint: "https://example.org/v1", Model: "emb-b"}
	search(c, "keyword")
	if calls != before {
		t.Fatal("external request without consent")
	}
	cfg = s.loadLLMSettings(ctx)
	file, err := parseConsultation(map[string]any{"mode": "off", "attachments": []any{map[string]string{"name": "test.txt", "text": "灌水マニュアル"}}})
	if err != nil {
		t.Fatal(err)
	}
	if r := search(file, "hybrid"); len(r.Refs) != 1 || r.Refs[0]["method"] != "vector" {
		t.Fatal(r)
	}
	post("config", `{"embedding":{"provider":"off"}}`, 200)
	cfg = s.loadLLMSettings(ctx)
	before = calls
	search(nil, "keyword")
	if calls != before {
		t.Fatal("off must not send")
	}
}

func TestPDFRegistrationAndAttachment(t *testing.T) {
	s, db := newWriteServer(t)
	defer db.Close()
	ctx := context.Background()
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	for _, key := range []string{"TANOKAMI_ADMIN_KEY", "TANOKAMI_API_KEY", "TANOKAMI_DEVICE_KEY_HASHES"} {
		t.Setenv(key, "")
	}
	if err := s.Store.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	handler := s.Routes()
	post := func(path, body string, want int) {
		t.Helper()
		status, resp := doRequest(t, handler, "POST", "/api/v1/llm/"+path, body, nil)
		if status != want {
			t.Fatalf("%s: %d %.160s", path, status, resp)
		}
	}
	post("config", `{"embedding":{"provider":"off"}}`, 200)
	post("documents", `{"kind":"pdf","name":"資料.pdf","text":"\f水やりの確認事項\f低温","pages":2}`, 422)
	post("documents", `{"kind":"pdf","name":"資料.pdf","text":"\f水やりの確認事項\f低温","pages":3}`, 200)
	const revised = `{"kind":"pdf","name":"資料.pdf","text":"改訂版","pages":1}`
	post("documents", revised, 200)
	docs, err := s.Store.ListDocuments(ctx)
	if err != nil || len(docs) != 2 {
		t.Fatal(err, len(docs))
	}
	for _, doc := range docs {
		row, err := s.Store.GetDocument(ctx, doc.ID)
		if err != nil {
			t.Fatal(err)
		}
		if strVal(row, "content") != "改訂版" {
			continue
		}
		if _, err := s.Store.SetDocumentEnabled(ctx, doc.ID, false); err != nil {
			t.Fatal(err)
		}
	}
	code, body := doRequest(t, handler, "POST", "/api/v1/llm/documents", revised, nil)
	var duplicate struct {
		Created  bool
		Document struct {
			Enabled, Embedded bool
			Chunks            int
		}
	}
	if code != 200 || json.Unmarshal(body, &duplicate) != nil || duplicate.Created || duplicate.Document.Enabled || duplicate.Document.Embedded || duplicate.Document.Chunks != 1 {
		t.Errorf("unexpected duplicate state: %d %.240s", code, body)
	}
	id, _, err := s.Store.AddDocument(ctx, "途中.pdf", "pdf", "途中の資料", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	post("documents", `{"name":"途中.pdf","kind":"pdf","text":"途中の資料","pages":1}`, 200)
	if row, err := s.Store.GetDocument(ctx, id); err != nil || intVal(row, "chunk_count", 0) != 1 {
		t.Fatal("missing index after retry", err)
	}
	if _, err := s.Store.DeleteDocument(ctx, id); err != nil {
		t.Fatal(err)
	}
	if docs, err := s.Store.ListDocuments(ctx); err != nil || len(docs) != 2 {
		t.Errorf("same revision added twice: count=%d, err=%v", len(docs), err)
	}
	post("documents", `{"kind":"pdf","name":"数.pdf","text":"資料","pages":1.5}`, 422)
	post("documents", `{"kind":"pdf","name":"型.pdf","text":true,"pages":1}`, 422)
	cfg := s.loadLLMSettings(ctx)
	file, err := parseConsultation(map[string]any{"mode": "off", "attachments": []any{map[string]any{"name": "試験.pdf", "text": "\f水やりの方法\f", "pages": 3}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, attached := range []bool{false, true} {
		source := file
		if !attached {
			source = nil
		}
		result, err := s.searchContext(ctx, source, "水やり", cfg, 4)
		if err != nil || len(result.Refs) != 1 || result.Refs[0]["page"] != 2 || !strings.Contains(result.Block, "PDFページ") {
			t.Fatalf("%v: %+v", err, result)
		}
		if strings.Contains(result.Block, "試験.pdf") != attached {
			t.Fatal(result.Block)
		}
	}
}
