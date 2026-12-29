package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUnslothStudio(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("api-key") != "" {
			t.Error("unexpected auth header")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"idle","loaded":false},{"id":"loaded-model","loaded":true},{"id":"alias","loaded":true}]}`))
		case "/v1/chat/completions":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			effort, exists := body["reasoning_effort"]
			if body["model"] == "loaded-model" && exists {
				t.Error("Studio rejects reasoning_effort even for none")
			}
			if body["model"] == "lm-model" && effort != "none" {
				t.Error("LM Studio should retain its reasoning setting")
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"},"finish_reason":"stop"}]}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := New(nil)
	ctx := context.Background()
	url := server.URL + "/v1"
	for _, tc := range []struct {
		selected, want string
		available      bool
	}{
		{"", "loaded-model", true}, {"alias", "alias", true}, {"idle", "idle", false},
	} {
		result := client.HealthCheck(ctx, "unsloth", tc.selected, url, "unused", 5)
		if !result.OK || result.Model != tc.want || len(result.Models) != 2 || result.ModelAvailable == nil || *result.ModelAvailable != tc.available {
			t.Fatalf("unexpected discovery: %+v", result)
		}
	}
	for _, tc := range []struct{ provider, model, effort string }{
		{"unsloth", "loaded-model", "none"}, {"unsloth", "loaded-model", "high"}, {"lmstudio", "lm-model", "none"},
	} {
		result := client.Chat(ctx, ChatOptions{Provider: tc.provider, Model: tc.model, ReasoningEffort: tc.effort,
			Endpoint: url, Messages: []Message{{Role: "user", Content: "OK"}}, Timeout: 5, APIKey: "unused"})
		if !result.OK || result.Content != "OK" {
			t.Fatalf("unexpected chat response: %+v", result)
		}
	}
}

func TestUnslothNoLoadedModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Error("unexpected chat probe")
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"not-running","loaded":false}]}`))
	}))
	defer server.Close()
	result := New(nil).HealthCheck(context.Background(), "unsloth", "", server.URL+"/v1", "", 5)
	if result.OK || result.Error == "" {
		t.Fatal("missing load-model warning")
	}
	chat := New(nil).Chat(context.Background(), ChatOptions{Provider: "unsloth", Model: "not-running", Endpoint: server.URL + "/v1", Timeout: 5})
	if chat.OK || chat.Error == "" {
		t.Fatal("unloaded model must not receive measurements")
	}
	if ValidateEndpoint("unsloth", "http://192.0.2.1:8888/v1") == nil || ValidateEndpoint("unsloth", Meta("unsloth").Endpoint) != nil {
		t.Error("Unsloth Studio must use a loopback endpoint")
	}
}
