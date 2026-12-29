// Package llm は LLM 接続層（OpenAI 互換 API を共通の入口にする）。
//
// Python 版 llm.py と同じ方針:
//   - ローカル（LM Studio / Ollama / vLLM）もクラウド（OpenAI / Anthropic / Google / Azure）も
//     同じ形で呼ぶ。
//   - 外部SDKは使わない（標準の net/http のみ）。
//
// **Python 版からの改善点**:
//   - `http.Client` を使い回す（接続プール）。Python 版は urllib で毎回接続を張っており、
//     「別クライアントが ESTABLISHED を保持していると LM Studio が応答しない」問題があった。
//   - `context.Context` を受け取り、**利用者がページを閉じたら LLM 呼び出しも止まる**
//     （Python 版はリクエスト中断を検知できない）。
//   - トークン上限での再試行を `context` の残り時間で打ち切る（全体の締切を守る）。
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// 定数（Python 版と同じ値）。
const (
	DefaultTimeout = 30
	MaxTimeout     = 120
	// ChatBudgetSec は資料検索・推論・再試行を含むチャット全体の上限。
	ChatBudgetSec = 300
	MaxTokensCap  = 8192
	// MaxLengthRetries はトークン上限で本文が出なかったときの再試行回数。
	MaxLengthRetries = 3
	// RecommendedMaxTokens / RecommendedTimeout は推論型モデル向けの最低予算。
	// 文脈2,000文字・思考2,000トークン程度を消費するため、これを下回ると本文が空になる。
	RecommendedMaxTokens = 4096
	RecommendedTimeout   = 90
	UserAgent            = "TANOKAMI-SoilAPI/1.0"
)

// ReasoningEfforts は reasoning_effort の選択肢。
var ReasoningEfforts = []string{"none", "low", "medium", "high"}

// Provider はプロバイダー定義。
type Provider struct {
	Key            string
	Mode           string // cloud / local / custom
	Label          string
	Endpoint       string
	ChatPath       string
	Models         []string
	Auth           bool
	AuthHeader     string
	AuthPrefix     string
	EmbeddingModel *string // nil = 埋め込みAPIを提供しない（Anthropic など）
	Docs           string
}

// Providers はプロバイダー定義（順序は Python 版と同じ）。
//
// 埋め込みモデル名は各社の公開仕様にもとづく既定値。
// **クラウドは API キーが無いため実通信での検証は未実施**（契約にも明記）。
var Providers = map[string]Provider{
	"openai": {
		Key: "openai", Mode: "cloud", Label: "OpenAI",
		Endpoint: "https://api.openai.com/v1", ChatPath: "/chat/completions",
		Models:     []string{"gpt-5.1", "gpt-5-mini", "gpt-4.1", "gpt-4o-mini"},
		Auth:       true,
		AuthHeader: "Authorization", AuthPrefix: "Bearer ",
		EmbeddingModel: strPtr("text-embedding-3-small"),
		Docs:           "https://platform.openai.com/docs/api-reference/chat",
	},
	"anthropic": {
		Key: "anthropic", Mode: "cloud", Label: "Anthropic",
		Endpoint: "https://api.anthropic.com/v1", ChatPath: "/chat/completions",
		Models:     []string{"claude-sonnet-4-5", "claude-haiku-4-5"},
		Auth:       true,
		AuthHeader: "Authorization", AuthPrefix: "Bearer ",
		EmbeddingModel: nil, // 埋め込みAPIを提供しない → キーワード検索へ
		Docs:           "https://docs.anthropic.com/en/api/openai-sdk",
	},
	"google": {
		Key: "google", Mode: "cloud", Label: "Google Gemini",
		Endpoint:   "https://generativelanguage.googleapis.com/v1beta/openai",
		ChatPath:   "/chat/completions",
		Models:     []string{"gemini-2.5-pro", "gemini-2.5-flash"},
		Auth:       true,
		AuthHeader: "Authorization", AuthPrefix: "Bearer ",
		EmbeddingModel: strPtr("gemini-embedding-001"),
		Docs:           "https://ai.google.dev/gemini-api/docs/openai",
	},
	"azure": {
		Key: "azure", Mode: "cloud", Label: "Azure OpenAI",
		Endpoint:   "https://your-resource.openai.azure.com/openai/deployments/your-deployment",
		ChatPath:   "/chat/completions?api-version=2024-10-21",
		Models:     []string{"gpt-5.1", "gpt-4.1"},
		Auth:       true,
		AuthHeader: "api-key", AuthPrefix: "",
		EmbeddingModel: strPtr("text-embedding-3-small"),
		Docs:           "https://learn.microsoft.com/azure/ai-services/openai/reference",
	},
	"ollama": {
		Key: "ollama", Mode: "local", Label: "Ollama",
		Endpoint: "http://localhost:11434/v1", ChatPath: "/chat/completions",
		Models:     []string{"llama3.3:70b", "qwen2.5:32b"},
		Auth:       false,
		AuthHeader: "Authorization", AuthPrefix: "Bearer ",
		EmbeddingModel: strPtr("nomic-embed-text"),
	},
	"lmstudio": {
		Key: "lmstudio", Mode: "local", Label: "LM Studio",
		Endpoint: "http://localhost:1234/v1", ChatPath: "/chat/completions",
		Models:     []string{"ternary-bonsai-2.5-27b"},
		Auth:       false,
		AuthHeader: "Authorization", AuthPrefix: "Bearer ",
		EmbeddingModel: strPtr("text-embedding-nomic-embed-text-v1.5"),
	},
	"unsloth": {
		Key: "unsloth", Mode: "local", Label: "Unsloth Studio",
		Endpoint: "http://127.0.0.1:8888/v1", ChatPath: "/chat/completions",
		Models: []string{}, Auth: false,
	},
	"vllm": {
		Key: "vllm", Mode: "local", Label: "vLLM",
		Endpoint: "http://localhost:8000/v1", ChatPath: "/chat/completions",
		Models:     []string{"Qwen2.5-32B-Instruct"},
		Auth:       false,
		AuthHeader: "Authorization", AuthPrefix: "Bearer ",
		EmbeddingModel: strPtr("intfloat/multilingual-e5-small"),
	},
	"custom": {
		Key: "custom", Mode: "custom", Label: "OpenAI互換",
		Endpoint: "", ChatPath: "/chat/completions",
		Models:     []string{"custom-model"},
		Auth:       true,
		AuthHeader: "Authorization", AuthPrefix: "Bearer ",
		EmbeddingModel: strPtr("text-embedding-nomic-embed-text-v1.5"),
	},
}

