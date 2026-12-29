package llm

// LLM 接続層のテスト（外部通信なし。偽サーバを立てて検証する）。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newFakeServer は OpenAI 互換の偽サーバを立てる。
func newFakeServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Setenv("TANOKAMI_LLM_ORIGIN_CUSTOM", server.URL)
	t.Cleanup(server.Close)
	return server
}

// TestRequestHeaders は認証ヘッダの組み立てを確認する。
//
// **秘密情報の扱い**: キーは要求ヘッダにだけ載り、他のフィールドには漏れない。
func TestRequestHeaders(t *testing.T) {
	// ローカルはキーを送らない
	headers := RequestHeaders("lmstudio", "secret-key")
	if _, exists := headers["Authorization"]; exists {
		t.Fatal("ローカルに認証ヘッダが付いた")
	}

	// クラウドは Bearer
	headers = RequestHeaders("openai", "sk-test")
	if got := headers["Authorization"]; got != "Bearer sk-test" {
		t.Fatalf("Authorization = %q", got)
	}

	// Azure は api-key ヘッダ
	headers = RequestHeaders("azure", "az-key")
	if got := headers["api-key"]; got != "az-key" {
		t.Fatalf("api-key = %q", got)
	}

	// キーが空ならヘッダを付けない
	headers = RequestHeaders("openai", "")
	if _, exists := headers["Authorization"]; exists {
		t.Fatal("空キーで Authorization が付いた")
	}

	// User-Agent は常に付く
	if headers["User-Agent"] != UserAgent {
		t.Fatalf("User-Agent = %q", headers["User-Agent"])
	}
}

// TestHeadersDoNotLeakKey はキーが他のフィールドに漏れないことを確認する。
func TestHeadersDoNotLeakKey(t *testing.T) {
	const key = "super-secret-key"
	headers := RequestHeaders("openai", key)
	for name, value := range headers {
		if name == "Authorization" {
			continue
		}
		if strings.Contains(value, key) {
			t.Fatalf("キーが %s に漏れた: %q", name, value)
		}
	}
}

// TestChatSuccess は通常の応答を確認する。
func TestChatSuccess(t *testing.T) {
	var received map[string]any
	server := newFakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&received)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"回答です"},"finish_reason":"stop"}],
			"usage":{"total_tokens":10}}`))
	})

	client := New(nil)
	client.HTTP = server.Client()
	result := client.Chat(context.Background(), ChatOptions{
		Provider: "custom",
		Model:    "test-model",
		Messages: []Message{{Role: "user", Content: "こんにちは"}},
		Endpoint: server.URL,
		Timeout:  10,
	})
	if !result.OK {
		t.Fatalf("失敗: %s", result.Error)
	}
	if result.Content != "回答です" {
		t.Fatalf("content = %q", result.Content)
	}
	// 要求に model / messages / stream=false が入っている
	if received["model"] != "test-model" {
		t.Fatalf("model = %v", received["model"])
	}
	if received["stream"] != false {
		t.Fatalf("stream = %v, want false", received["stream"])
	}
}

// TestChatEmptyContentIsFailure は本文が空なら失敗として扱うことを確認する。
//
// 推論型モデルが思考でトークンを使い切ると本文が空になる。これを成功として
// 返すと画面に「空の回答」が出る。
func TestChatEmptyContentIsFailure(t *testing.T) {
	server := newFakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":""},"finish_reason":"length"}],
			"usage":{"completion_tokens_details":{"reasoning_tokens":2000}}}`))
	})
	client := New(nil)
	client.HTTP = server.Client()
	result := client.Chat(context.Background(), ChatOptions{
		Provider: "custom", Model: "m", Endpoint: server.URL, Timeout: 5,
		Messages:      []Message{{Role: "user", Content: "q"}},
		RetryOnLength: false,
	})
	if result.OK {
		t.Fatal("空の本文を成功として返した")
	}
	if result.Error == "" {
		t.Fatal("エラー理由が空")
	}
}

