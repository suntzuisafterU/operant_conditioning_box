// Package apiclient is a thin HTTP client for the box server endpoints
// defined in box_server_go/cmd/server/main.go:108-119. All methods take
// a context so the UI can cancel in-flight requests.
package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

type Client struct {
	http    *http.Client
	timeout time.Duration
	log     *slog.Logger
}

func New() *Client {
	return &Client{
		http:    &http.Client{Timeout: 10 * time.Second},
		timeout: 10 * time.Second,
		log:     slog.Default(),
	}
}

// WithLogger returns a copy of the client that logs through lg.
func (c *Client) WithLogger(lg *slog.Logger) *Client {
	return &Client{http: c.http, timeout: c.timeout, log: lg}
}

// WithTimeout returns a copy of the client using a custom request timeout.
// Useful for endpoints like /update that take longer than the default.
func (c *Client) WithTimeout(d time.Duration) *Client {
	return &Client{
		http:    &http.Client{Timeout: d},
		timeout: d,
		log:     c.log,
	}
}

// Identity is the response from GET /identity. Name is the OS
// hostname; always populated unless the box's os.Hostname() fails.
type Identity struct {
	MAC  string `json:"mac"`
	Name string `json:"name"`
}

// RunResponse is returned by /run, /script, and /prime.
type RunResponse struct {
	Success     bool   `json:"success"`
	RunDir      string `json:"run_dir"`
	LogPath     string `json:"log_path"`
	PID         int    `json:"pid"`
	FullCommand string `json:"full_command"`
}

// StatusResponse is the body of GET /status.
type StatusResponse struct {
	Running    bool             `json:"running"`
	LogContent *string          `json:"log_content"`
	LogPath    string           `json:"log_path,omitempty"`
	RunDir     string           `json:"run_dir,omitempty"`
	Command    string           `json:"command,omitempty"`
	StartedAt  string           `json:"started_at,omitempty"`
	ExitCode   *int             `json:"exit_code,omitempty"`
	Recording  *RecordingStatus `json:"recording,omitempty"`
}

// RecordingStatus mirrors box_server_go/internal/recorder.Status.
// Pointer-on-StatusResponse means absent => recording wasn't attempted
// for the current run (e.g. /script, no camera configured).
type RecordingStatus struct {
	Active bool   `json:"active"`
	Failed bool   `json:"failed"`
	Reason string `json:"reason,omitempty"`
}

// StopResponse is the body returned by DELETE /run.
type StopResponse struct {
	Stopped    bool    `json:"stopped"`
	LogContent *string `json:"log_content"`
	LogPath    string  `json:"log_path,omitempty"`
	RunDir     string  `json:"run_dir,omitempty"`
	ExitCode   *int    `json:"exit_code,omitempty"`
}

// UpdateResponse is the body returned by POST /update.
type UpdateResponse struct {
	Success       bool   `json:"success"`
	Message       string `json:"message"`
	RepoChanged   bool   `json:"repo_changed"`
	ServerChanged bool   `json:"server_changed"`
	Restarting    bool   `json:"restarting"`
	CommitBefore  string `json:"commit_before"`
	CommitAfter   string `json:"commit_after"`
}

// Flag mirrors box_server_go/internal/commands.Flag.
type Flag struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Default     any      `json:"default,omitempty"`
	Choices     []string `json:"choices,omitempty"`
	Description string   `json:"description,omitempty"`
}

// Task mirrors box_server_go/internal/commands.Task.
type Task struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Flags       []Flag `json:"flags"`
}

// Script mirrors box_server_go/internal/commands.Script.
type Script struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// CommandManifest mirrors box_server_go/internal/commands.Manifest.
type CommandManifest struct {
	Version string   `json:"version"`
	Tasks   []Task   `json:"tasks"`
	Scripts []Script `json:"scripts"`
}

// ScriptRequest is the body for POST /script.
type ScriptRequest struct {
	Script        string `json:"script"`
	Args          string `json:"args,omitempty"`
	ScriptContent string `json:"script_content,omitempty"`
}

// Video mirrors box_server_go/internal/videos.Entry. The hash is the
// stable identifier across box reboots and across multiple GUI
// instances; the GUI uses it to decide "do I already have this?".
type Video struct {
	Hash      string    `json:"hash"`
	Filename  string    `json:"filename"`
	SizeBytes int64     `json:"size_bytes"`
	Index     int       `json:"index"`
	BoxName   string    `json:"box_name"`
	MouseID   string    `json:"mouse_id"`
	StartedAt time.Time `json:"started_at"`
	Command   string    `json:"command"`
}

func (c *Client) GetIdentity(ctx context.Context, baseURL string) (Identity, error) {
	var out Identity
	err := c.do(ctx, http.MethodGet, baseURL+"/identity", nil, &out)
	return out, err
}

func (c *Client) StartRun(ctx context.Context, baseURL, command string) (RunResponse, error) {
	var out RunResponse
	body := map[string]string{"command": command}
	err := c.do(ctx, http.MethodPost, baseURL+"/run", body, &out)
	return out, err
}