// ProviderOrder は画面のプルダウン順。
var ProviderOrder = []string{
	"openai", "anthropic", "google", "azure",
	"ollama", "lmstudio", "unsloth", "vllm", "custom",
}

func strPtr(text string) *string { return &text }

// Meta はプロバイダー定義を返す（未知のキーは custom）。
func Meta(key string) Provider {
	if provider, ok := Providers[key]; ok {
		return provider
	}
	return Providers["custom"]
}

// ProviderInfo は画面のプルダウン用の情報。
type ProviderInfo struct {
	Key            string   `json:"key"`
	Mode           string   `json:"mode"`
	Label          string   `json:"label"`
	Endpoint       string   `json:"endpoint"`
	Models         []string `json:"models"`
	Auth           bool     `json:"auth"`
	EmbeddingModel *string  `json:"embedding_model"`
}

// ListProviders は画面のプルダウン用の一覧を返す。
func ListProviders() map[string]ProviderInfo {
	out := make(map[string]ProviderInfo, len(Providers))
	for _, key := range ProviderOrder {
		provider := Providers[key]
		out[key] = ProviderInfo{
			Key:            provider.Key,
			Mode:           provider.Mode,
			Label:          provider.Label,
			Endpoint:       provider.Endpoint,
			Models:         provider.Models,
			Auth:           provider.Auth,
			EmbeddingModel: provider.EmbeddingModel,
		}
	}
	return out
}

// EmbeddingModelFor はそのプロバイダーで埋め込みに使うモデル名。
// nil は「埋め込みを使わない」（キーワード検索にフォールバック）。
func EmbeddingModelFor(provider string) *string {
	return Meta(provider).EmbeddingModel
}

// RequestHeaders は接続先へ送るヘッダを作る。
//
// 認証が必要なプロバイダーにだけキーを付ける。RAG の埋め込みでも共用する。
//
// **改善点**: Python 版はキーが空文字のときヘッダを付けないが、
// ここでは `apiKey == ""` も未設定として扱う（空の Authorization を送らない）。
func RequestHeaders(provider string, apiKey string) map[string]string {
	info := Meta(provider)
	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
		"User-Agent":   UserAgent,
	}
	if apiKey != "" && info.Auth {
		name := info.AuthHeader
		if name == "" {
			name = "Authorization"
		}
		headers[name] = info.AuthPrefix + apiKey
	}
	return headers
}

