package providers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
)

func joinURL(base *url.URL, relPath string) string {
	if base == nil {
		return relPath
	}
	clone := *base
	clone.Path = path.Join(clone.Path, strings.TrimPrefix(relPath, "/"))
	return clone.String()
}

func sendJSON(ctx context.Context, client *http.Client, method string, endpoint string, headers map[string]string, body any) (*http.Response, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return resp, nil
}

func decodeJSONResponse(resp *http.Response, out any) error {
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func streamSSE(body io.ReadCloser, decode func([]byte) (StreamEvent, error)) <-chan StreamEvent {
	out := make(chan StreamEvent)

	go func() {
		defer close(out)
		defer body.Close()

		scanner := bufio.NewScanner(body)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || !strings.HasPrefix(line, "data:") {
				continue
			}

			payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if payload == "[DONE]" {
				out <- StreamEvent{Done: true}
				return
			}

			event, err := decode([]byte(payload))
			if err != nil {
				out <- StreamEvent{Err: err}
				return
			}
			out <- event
		}

		if err := scanner.Err(); err != nil {
			out <- StreamEvent{Err: fmt.Errorf("read stream: %w", err)}
		}
	}()

	return out
}
