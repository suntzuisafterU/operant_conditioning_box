// Package handlers provides HTTP endpoint handlers for the box server.
// Fail-fast: errors return immediately with appropriate HTTP status codes.
package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"box_server/internal/commands"
	"box_server/internal/config"
	"box_server/internal/hwlock"
	"box_server/internal/runner"
	"box_server/internal/updater"
	"box_server/internal/videos"
)

// VideoStore is the small surface handlers need from videos.Manager.
// Defining it here lets tests inject a fake without spinning up the
// real worker goroutine, and keeps the handlers package free of any
// state-mutation calls it has no business making.
type VideoStore interface {
	List() []videos.Entry
	Get(hash string) (videos.Entry, bool)
	VideoDir() string
}

// Handlers holds dependencies for HTTP handlers.
type Handlers struct {
	runner        runner.Runner
	hwLock        *hwlock.HWLock
	iface         string
	primePumpPath string
	srcRoot       string
	version       string
	updater       updater.Updater
	videos        VideoStore // nil is OK; /videos endpoints degrade gracefully
}

// SetVideoStore wires the videos manager (or a test fake) so the
// /videos endpoints can serve listings and downloads. If unset, those
// endpoints return an empty list and 404 respectively.
func (h *Handlers) SetVideoStore(v VideoStore) { h.videos = v }

// New creates a new Handlers instance.
func New(rm runner.Runner, hwLock *hwlock.HWLock, iface, primePumpPath, srcRoot, version string, up updater.Updater) *Handlers {
	if iface == "" {
		iface = config.DefaultInterface
	}
	return &Handlers{
		runner:        rm,
		hwLock:        hwLock,
		iface:         iface,
		primePumpPath: primePumpPath,
		srcRoot:       srcRoot,
		version:       version,
		updater:       up,
	}
}

// errorResponse writes a JSON error response.
func errorResponse(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"detail": message})
}

// jsonResponse writes a JSON success response.
func jsonResponse(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}

// RunRequest is the request body for POST /run.
type RunRequest struct {
	Command string `json:"command"`
}

type ScriptRunRequest struct {
	Script        string `json:"script"`
	Args          string `json:"args"`
	ScriptContent string `json:"script_content,omitempty"`
}

// RunResponse is the response for POST /run.
type RunResponse struct {
	Success     bool   `json:"success"`
	RunDir      string `json:"run_dir"`
	LogPath     string `json:"log_path"`
	PID         int    `json:"pid"`
	FullCommand string `json:"full_command"`
}

type UpdateRequest struct {
	Branch string `json:"branch,omitempty"`
}

type UpdateResponse struct {
	Success       bool   `json:"success"`
	Message       string `json:"message"`
	RepoChanged   bool   `json:"repo_changed"`
	ServerChanged bool   `json:"server_changed"`
	Restarting    bool   `json:"restarting"`
	CommitBefore  string `json:"commit_before,omitempty"`
	CommitAfter   string `json:"commit_after,omitempty"`
}

const immediateExitGracePeriod = 300 * time.Millisecond

// GetIdentity handles GET /identity.
// Returns the box MAC address and OS hostname. Hostname is the only
// source of truth for box name; rename via SSH (`hostnamectl set-
// hostname`), the server is read-only on identity.
func (h *Handlers) GetIdentity(w http.ResponseWriter, r *http.Request) {
	identity, err := config.GetIdentity(h.iface)
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}
	jsonResponse(w, identity)
}

