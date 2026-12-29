package llm

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type policyTransport func(*http.Request) (*http.Response, error)

func TestReadResponseLimit(t *testing.T) {
	for _, data := range []string{"{}", "{} ", "{}  "} {
		body, err := ReadResponse(strings.NewReader(data), 3)
		if len(data) <= 3 && (err != nil || string(body) != data) {
			t.Fatal("valid response rejected")
		}
		if len(data) > 3 && (err == nil || body != nil) {
			t.Fatal("partial response accepted")
		}
	}
}

func (rt policyTransport) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }

func TestProviderOriginAppliesBeforeTransportAndToRedirects(t *testing.T) {
	t.Setenv("TANOKAMI_LLM_ORIGIN_CUSTOM", "https://gateway.example")
	for _, tc := range []struct {
		origin  string
		allowed bool
	}{
		{"https://gateway.example:443/v1", true}, {"http://gateway.example/v1", false},
		{"https://gateway.example:8443/v1", false}, {"https://second.example/v1", false},
	} {
		if (ValidateEndpoint("custom", tc.origin) == nil) != tc.allowed {
			t.Errorf("endpoint policy: %s", tc.origin)
		}
		req := httptest.NewRequest("GET", tc.origin+"/models", nil)
		req.RequestURI = ""
		req.Header.Set("Authorization", "Bearer fixture")
		calls := 0
		client := &http.Client{Transport: policyTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Hostname() != "gateway.example" {
				t.Fatal("unapproved request reached transport")
			}
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://second.example/"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		})}
		res, err := DoRequest(client, "custom", req)
		if tc.allowed {
			if err != nil || res.StatusCode != 302 || calls != 1 {
				t.Fatalf("redirect policy calls=%d err=%v", calls, err)
			}
			res.Body.Close()
		} else if err == nil || calls != 0 {
			t.Fatalf("unapproved origin used the transport: %s", tc.origin)
		}
	}
}
