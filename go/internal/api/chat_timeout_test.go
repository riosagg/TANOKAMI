package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type chatRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (w *chatRecorder) SetWriteDeadline(d time.Time) error {
	w.deadline = d
	return nil
}

type chatTransport func(*http.Request) (*http.Response, error)

func (f chatTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLMStudioChatDeadlines(t *testing.T) {
	server, db := newWriteServer(t)
	defer db.Close()
	for _, tc := range []struct {
		name, option string
		seconds      int
	}{
		{"assistant", "", 300},
		{"explicit", `,"timeout_sec":100`, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &chatRecorder{ResponseRecorder: httptest.NewRecorder()}
			server.LLM.HTTP.Transport = chatTransport(func(req *http.Request) (*http.Response, error) {
				d, ok := req.Context().Deadline()
				left := time.Until(d).Seconds()
				if !ok || left < float64(tc.seconds-2) || left > float64(tc.seconds) || !w.deadline.After(d) {
					t.Fatalf("unexpected inference/write deadlines: %v, %v", left, time.Until(w.deadline))
				}
				body := strings.NewReader(`{"choices":[{"message":{"content":"回答"}}]}`)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(body)}, nil
			})
			body := strings.NewReader(`{"question":"テスト","use_rag":false,"use_sensors":false` + tc.option + `}`)
			server.handlePostLLMChat(w, httptest.NewRequest("POST", "/api/v1/llm/chat", body))
			if w.Code != 200 || !strings.Contains(w.Body.String(), "回答") {
				t.Fatalf("response status %d", w.Code)
			}
		})
	}
}