// Client は LLM 接続を担う。
//
// `http.Client` を共有して接続を使い回す（Python 版の urllib は毎回接続を張っていた）。
type Client struct {
	HTTP *http.Client
	// KeyFor はプロバイダーの API キーを返す（環境変数から読む。DB・応答には保存しない）。
	KeyFor func(provider string) string
}

// New は Client を作る。
func New(keyFor func(provider string) string) *Client {
	transport := &http.Transport{
		// ローカル推論サーバは同時接続を嫌うことがあるので控えめにする
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     60 * time.Second,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		// 応答を読み切らずに閉じても接続を壊さない
		DisableCompression: false,
	}
	return &Client{
		HTTP:   &http.Client{Transport: transport},
		KeyFor: keyFor,
	}
}

func keyFor(string) string { return "" }

// --- チャット ---

// Message は会話の1発話。
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatOptions は chat の入力。
type ChatOptions struct {
	Provider        string
	Model           string
	Messages        []Message
	APIKey          string
	Endpoint        string
	Timeout         int
	MaxTokens       int
	Temperature     float64
	ReasoningEffort string
	RetryOnLength   bool
}

// ChatResult は chat の結果。
type ChatResult struct {
	OK           bool           `json:"ok"`
	Content      string         `json:"content"`
	Reasoning    *string        `json:"reasoning"`
	LatencyMS    int64          `json:"latency_ms"`
	Usage        map[string]any `json:"usage"`
	FinishReason *string        `json:"finish_reason"`
	Error        string         `json:"error,omitempty"`
	Provider     string         `json:"provider"`
	Model        string         `json:"model"`
}

// Chat はチャット補完を呼ぶ。
//
// 推論モデルは思考でトークンを使い切ると本文が空のまま finish_reason="length" で返る。
// その場合は max_tokens を広げて再試行する（画面に「空の回答」を出さないため）。
//
// **改善点**: 全体の締切（deadline）を最初に決め、再試行を含めてその中で収める。
// Python 版も同様の構造だが、ここでは context の残り時間も尊重する。
func (c *Client) Chat(ctx context.Context, opts ChatOptions) ChatResult {
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	limit := MaxTimeout
	if opts.Provider == "lmstudio" || opts.Provider == "unsloth" {
		limit = ChatBudgetSec
	}
	opts.Timeout = min(opts.Timeout, limit)
	if opts.ReasoningEffort == "" {
		opts.ReasoningEffort = "none"
	}
	tokens := opts.MaxTokens
	if tokens <= 0 {
		tokens = 2048
	}
	// 推論型モデルは本文の前に思考トークンを消費する。小さい予算から始めると
	// 毎回 length で打ち切られるため、最初から十分な予算を確保する。
	floor := 2048
	switch opts.ReasoningEffort {
	case "none":
		floor = 512
	case "high":
		floor = 3072
	}
	if tokens < floor {
		tokens = floor
	}
	if tokens > MaxTokensCap {
		tokens = MaxTokensCap
	}

	perAttempt := opts.Timeout
	if opts.RetryOnLength && perAttempt < 60 {
		perAttempt = 60
	}
	deadline := time.Now().Add(time.Duration(perAttempt) * time.Second * (MaxLengthRetries + 1))

	for attempt := 0; ; attempt++ {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return ChatResult{
				OK: false, Provider: opts.Provider, Model: opts.Model,
				Error: "推論に時間がかかりすぎて応答を取得できませんでした。",
			}
		}
		timeout := perAttempt
		if left := int(remaining / time.Second); left < timeout {
			timeout = left
		}
		if timeout < 5 {
			timeout = 5
		}
		// A local Studio server may have switched models since the settings
		// were saved. Never substitute a different model for the selected one.
		if opts.Provider == "unsloth" {
			models, elapsed, err := c.ListModels(ctx, opts.Provider, opts.Endpoint, "", min(timeout, 8))
			if err != nil || !contains(models, opts.Model) {
				message := "選択中のモデルが読み込まれていません。Unsloth Studio で読み込むか、LLM設定でモデルを選び直してください。"
				if err != nil {
					message = "Unsloth Studio のモデル一覧を取得できません。サーバーを起動し、LLM設定で接続先を確認してください。"
				}
				return ChatResult{Provider: opts.Provider, Model: opts.Model, Error: message, LatencyMS: elapsed}
			}
		}
		result := c.chatOnce(ctx, opts, timeout, tokens)
		if result.OK || !opts.RetryOnLength {
			return result
		}
		burned := reasoningTokens(result.Usage) > 0
		finish := ""
		if result.FinishReason != nil {
			finish = *result.FinishReason
		}
		// 思考でトークンを使い切った場合だけ、予算を倍にして再試行する
		if finish == "length" && burned && tokens < MaxTokensCap && attempt < MaxLengthRetries {
			tokens *= 2
			if tokens > MaxTokensCap {
				tokens = MaxTokensCap
			}
			continue
		}
		return result
	}
}