func (c *Client) RunScript(ctx context.Context, baseURL string, req ScriptRequest) (RunResponse, error) {
	var out RunResponse
	err := c.do(ctx, http.MethodPost, baseURL+"/script", req, &out)
	return out, err
}

func (c *Client) GetStatus(ctx context.Context, baseURL string) (StatusResponse, error) {
	var out StatusResponse
	err := c.do(ctx, http.MethodGet, baseURL+"/status", nil, &out)
	return out, err
}

func (c *Client) StopRun(ctx context.Context, baseURL string) (StopResponse, error) {
	var out StopResponse
	err := c.do(ctx, http.MethodDelete, baseURL+"/run", nil, &out)
	return out, err
}

func (c *Client) PrimePump(ctx context.Context, baseURL string) (RunResponse, error) {
	var out RunResponse
	err := c.do(ctx, http.MethodPost, baseURL+"/prime", map[string]string{}, &out)
	return out, err
}

func (c *Client) UpdateServer(ctx context.Context, baseURL, branch string) (UpdateResponse, error) {
	var out UpdateResponse
	var body any = map[string]string{}
	if branch != "" {
		body = map[string]string{"branch": branch}
	}
	err := c.do(ctx, http.MethodPost, baseURL+"/update", body, &out)
	return out, err
}

func (c *Client) Health(ctx context.Context, baseURL string) error {
	return c.do(ctx, http.MethodGet, baseURL+"/health", nil, nil)
}

func (c *Client) GetCommands(ctx context.Context, baseURL string) (CommandManifest, error) {
	var out CommandManifest
	err := c.do(ctx, http.MethodGet, baseURL+"/commands", nil, &out)
	return out, err
}

func (c *Client) GetVersion(ctx context.Context, baseURL string) (string, error) {
	var out struct {
		Version string `json:"version"`
	}
	err := c.do(ctx, http.MethodGet, baseURL+"/version", nil, &out)
	return out.Version, err
}

// ListVideos returns the array of finalized recordings on the box,
// sorted by index ascending. Used by the GUI download manager to
// reconcile against the local cache.
func (c *Client) ListVideos(ctx context.Context, baseURL string) ([]Video, error) {
	var out []Video
	err := c.do(ctx, http.MethodGet, baseURL+"/videos", nil, &out)
	return out, err
}

// DownloadVideo opens a streaming GET against the video by hash. The
// caller owns the returned ReadCloser and must Close it. rangeStart >
// 0 sends a Range request so an interrupted download can resume from
// the partial file's current size; the box honors it via
// http.ServeContent and returns 206 Partial Content. Errors here
// always surface a non-nil ReadCloser as nil so the caller can simply
// `if err != nil` without a leaked Close.
func (c *Client) DownloadVideo(ctx context.Context, baseURL, hash string, rangeStart int64) (io.ReadCloser, http.Header, error) {
	url := baseURL + "/videos/" + hash
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("build request: %w", err)
	}
	if rangeStart > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", rangeStart))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("GET %s: %w", url, err)
	}
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, resp.Header, decodeErrorFromBody(resp.StatusCode, body)
	}
	return resp.Body, resp.Header, nil
}

func (c *Client) do(ctx context.Context, method, url string, body any, out any) error {
	var rawBody []byte
	var reader io.Reader
	if body != nil {
		var err error
		rawBody, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal body: %w", err)
		}
		reader = bytes.NewReader(rawBody)
	}

	c.log.Debug("http request", "method", method, "url", url, "body", string(rawBody))

	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		c.log.Error("build request failed", "method", method, "url", url, "err", err)
		return fmt.Errorf("build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		c.log.Error("http request failed", "method", method, "url", url, "err", err)
		return fmt.Errorf("%s %s: %w", method, url, err)
	}
	defer resp.Body.Close()

	respBody, readErr := io.ReadAll(resp.Body)
	c.log.Debug("http response", "method", method, "url", url, "status", resp.StatusCode, "body", string(bytes.TrimSpace(respBody)))

	if resp.StatusCode >= 400 {
		c.log.Warn("http error response", "method", method, "url", url, "status", resp.StatusCode, "body", string(bytes.TrimSpace(respBody)))
		return decodeErrorFromBody(resp.StatusCode, respBody)
	}
	if out == nil {
		return nil
	}
	if readErr != nil {
		return fmt.Errorf("read response: %w", readErr)
	}
	if err := json.Unmarshal(respBody, out); err != nil {
		return fmt.Errorf("decode response (status %d, body: %s): %w", resp.StatusCode, bytes.TrimSpace(respBody), err)
	}
	return nil
}

func decodeErrorFromBody(statusCode int, body []byte) error {
	status := http.StatusText(statusCode)
	statusStr := fmt.Sprintf("%d %s", statusCode, status)
	var env struct {
		Detail string `json:"detail"`
	}
	if len(body) > 0 && json.Unmarshal(body, &env) == nil && env.Detail != "" {
		return fmt.Errorf("%s: %s", statusStr, env.Detail)
	}
	if len(body) > 0 {
		return errors.New(statusStr + ": " + string(bytes.TrimSpace(body)))
	}
	return errors.New(statusStr)
}
