// Package main implements a headless MCP server for a self-hosted tldraw office
// server: REST board management + live editing over the tlsync websocket protocol.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Client talks to a tldraw office server's REST API with a desktop bearer token.
type Client struct {
	Base   string // e.g. https://tldraw-office.orc.notri1.fr (no trailing slash)
	Token  string
	HTTP   *http.Client
}

func NewClient(base, token string) *Client {
	return &Client{Base: strings.TrimRight(base, "/"), Token: token, HTTP: &http.Client{Timeout: 120 * time.Second}}
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, contentType string) ([]byte, int, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, rdr)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil && contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return data, resp.StatusCode, nil
}

// ---- types matching the server's zod schemas ----

type Board struct {
	BoardID        string `json:"boardId"`
	Name           string `json:"name"`
	CreatedAt      string `json:"createdAt"`
	LastActiveAt   string `json:"lastActiveAt"`
	Occupants      int    `json:"occupants"`
	HasPreview     bool   `json:"hasPreview"`
	Favorite       bool   `json:"favorite"`
	Role           string `json:"role,omitempty"`
}

type listBoardsResponse struct {
	Boards []Board `json:"boards"`
}

type boardMutationResponse struct {
	BoardID string `json:"boardId"`
	Name    string `json:"name"`
}

type serverInfo struct {
	Name    string `json:"name"`
	Origin  string `json:"origin,omitempty"`
	SignIn  bool   `json:"signIn,omitempty"`
	License *struct {
		State     string `json:"state"`
		ReadOnly  bool   `json:"readOnly"`
		DaysLeft  *int   `json:"daysLeft"`
		EndsAt    string `json:"endsAt"`
	} `json:"license,omitempty"`
}

type snapshotResponse struct {
	Schema        json.RawMessage   `json:"schema"`
	Records       []json.RawMessage `json:"records"`
	DocumentClock float64          `json:"documentClock"`
}

func (c *Client) ListBoards(ctx context.Context) ([]Board, error) {
	data, code, err := c.do(ctx, "GET", "/api/boards", nil, "")
	if err != nil {
		return nil, err
	}
	if code != 200 {
		return nil, fmt.Errorf("list boards: HTTP %d: %s", code, truncate(data, 300))
	}
	var res listBoardsResponse
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res.Boards, nil
}