// StartRun handles POST /run.
// Starts a control script subprocess.
func (h *Handlers) StartRun(w http.ResponseWriter, r *http.Request) {
	var req RunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	// Acquire hardware lock before starting the subprocess
	if err := h.hwLock.TryAcquire("control script: " + req.Command); err != nil {
		errorResponse(w, http.StatusConflict, err.Error())
		return
	}

	boxName := config.ResolveBoxLabel()

	result, err := h.runner.Start(req.Command, boxName)
	if err != nil {
		h.hwLock.Release()
		if errors.Is(err, runner.ErrAlreadyRunning) {
			errorResponse(w, http.StatusConflict, err.Error())
			return
		}
		errorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Release the hardware lock when the subprocess exits
	go func() {
		<-result.Done
		h.hwLock.Release()
	}()

	select {
	case <-result.Done:
		status := h.runner.GetStatus()
		if status != nil && status.ExitCode != nil && *status.ExitCode != 0 {
			h.writeImmediateExitError(w, status, "control script exited immediately")
			return
		}
	case <-time.After(immediateExitGracePeriod):
	}

	jsonResponse(w, RunResponse{
		Success:     true,
		RunDir:      result.RunDir,
		LogPath:     result.LogPath,
		PID:         result.PID,
		FullCommand: result.FullCommand,
	})
}

// GetStatus handles GET /status.
// Returns the current run status and log content.
func (h *Handlers) GetStatus(w http.ResponseWriter, r *http.Request) {
	status := h.runner.GetStatus()
	jsonResponse(w, status)
}

// StopRun handles DELETE /run.
// Stops the current subprocess and returns the final log content.
func (h *Handlers) StopRun(w http.ResponseWriter, r *http.Request) {
	result, err := h.runner.Stop()
	if err != nil {
		if errors.Is(err, runner.ErrNotRunning) {
			errorResponse(w, http.StatusNotFound, err.Error())
			return
		}
		errorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Release the hardware lock synchronously so that a new run can start
	// immediately after the client receives this response. The goroutine
	// launched in StartRun also calls Release (safe — it is idempotent) to
	// handle natural process exit, but it may be scheduled after this
	// response is already in flight.
	h.hwLock.Release()
	jsonResponse(w, result)
}

// PrimePump handles POST /prime.
// Starts the prime_pump.py script to prime the food dispenser pump.
func (h *Handlers) PrimePump(w http.ResponseWriter, r *http.Request) {
	if h.primePumpPath == "" {
		errorResponse(w, http.StatusNotFound, "prime_pump.py not configured")
		return
	}

	if err := h.hwLock.TryAcquire("prime pump"); err != nil {
		errorResponse(w, http.StatusConflict, err.Error())
		return
	}

	boxName := config.ResolveBoxLabel()

	result, err := h.runner.StartScript(h.primePumpPath, "prime --no-confirm", boxName)
	if err != nil {
		h.hwLock.Release()
		if errors.Is(err, runner.ErrAlreadyRunning) {
			errorResponse(w, http.StatusConflict, err.Error())
			return
		}
		errorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}

	go func() {
		<-result.Done
		h.hwLock.Release()
	}()

	select {
	case <-result.Done:
		status := h.runner.GetStatus()
		if status != nil && status.ExitCode != nil && *status.ExitCode != 0 {
			h.writeImmediateExitError(w, status, "prime pump script exited immediately")
			return
		}
	case <-time.After(immediateExitGracePeriod):
	}

	jsonResponse(w, RunResponse{
		Success:     true,
		RunDir:      result.RunDir,
		LogPath:     result.LogPath,
		PID:         result.PID,
		FullCommand: result.FullCommand,
	})
}

// RunScript handles POST /script.
// Starts an arbitrary Python script located under the configured src directory.
func (h *Handlers) RunScript(w http.ResponseWriter, r *http.Request) {
	if h.srcRoot == "" {
		errorResponse(w, http.StatusNotFound, "src directory not configured")
		return
	}

	var req ScriptRunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	var scriptPath string
	var cleanup func()

	if req.ScriptContent != "" {
		if err := validateUploadedScriptName(req.Script); err != nil {
			errorResponse(w, http.StatusBadRequest, err.Error())
			return
		}
		dest := filepath.Join(h.srcRoot, req.Script)
		if err := os.WriteFile(dest, []byte(req.ScriptContent), 0o644); err != nil {
			errorResponse(w, http.StatusInternalServerError, "failed to write uploaded script: "+err.Error())
			return
		}
		scriptPath = dest
		cleanup = func() { os.Remove(dest) }
	} else {
		var err error
		scriptPath, err = h.resolveScriptPath(req.Script)
		if err != nil {
			errorResponse(w, http.StatusBadRequest, err.Error())
			return
		}
		cleanup = func() {}
	}

	if err := h.hwLock.TryAcquire("python script: " + req.Script); err != nil {
		cleanup()
		errorResponse(w, http.StatusConflict, err.Error())
		return
	}

	boxName := config.ResolveBoxLabel()

	result, err := h.runner.StartScript(scriptPath, req.Args, boxName)
	if err != nil {
		cleanup()
		h.hwLock.Release()
		if errors.Is(err, runner.ErrAlreadyRunning) {
			errorResponse(w, http.StatusConflict, err.Error())
			return
		}
		errorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}

	go func() {
		<-result.Done
		cleanup()
		h.hwLock.Release()
	}()

	jsonResponse(w, RunResponse{
		Success:     true,
		RunDir:      result.RunDir,
		LogPath:     result.LogPath,
		PID:         result.PID,
		FullCommand: result.FullCommand,
	})
}

// UpdateServer handles POST /update.
// Pulls the repository, rebuilds the server, and self-restarts if the Go binary changed.
// An optional JSON body with a "branch" field causes a git checkout before pulling.
func (h *Handlers) UpdateServer(w http.ResponseWriter, r *http.Request) {
	if h.updater == nil {
		errorResponse(w, http.StatusNotImplemented, "update endpoint not configured")
		return
	}

	if err := h.hwLock.TryAcquire("update server"); err != nil {
		errorResponse(w, http.StatusConflict, err.Error())
		return
	}
	defer h.hwLock.Release()

	var req UpdateRequest
	if r.Body != nil {
		json.NewDecoder(r.Body).Decode(&req)
	}

	result, err := h.updater.Update(req.Branch)
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}

	jsonResponse(w, UpdateResponse{
		Success:       true,
		Message:       result.Message,
		RepoChanged:   result.RepoChanged,
		ServerChanged: result.ServerChanged,
		Restarting:    result.Restarting,
		CommitBefore:  result.CommitBefore,
		CommitAfter:   result.CommitAfter,
	})
}

// HealthCheck handles GET /health.
func (h *Handlers) HealthCheck(w http.ResponseWriter, r *http.Request) {
	jsonResponse(w, map[string]string{"status": "ok"})
}

// GetVersion handles GET /version. Returns the server git commit hash.
func (h *Handlers) GetVersion(w http.ResponseWriter, r *http.Request) {
	jsonResponse(w, map[string]string{"version": h.version})
}

// ListVideos handles GET /videos. Returns the array of finalized
// recordings (sorted by index ascending). Only entries whose sidecar
// hash has been written are listed — mid-recording or mid-finalize
// MP4s are intentionally hidden until they have a stable hash.
func (h *Handlers) ListVideos(w http.ResponseWriter, r *http.Request) {
	if h.videos == nil {
		jsonResponse(w, []videos.Entry{})
		return
	}
	jsonResponse(w, h.videos.List())
}

// GetVideo handles GET /videos/{hash}. Streams the MP4 via
// http.ServeContent which gives us Range request support, ETag
// matching, and If-None-Match handling for free. Returns 404 if the
// hash is unknown OR the file has been evicted since last list.
func (h *Handlers) GetVideo(w http.ResponseWriter, r *http.Request) {
	hash := strings.TrimSpace(r.PathValue("hash"))
	if hash == "" {
		errorResponse(w, http.StatusBadRequest, "hash is required")
		return
	}
	if h.videos == nil {
		errorResponse(w, http.StatusNotFound, "videos not configured")
		return
	}
	entry, ok := h.videos.Get(hash)
	if !ok {
		errorResponse(w, http.StatusNotFound, "unknown video hash")
		return
	}

	fullPath := filepath.Join(h.videos.VideoDir(), entry.Filename)
	f, err := os.Open(fullPath)
	if err != nil {
		// Eviction may have removed the file between List and now.
		// Use 404 (vs 410) to keep the contract uniform with unknown
		// hashes; the GUI just retries with a fresh List.
		errorResponse(w, http.StatusNotFound, "video file unavailable: "+err.Error())
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}

	// ETag = the SHA-256 hex (quoted per RFC 7232). ServeContent uses
	// it for both If-None-Match and If-Match when callers want to
	// validate that the bytes haven't changed mid-resume.
	w.Header().Set("ETag", `"`+entry.Hash+`"`)
	w.Header().Set("Content-Type", "video/mp4")
	http.ServeContent(w, r, entry.Filename, info.ModTime(), f)
}

// GetCommands handles GET /commands. Returns the task/script manifest
// advertising the valid arguments the GUI command builder uses.
// When srcRoot is configured the manifest is generated live by
// list_commands.py, which introspects main_box_control.py's argparse
// definitions so it always reflects the current code.
func (h *Handlers) GetCommands(w http.ResponseWriter, r *http.Request) {
	manifest, err := commands.Load(h.srcRoot)
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}
	jsonResponse(w, manifest)
}

