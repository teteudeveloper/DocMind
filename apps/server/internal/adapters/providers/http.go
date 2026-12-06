// Package providers holds the model adapters: OpenAI-compatible APIs (OpenAI, OpenRouter,
// OpenCode, Gemini and any other), Ollama, and two offline ones (hashing embeddings and an
// extractive LLM) for tests and demos.
package providers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"docmind/server/internal/domain"
)

// retryStatus are the HTTP statuses worth another attempt.
var retryStatus = map[int]bool{408: true, 409: true, 425: true, 429: true, 500: true, 502: true, 503: true, 504: true}

// HTTPClient sends JSON to one provider, with retries and domain errors.
type HTTPClient struct {
	Provider string
	BaseURL  string
	Headers  map[string]string
	Retries  int
	Backoff  time.Duration
	Client   *http.Client
}

// NewHTTPClient returns a client. timeout bounds a whole request, streaming included.
func NewHTTPClient(provider, baseURL string, headers map[string]string, timeout time.Duration, retries int) *HTTPClient {
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	return &HTTPClient{
		Provider: provider, BaseURL: strings.TrimRight(baseURL, "/"), Headers: headers,
		Retries: retries, Backoff: 500 * time.Millisecond, Client: &http.Client{Timeout: timeout},
	}
}

func (c *HTTPClient) errorFor(status int, body []byte) error {
	detail := string(body)
	if len(detail) > 300 {
		detail = detail[:300]
	}
	msg := fmt.Sprintf("%s returned HTTP %d: %s", c.Provider, status, detail)
	if status == 400 || status == 404 || status == 422 {
		return domain.InvalidArgument("%s", msg)
	}
	return domain.ProviderUnavailable("%s", msg)
}

func (c *HTTPClient) sleep(ctx context.Context, attempt int) error {
	d := time.Duration(float64(c.Backoff) * float64(int(1)<<attempt) * (0.5 + rand.Float64()))
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// do sends the request and returns a successful response; the caller closes its body. It retries
// only before the response starts.
func (c *HTTPClient) do(ctx context.Context, path string, payload any) (*http.Response, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, domain.InvalidArgument("Could not encode the request to %s: %v.", c.Provider, err)
	}
	var last error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
		if err != nil {
			return nil, domain.InvalidArgument("Invalid URL for %s: %v.", c.Provider, err)
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range c.Headers {
			req.Header.Set(k, v)
		}
		resp, err := c.Client.Do(req)
		switch {
		case err != nil:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			last = domain.ProviderUnavailable("%s is unreachable: %v", c.Provider, err)
		case resp.StatusCode < 400:
			return resp, nil
		default:
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			last = c.errorFor(resp.StatusCode, data)
			if !retryStatus[resp.StatusCode] {
				return nil, last
			}
		}
		if attempt < c.Retries {
			if err := c.sleep(ctx, attempt); err != nil {
				return nil, err
			}
		}
	}
	return nil, last
}

// PostJSON sends payload and decodes the JSON response into out.
func (c *HTTPClient) PostJSON(ctx context.Context, path string, payload, out any) error {
	resp, err := c.do(ctx, path, payload)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return domain.ProviderUnavailable("%s returned invalid JSON: %v", c.Provider, err)
	}
	return nil
}

// StreamLines sends payload and calls line for each response line. An error from line stops it.
func (c *HTTPClient) StreamLines(ctx context.Context, path string, payload any, line func(string) error) error {
	resp, err := c.do(ctx, path, payload)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	for sc.Scan() {
		if err := line(sc.Text()); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return domain.ProviderUnavailable("%s stream failed: %v", c.Provider, err)
	}
	return nil
}

// errStop ends a stream early without an error.
var errStop = errors.New("stop")

// ParseSSEData parses one "data: {...}" Server-Sent Events line into out. ok is false for other
// lines and for "[DONE]".
func ParseSSEData(line string, out any) (ok bool, err error) {
	data, found := strings.CutPrefix(line, "data:")
	if !found {
		return false, nil
	}
	data = strings.TrimSpace(data)
	if data == "" || data == "[DONE]" {
		return false, nil
	}
	if err := json.Unmarshal([]byte(data), out); err != nil {
		return false, err
	}
	return true, nil
}
