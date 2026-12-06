package mcp

import "net/http"

// headerTransport 在每次 HTTP 请求发出前注入固定请求头。
type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t *headerTransport) RoundTrip(
	request *http.Request,
) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}

	// 不直接修改原始 request，避免重试或并发请求互相影响。
	cloned := request.Clone(request.Context())
	cloned.Header = request.Header.Clone()

	for name, value := range t.headers {
		cloned.Header.Set(name, value)
	}

	return base.RoundTrip(cloned)
}

func newHeaderHTTPClient(headers map[string]string) *http.Client {
	return &http.Client{
		Transport: &headerTransport{
			base:    http.DefaultTransport,
			headers: headers,
		},
	}
}