// reasoningTokens は usage から思考トークン数を取り出す。
func reasoningTokens(usage map[string]any) float64 {
	if usage == nil {
		return 0
	}
	details, ok := usage["completion_tokens_details"].(map[string]any)
	if !ok {
		return 0
	}
	switch v := details["reasoning_tokens"].(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	}
	return 0
}

// chatOnce は1回だけ呼ぶ。
func (c *Client) chatOnce(ctx context.Context, opts ChatOptions, timeout, maxTokens int) ChatResult {
	info := Meta(opts.Provider)
	base := strings.TrimRight(firstNonEmpty(opts.Endpoint, info.Endpoint), "/")
	result := ChatResult{Provider: opts.Provider, Model: opts.Model}
	if base == "" {
		result.Error = "エンドポイントが未設定です。"
		return result
	}

	messages := make([]Message, len(opts.Messages))
	copy(messages, opts.Messages)
	body := map[string]any{
		"model":       opts.Model,
		"messages":    messages,
		"temperature": opts.Temperature,
		"max_tokens":  maxTokens,
		"stream":      false,
	}
	// Unsloth Studio の一部のモデルは none でも HTTP 500 を返す。推論設定は Studio に任せる。
	if opts.Provider != "unsloth" && opts.ReasoningEffort != "" {
		// LM Studio / llama.cpp 系は reasoning_effort で思考の深さを制御できる
		// （実測: 同一プロンプトで 35秒 → 9秒）。
		body["reasoning_effort"] = opts.ReasoningEffort
	}

	started := time.Now()
	if err := ValidateEndpoint(opts.Provider, base); err != nil {
		result.Error = err.Error()
		return result
	}
	payload, status, err := c.postJSON(ctx, opts.Provider, base+info.ChatPath,
		body, RequestHeaders(opts.Provider, opts.APIKey), timeout)
	result.LatencyMS = time.Since(started).Milliseconds()
	if err != nil {
		result.Error = c.transportError(err, timeout)
		return result
	}
	if status >= 400 {
		result.Error = ErrorMessage(status)
		return result
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage map[string]any `json:"usage"`
	}
	if err := json.Unmarshal(payload, &parsed); err != nil {
		result.Error = "応答を JSON として解釈できませんでした。"
		return result
	}
	result.Usage = parsed.Usage
	if len(parsed.Choices) > 0 {
		choice := parsed.Choices[0]
		result.Content = choice.Message.Content
		if choice.Message.ReasoningContent != "" {
			reasoning := choice.Message.ReasoningContent
			result.Reasoning = &reasoning
		}
		if choice.FinishReason != "" {
			finish := choice.FinishReason
			result.FinishReason = &finish
		}
	}
	result.OK = result.Content != ""
	if !result.OK {
		result.Error = "応答が空でした。"
	}
	return result
}

// transportError はネットワーク系のエラーを日本語にする。
func (c *Client) transportError(err error, timeout int) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Sprintf("%d秒以内に応答がありませんでした。", timeout)
	}
	if errors.Is(err, context.Canceled) {
		return "要求が中断されました（画面を閉じた可能性があります）。"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Sprintf("%d秒以内に応答がありませんでした。", timeout)
	}
	return "接続できませんでした。設定と接続先の状態を確認してください。"
}

// --- モデル一覧・接続テスト ---

