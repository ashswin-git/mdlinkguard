package checker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

func (s *scanner) checkExternal(ctx context.Context) error {
	if len(s.jobs) == 0 {
		return nil
	}
	var unique []string
	seen := make(map[string]bool)
	for _, j := range s.jobs {
		if !seen[j.url] {
			seen[j.url] = true
			unique = append(unique, j.url)
		}
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: s.opts.Timeout}

	results := make(map[string]string, len(unique))
	var mu sync.Mutex
	queue := make(chan string)
	workers := s.opts.Concurrency
	if workers > len(unique) {
		workers = len(unique)
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for u := range queue {
				msg := probe(ctx, client, u, s.opts)
				mu.Lock()
				results[u] = msg
				mu.Unlock()
			}
		}()
	}

dispatch:
	for _, u := range unique {
		select {
		case queue <- u:
		case <-ctx.Done():
			break dispatch
		}
	}
	close(queue)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	s.report.ExternalChecked = len(unique)
	for _, j := range s.jobs {
		if msg := results[j.url]; msg != "" {
			s.add(j.issue, "external-error", msg)
		}
	}
	return nil
}

func probe(ctx context.Context, client *http.Client, target string, opts Options) string {
	u, err := url.Parse(target)
	if err != nil {
		return "invalid URL: " + err.Error()
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return "invalid HTTP(S) URL"
	}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	status, err := request(ctx, client, http.MethodHead, target)
	if err == nil {
		switch status {
		case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusNotImplemented:
			// Some servers do not implement HEAD requests.
			status, err = request(ctx, client, http.MethodGet, target)
		}
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "request timed out after " + opts.Timeout.String()
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return "request failed: " + err.Error()
	}
	if status >= 400 {
		return fmt.Sprintf("HTTP %d %s", status, http.StatusText(status))
	}
	return ""
}

func request(ctx context.Context, client *http.Client, method, target string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "mdlinkguard/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}