// TestChatHTTPError は HTTP エラーを日本語にすること を確認する。
func TestChatHTTPError(t *testing.T) {
	server := newFakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	})
	client := New(nil)
	client.HTTP = server.Client()
	result := client.Chat(context.Background(), ChatOptions{
		Provider: "custom", Model: "m", Endpoint: server.URL, Timeout: 5, APIKey: "bad",
		Messages: []Message{{Role: "user", Content: "q"}},
	})
	if result.OK {
		t.Fatal("401 を成功として返した")
	}
	// ヒントが付く（契約の利用者向け文言）
	if !strings.Contains(result.Error, "401") {
		t.Fatalf("エラーに status が無い: %q", result.Error)
	}
	if !strings.Contains(result.Error, "APIキー") {
		t.Fatalf("エラーにヒントが無い: %q", result.Error)
	}
}

// TestChatTimeout はタイムアウトを日本語で返すことを確認する。
func TestChatTimeout(t *testing.T) {
	server := newFakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		// 応答しない（context のタイムアウトで切れる）
		<-r.Context().Done()
	})
	client := New(nil)
	client.HTTP = server.Client()
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 即座にキャンセル（画面を閉じた状況）
	result := client.Chat(ctx, ChatOptions{
		Provider: "custom", Model: "m", Endpoint: server.URL, Timeout: 5,
		Messages: []Message{{Role: "user", Content: "q"}},
	})
	if result.OK {
		t.Fatal("キャンセルを成功として返した")
	}
	if result.Error == "" {
		t.Fatal("エラー理由が空")
	}
}

// TestErrorMessage は外部エラーの整形を確認する。
func TestErrorMessage(t *testing.T) {
	server := newFakeServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"sensitive-echo"}}`))
	})
	client := New(nil)
	client.HTTP = server.Client()
	_, _, err := client.ListModels(context.Background(), "custom", server.URL, "", 5)
	if err == nil || err.Error() != "HTTP 500" {
		t.Fatalf("unexpected model error: %v", err)
	}
	result := client.Chat(context.Background(), ChatOptions{Provider: "custom", Model: "test", Endpoint: server.URL, Timeout: 5})
	if result.OK || result.Error != "HTTP 500" {
		t.Fatalf("unexpected chat error: %q", result.Error)
	}
}

// TestHealthCheckUsesModels はモデル一覧が取れるときは chat を呼ばないことを確認する。
func TestHealthCheckUsesModels(t *testing.T) {
	chatCalled := false
	server := newFakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"test-model"}]}`))
			return
		}
		chatCalled = true
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	})
	client := New(nil)
	client.HTTP = server.Client()
	result := client.HealthCheck(context.Background(), "custom", "test-model", server.URL, "", 5)
	if !result.OK {
		t.Fatalf("失敗: %s", result.Error)
	}
	if result.Method != "models" {
		t.Fatalf("method = %q, want models", result.Method)
	}
	if chatCalled {
		t.Fatal("モデル一覧が取れたのに chat を呼んだ")
	}
	if result.ModelAvailable == nil || !*result.ModelAvailable {
		t.Fatal("model_available が正しくない")
	}
}

// TestHealthCheckFallsBackToChat は一覧が無いとき chat で確かめることを確認する。
func TestHealthCheckFallsBackToChat(t *testing.T) {
	server := newFakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	})
	client := New(nil)
	client.HTTP = server.Client()
	result := client.HealthCheck(context.Background(), "custom", "test-model", server.URL, "", 5)
	if !result.OK {
		t.Fatalf("失敗: %s", result.Error)
	}
	if result.Method != "chat" {
		t.Fatalf("method = %q, want chat", result.Method)
	}
}

// TestEmbeddingModelFor は埋め込みモデルの有無を確認する。
func TestEmbeddingModelFor(t *testing.T) {
	// Anthropic は埋め込みAPIを提供しない
	if model := EmbeddingModelFor("anthropic"); model != nil {
		t.Fatalf("anthropic に埋め込みモデルがある: %v", model)
	}
	// 他は定義されている
	for _, key := range []string{"openai", "google", "lmstudio", "ollama", "vllm"} {
		if model := EmbeddingModelFor(key); model == nil || *model == "" {
			t.Fatalf("%s に埋め込みモデルが無い", key)
		}
	}
}

// TestListProvidersCoversAll は全プロバイダーが一覧に出ることを確認する。
func TestListProvidersCoversAll(t *testing.T) {
	providers := ListProviders()
	if len(providers) != len(Providers) {
		t.Fatalf("providers = %d, want %d", len(providers), len(Providers))
	}
	for _, key := range ProviderOrder {
		if _, ok := providers[key]; !ok {
			t.Fatalf("%s が一覧に無い", key)
		}
	}
}