// ListModels は接続先が公開しているモデル一覧を取る。
func (c *Client) ListModels(ctx context.Context, provider, endpoint, apiKey string, timeout int) ([]string, int64, error) {
	info := Meta(provider)
	base := strings.TrimRight(firstNonEmpty(endpoint, info.Endpoint), "/")
	if base == "" {
		return nil, 0, errors.New("エンドポイントが未設定です。")
	}
	if timeout <= 0 || timeout > MaxTimeout {
		timeout = 10
	}
	started := time.Now()
	if err := ValidateEndpoint(provider, base); err != nil {
		return nil, 0, err
	}
	payload, status, err := c.getJSON(ctx, provider, base+"/models",
		RequestHeaders(provider, apiKey), timeout)
	latency := time.Since(started).Milliseconds()
	if err != nil {
		return nil, latency, errors.New(c.transportError(err, timeout))
	}
	if status >= 400 {
		return nil, latency, errors.New(ErrorMessage(status))
	}
	var parsed struct {
		Data []struct {
			ID     string          `json:"id"`
			Loaded json.RawMessage `json:"loaded"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return nil, latency, errors.New("モデル一覧を解釈できませんでした。")
	}
	models := make([]string, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		// Studio にはダウンロード済みで未起動のモデルも含まれる。
		if provider == "unsloth" && string(item.Loaded) == "false" {
			continue
		}
		if item.ID != "" {
			models = append(models, item.ID)
		}
	}
	return models, latency, nil
}

// HealthResult は接続テストの結果。
type HealthResult struct {
	OK             bool     `json:"ok"`
	LatencyMS      int64    `json:"latency_ms"`
	Models         []string `json:"models"`
	ModelAvailable *bool    `json:"model_available"`
	Error          string   `json:"error,omitempty"`
	Method         string   `json:"method"`
	Provider       string   `json:"provider"`
	Model          string   `json:"model"`
}

// HealthCheck はモデル一覧を確認する。Unsloth 以外では一覧取得に失敗したら最小のチャットを試す。
func (c *Client) HealthCheck(ctx context.Context, provider, model, endpoint, apiKey string, timeout int) HealthResult {
	result := HealthResult{Provider: provider, Model: model, Models: []string{}}
	models, latency, err := c.ListModels(ctx, provider, endpoint, apiKey, timeout)
	if provider == "unsloth" {
		result.Method, result.LatencyMS = "models", latency
		if err != nil {
			result.Error = err.Error()
			return result
		}
		if len(models) == 0 {
			result.Error = "Unsloth Studio でモデルを読み込んでから、もう一度接続テストを実行してください。"
			return result
		}
		if model == "" {
			model = models[0]
			result.Model = model
		}
	}
	if err == nil {
		result.OK = true
		result.LatencyMS = latency
		result.Models = models
		result.Method = "models"
		if len(models) > 0 {
			available := contains(models, model)
			result.ModelAvailable = &available
		}
		return result
	}
	// 一覧を公開していないエンドポイント（Azure 等）は短いチャットで確かめる
	probeTimeout := timeout
	if probeTimeout < 10 {
		probeTimeout = 10
	}
	probe := c.Chat(ctx, ChatOptions{
		Provider:    provider,
		Model:       model,
		Messages:    []Message{{Role: "user", Content: "接続確認です。「OK」とだけ返してください。"}},
		APIKey:      apiKey,
		Endpoint:    endpoint,
		Timeout:     probeTimeout,
		MaxTokens:   16,
		Temperature: 0,
	})
	result.Method = "chat"
	result.LatencyMS = probe.LatencyMS
	if probe.OK {
		result.OK = true
		available := true
		result.ModelAvailable = &available
		return result
	}
	result.Error = probe.Error
	if result.Error == "" {
		result.Error = "接続できませんでした。"
	}
	result.Models = models
	return result
}

// --- HTTP 補助 ---

// postJSON は JSON を POST して (body, status, error) を返す。
func (c *Client) postJSON(ctx context.Context, provider, url string, body any, headers map[string]string, timeout int) ([]byte, int, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, 0, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return nil, 0, err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	return c.do(provider, req)
}

// getJSON は GET する。
func (c *Client) getJSON(ctx context.Context, provider, url string, headers map[string]string, timeout int) ([]byte, int, error) {
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	return c.do(provider, req)
}

func (c *Client) do(provider string, req *http.Request) ([]byte, int, error) {
	res, err := DoRequest(c.HTTP, provider, req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return nil, 0, errors.New("LLM 接続先のリダイレクトを拒否しました。")
	}
	// Error responses can echo prompts, local paths or credentials. Do not
	// retain or forward them, including errors from a local model server.
	if res.StatusCode >= 400 {
		return nil, res.StatusCode, nil
	}
	body, err := ReadResponse(res.Body, 8<<20)
	return body, res.StatusCode, err
}

// ReadResponse は上限を超えた応答を途中までの JSON として採用しない。
func ReadResponse(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, errors.New("接続先の応答が上限を超えました。")
	}
	return body, nil
}

// ErrorMessage は外部 API のエラーを、画面に出せる日本語の短い文にする。
func ErrorMessage(status int) string {
	hint := map[int]string{
		401: "APIキーが正しくない可能性があります。",
		403: "このキーではこのモデルを利用できません。",
		404: "エンドポイントまたはモデル名が見つかりません。",
		429: "レート制限または残量不足です。",
	}[status]
	message := fmt.Sprintf("HTTP %d", status)
	if hint != "" {
		message += "（" + hint + "）"
	}
	return message
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