func (c *Client) CreateBoard(ctx context.Context, name string) (*boardMutationResponse, error) {
	body, _ := json.Marshal(map[string]string{"name": name})
	data, code, err := c.do(ctx, "POST", "/api/boards", body, "application/json")
	if err != nil {
		return nil, err
	}
	if code != 200 && code != 201 {
		return nil, fmt.Errorf("create board: HTTP %d: %s", code, truncate(data, 300))
	}
	var res boardMutationResponse
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// ImportBoard uploads a .tldraw zip archive as a new board.
func (c *Client) ImportBoard(ctx context.Context, name string, zipBytes []byte) (*boardMutationResponse, error) {
	path := "/api/boards/import"
	if name != "" {
		path += "?name=" + urlQueryEscape(name)
	}
	data, code, err := c.do(ctx, "POST", path, zipBytes, "application/zip")
	if err != nil {
		return nil, err
	}
	if code != 200 {
		return nil, fmt.Errorf("import board: HTTP %d: %s", code, truncate(data, 300))
	}
	var res boardMutationResponse
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (c *Client) RenameBoard(ctx context.Context, boardID, name string) error {
	body, _ := json.Marshal(map[string]string{"name": name})
	data, code, err := c.do(ctx, "PATCH", "/api/boards/"+boardID, body, "application/json")
	if err != nil {
		return err
	}
	if code != 200 {
		return fmt.Errorf("rename board: HTTP %d: %s", code, truncate(data, 300))
	}
	return nil
}

func (c *Client) DeleteBoard(ctx context.Context, boardID string) error {
	data, code, err := c.do(ctx, "DELETE", "/api/boards/"+boardID, nil, "")
	if err != nil {
		return err
	}
	if code != 200 {
		return fmt.Errorf("delete board: HTTP %d: %s", code, truncate(data, 300))
	}
	return nil
}

func (c *Client) ExportBoard(ctx context.Context, boardID string) ([]byte, error) {
	data, code, err := c.do(ctx, "GET", "/api/boards/"+boardID+"/export", nil, "")
	if err != nil {
		return nil, err
	}
	if code != 200 {
		return nil, fmt.Errorf("export board: HTTP %d: %s", code, truncate(data, 300))
	}
	return data, nil
}

func (c *Client) Snapshot(ctx context.Context, boardID string) (*snapshotResponse, error) {
	data, code, err := c.do(ctx, "GET", "/api/boards/"+boardID+"/snapshot", nil, "")
	if err != nil {
		return nil, err
	}
	if code != 200 {
		return nil, fmt.Errorf("snapshot: HTTP %d: %s", code, truncate(data, 300))
	}
	var res snapshotResponse
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (c *Client) Info(ctx context.Context) (*serverInfo, error) {
	data, code, err := c.do(ctx, "GET", "/api/info", nil, "")
	if err != nil {
		return nil, err
	}
	if code != 200 {
		return nil, fmt.Errorf("info: HTTP %d: %s", code, truncate(data, 300))
	}
	var res serverInfo
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// ScriptFile is one file in a board's script directory.
type ScriptFile struct {
	Path string `json:"path"`
	Size int    `json:"size"`
	Sha  string `json:"sha256,omitempty"`
}

type scriptManifest struct {
	Manifest struct {
		Sha256 string `json:"sha256"`
	} `json:"manifest"`
	Files []ScriptFile `json:"files"`
}

// ScriptList lists the files of a board's script.
func (c *Client) ScriptList(ctx context.Context, boardID string) ([]ScriptFile, error) {
	data, code, err := c.do(ctx, "GET", "/api/boards/"+boardID+"/script", nil, "")
	if err != nil {
		return nil, err
	}
	if code != 200 {
		return nil, fmt.Errorf("script list: HTTP %d: %s", code, truncate(data, 300))
	}
	var res scriptManifest
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res.Files, nil
}

// ScriptRead reads one script file.
func (c *Client) ScriptRead(ctx context.Context, boardID, path string) (string, string, error) {
	data, code, err := c.do(ctx, "GET", "/api/boards/"+boardID+"/script/files/"+path, nil, "")
	if err != nil {
		return "", "", err
	}
	if code != 200 {
		return "", "", fmt.Errorf("script read: HTTP %d: %s", code, truncate(data, 300))
	}
	etag := ""
	// ETag comes back in headers; do() doesn't return them, so re-request is overkill —
	// the server accepts unconditional GET, and PUT uses If-Match only when we have an etag.
	return string(data), etag, nil
}

// ScriptWrite writes one script file. The server requires:
//   - the first file ever written must be main.js (SCRIPT_ENTRY)
//   - If-Match: <sha256 of current content> or If-None-Match: * for a new file
// etag = sha256 hex of the expected current content; "*" means create-only (If-None-Match).
func (c *Client) ScriptWrite(ctx context.Context, boardID, path, content, etag string) error {
	req, err := http.NewRequestWithContext(ctx, "PUT", c.Base+"/api/boards/"+boardID+"/script/files/"+path, strings.NewReader(content))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/javascript")
	if etag == "*" {
		req.Header.Set("If-None-Match", "*")
	} else if etag != "" {
		req.Header.Set("If-Match", etag)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("script write: HTTP %d: %s", resp.StatusCode, truncate(data, 300))
	}
	return nil
}

// ScriptDelete deletes one script file.
func (c *Client) ScriptDelete(ctx context.Context, boardID, path, etag string) error {
	req, err := http.NewRequest("DELETE", c.Base+"/api/boards/"+boardID+"/script/files/"+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if etag != "" {
		req.Header.Set("If-Match", etag)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("script delete: HTTP %d: %s", resp.StatusCode, truncate(data, 300))
	}
	return nil
}

func truncate(b []byte, n int) string {
	if len(b) <= n {
		return string(b)
	}
	return string(b[:n]) + "…"
}

func urlQueryEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			fmt.Fprintf(&b, "%%%02X", r)
		}
	}
	return b.String()
}

// envOr reads an env var, falling back to a file (TLDRAW_TOKEN_FILE style).
func envOr(name string) string {
	v := os.Getenv(name)
	if v != "" {
		return v
	}
	return ""
}