func (h *Handlers) resolveScriptPath(script string) (string, error) {
	script = strings.TrimSpace(script)
	if script == "" {
		return "", errors.New("script is required")
	}

	clean := filepath.Clean(script)
	if filepath.IsAbs(clean) {
		return "", errors.New("script path must be relative to src")
	}
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("script path escapes src")
	}

	fullPath := filepath.Join(h.srcRoot, clean)
	rel, err := filepath.Rel(h.srcRoot, fullPath)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("script path escapes src")
	}
	if filepath.Ext(fullPath) != ".py" {
		return "", errors.New("script must be a .py file")
	}
	return fullPath, nil
}

func validateUploadedScriptName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("script name is required when uploading content")
	}
	// ContainsAny catches path separators that enable directory traversal.
	// A bare ".." is already rejected by the .py extension check below.
	if strings.ContainsAny(name, "/\\") {
		return errors.New("uploaded script name must be a plain filename")
	}
	if filepath.Ext(name) != ".py" {
		return errors.New("script must be a .py file")
	}
	return nil
}

func (h *Handlers) writeImmediateExitError(w http.ResponseWriter, status *runner.StatusResult, prefix string) {
	message := prefix
	if status != nil && status.ExitCode != nil {
		message = message + " (exit code " + strconv.Itoa(*status.ExitCode) + ")"
	}
	if status != nil && status.LogContent != nil {
		if tail := compactLogTail(*status.LogContent, 8); tail != "" {
			message = message + ": " + tail
		}
	}
	errorResponse(w, http.StatusBadRequest, message)
}

func compactLogTail(s string, maxLines int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Join(lines, " | ")
}
