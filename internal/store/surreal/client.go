// Package surreal implements the store interfaces on SurrealDB 2.x using its
// HTTP API (POST /sql and /key). The HTTP API keeps us dependency-free and
// works through any HTTP load balancer in front of a SurrealDB cluster.
package surreal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Config holds connection settings.
type Config struct {
	URL       string // e.g. http://localhost:8000
	Namespace string
	Database  string
	User      string
	Pass      string
	Timeout   time.Duration
}

// Client is a minimal SurrealDB HTTP client.
type Client struct {
	cfg  Config
	http *http.Client
}

// NewClient returns a Client. It does not connect until the first query.
func NewClient(cfg Config) *Client {
	if cfg.Timeout == 0 {
		cfg.Timeout = 15 * time.Second
	}
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}}
}

// statement is one entry of the /sql response array.
type statement struct {
	Status string          `json:"status"`
	Time   string          `json:"time"`
	Result json.RawMessage `json:"result"`
}

// QueryError is returned when SurrealDB reports a failed statement.
type QueryError struct {
	Index   int
	Message string
}

func (e *QueryError) Error() string {
	return fmt.Sprintf("surrealdb statement %d failed: %s", e.Index, e.Message)
}

// Query runs SurrealQL. vars are bound as $name string parameters (SurrealDB's
// HTTP API passes URL query parameters as variables), so user input is never
// spliced into the query text. Returns one raw result per statement.
func (c *Client) Query(ctx context.Context, sql string, vars map[string]string) ([]json.RawMessage, error) {
	q := url.Values{}
	for k, v := range vars {
		q.Set(k, v)
	}
	u := c.cfg.URL + "/sql"
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(sql))
	if err != nil {
		return nil, err
	}
	c.headers(req)
	req.Header.Set("Content-Type", "text/plain")
	body, err := c.do(req)
	if err != nil {
		return nil, err
	}
	var stmts []statement
	if err := json.Unmarshal(body, &stmts); err != nil {
		return nil, fmt.Errorf("surrealdb: decode response: %w", err)
	}
	out := make([]json.RawMessage, len(stmts))
	for i, s := range stmts {
		if s.Status != "OK" {
			var msg string
			if json.Unmarshal(s.Result, &msg) != nil {
				msg = string(s.Result)
			}
			return nil, &QueryError{Index: i, Message: msg}
		}
		out[i] = s.Result
	}
	return out, nil
}

// CreateRecord creates table:id with a JSON document via POST /key.
func (c *Client) CreateRecord(ctx context.Context, table, id string, doc any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	u := fmt.Sprintf("%s/key/%s/%s", c.cfg.URL, url.PathEscape(table), url.PathEscape(id))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, &buf)
	if err != nil {
		return err
	}
	c.headers(req)
	req.Header.Set("Content-Type", "application/json")
	body, err := c.do(req)
	if err != nil {
		return err
	}
	var stmts []statement
	if err := json.Unmarshal(body, &stmts); err == nil {
		for i, s := range stmts {
			if s.Status != "OK" {
				return &QueryError{Index: i, Message: string(s.Result)}
			}
		}
	}
	return nil
}

// Health checks GET /health.
func (c *Client) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.URL+"/health", nil)
	if err != nil {
		return err
	}
	_, err = c.do(req)
	return err
}

func (c *Client) headers(req *http.Request) {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Surreal-NS", c.cfg.Namespace)
	req.Header.Set("Surreal-DB", c.cfg.Database)
	if c.cfg.User != "" {
		req.SetBasicAuth(c.cfg.User, c.cfg.Pass)
	}
}

func (c *Client) do(req *http.Request) ([]byte, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("surrealdb: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("surrealdb: %s %s: %s: %s", req.Method, req.URL.Path, resp.Status, truncate(string(body), 300))
	}
	return body, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
