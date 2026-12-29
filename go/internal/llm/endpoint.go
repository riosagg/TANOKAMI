package llm

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

var errEndpoint = errors.New("endpoint: このプロバイダーに許可された接続先を指定してください。")

// ValidateEndpoint also applies to endpoints loaded from a database created by an older version.
func ValidateEndpoint(provider, endpoint string) error {
	info, ok := Providers[provider]
	if !ok {
		return errEndpoint
	}
	if endpoint == "" {
		endpoint = info.Endpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return errEndpoint
	}
	return validateDestination(provider, u)
}

func validateDestination(provider string, u *url.URL) error {
	info, ok := Providers[provider]
	if !ok || u.Hostname() == "" || u.User != nil || u.Opaque != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return errEndpoint
	}
	if provider == "unsloth" && !strings.EqualFold(u.Hostname(), "localhost") && !net.ParseIP(u.Hostname()).IsLoopback() {
		return errors.New("Unsloth Studio はこのPCの 127.0.0.1 または localhost を指定してください。")
	}
	if !info.Auth {
		return nil
	}
	origin := os.Getenv("TANOKAMI_LLM_ORIGIN_" + strings.ToUpper(provider))
	if origin == "" && provider != "azure" && provider != "custom" {
		origin = info.Endpoint
	}
	allowed, err := url.Parse(origin)
	if err != nil || allowed.Scheme != "https" || allowed.Hostname() == "" || allowed.User != nil ||
		allowed.RawQuery != "" || allowed.Fragment != "" || u.Scheme != "https" {
		return errEndpoint
	}
	address := func(target *url.URL) string {
		port := target.Port()
		if port == "" {
			port = "443"
		}
		return net.JoinHostPort(strings.ToLower(target.Hostname()), port)
	}
	if address(u) != address(allowed) {
		return errEndpoint
	}
	return nil
}

// DoRequest is the shared outbound boundary for chat, model discovery and embeddings.
func DoRequest(client *http.Client, provider string, req *http.Request) (*http.Response, error) {
	if err := validateDestination(provider, req.URL); err != nil {
		return nil, err
	}
	if !Meta(provider).Auth {
		req.Header.Del("Authorization")
		req.Header.Del("api-key")
	}
	outbound := &http.Client{
		Transport:     client.Transport,
		Timeout:       client.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return outbound.Do(req)
}
