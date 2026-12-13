package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"example.com/event_log_parser/eventlog"
)

const (
	defaultPort    = 8000
	defaultNetwork = "192.168.0"
)

type boxRecord struct {
	Host string `json:"host,omitempty"`
	IP   string `json:"ip"`
	MAC  string `json:"mac"`
	Name string `json:"name"`
}

type identityResponse struct {
	MAC  string `json:"mac"`
	Name string `json:"name"`
}

type apiError struct {
	Detail string `json:"detail"`
}

type runResponse struct {
	Success     bool   `json:"success"`
	RunDir      string `json:"run_dir"`
	LogPath     string `json:"log_path"`
	PID         int    `json:"pid"`
	FullCommand string `json:"full_command"`
}

type statusResponse struct {
	Running    bool    `json:"running"`
	LogContent *string `json:"log_content"`
	LogPath    *string `json:"log_path,omitempty"`
	RunDir     *string `json:"run_dir,omitempty"`
	Command    *string `json:"command,omitempty"`
	StartedAt  *string `json:"started_at,omitempty"`
	ExitCode   *int    `json:"exit_code,omitempty"`
}

type stopResponse struct {
	Stopped    bool    `json:"stopped"`
	LogContent *string `json:"log_content"`
	LogPath    string  `json:"log_path"`
	RunDir     string  `json:"run_dir"`
	ExitCode   int     `json:"exit_code"`
}

type updateResponse struct {
	Success       bool   `json:"success"`
	Message       string `json:"message"`
	RepoChanged   bool   `json:"repo_changed"`
	ServerChanged bool   `json:"server_changed"`
	Restarting    bool   `json:"restarting"`
	CommitBefore  string `json:"commit_before,omitempty"`
	CommitAfter   string `json:"commit_after,omitempty"`
}

type env struct {
	port           int
	network        string
	cacheDir       string
	boxesFile      string
	logDir         string
	baseURL        string
	out            io.Writer
	http           *http.Client
	identityLookup func(string) (*identityResponse, error)
	lookupIPv4     func(string) (string, error)
	reverseLookup  func(string) (string, error)
}

func main() {
	e, err := loadEnv()
	if err != nil {
		die(err.Error())
	}

	args := os.Args[1:]
	if len(args) == 0 {
		usage()
		os.Exit(1)
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "scan":
		must(e.scan())
	case "list":
		must(e.listBoxes())
	case "status":
		if len(rest) > 1 {
			die("usage: rats_client_go status [box_name|ip]")
		}
		identifier := ""
		if len(rest) == 1 {
			identifier = rest[0]
		}
		must(e.status(identifier))
	case "run":
		if len(rest) < 2 {
			die("usage: rats_client_go run <box_name|ip> <command>")
		}
		identifier := rest[0]
		command := strings.Join(rest[1:], " ")
		must(e.run(identifier, command))
	case "script":
		if len(rest) < 2 {
			die("usage: rats_client_go script <box_name|ip> <script> [args...]\n       rats_client_go script <box_name|ip> --stream-source <local_path> [args...]")
		}
		identifier := rest[0]
		script, argsStr, content, err := parseScriptArgs(rest[1:])
		if err != nil {
			die(err.Error())
		}
		must(e.runScript(identifier, script, argsStr, content))
	case "prime":
		if len(rest) != 1 {
			die("usage: rats_client_go prime <box_name|ip>")
		}
		must(e.prime(rest[0]))
	case "stop":
		if len(rest) != 1 {
			die("usage: rats_client_go stop <box_name|ip>")
		}
		must(e.stop(rest[0]))
	case "update":
		if len(rest) < 1 || len(rest) > 2 {
			die("usage: rats_client_go update <box_name|ip> [branch]")
		}
		branch := ""
		if len(rest) == 2 {
			branch = rest[1]
		}
		must(e.update(rest[0], branch))
	case "help", "--help", "-h":
		usage()
	default:
		die(fmt.Sprintf("unknown command: %s", cmd))
	}
}

func loadEnv() (*env, error) {
	port := defaultPort
	if p := strings.TrimSpace(os.Getenv("RATS_PORT")); p != "" {
		parsed, err := strconv.Atoi(p)
		if err != nil || parsed <= 0 || parsed > 65535 {
			return nil, fmt.Errorf("invalid RATS_PORT: %q", p)
		}
		port = parsed
	}

	network := strings.TrimSpace(os.Getenv("RATS_NETWORK"))
	if network == "" {
		network = defaultNetwork
	}

	cacheDir := strings.TrimSpace(os.Getenv("RATS_CACHE_DIR"))
	if cacheDir == "" {
		userCache, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("failed to get user cache dir: %w", err)
		}
		cacheDir = filepath.Join(userCache, "rats_client")
	}

	logDir := filepath.Join(cacheDir, "log_cache")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create log cache dir: %w", err)
	}

	boxesFile := filepath.Join(cacheDir, "boxes.json")

	e := &env{
		port:      port,
		network:   network,
		cacheDir:  cacheDir,
		boxesFile: boxesFile,
		logDir:    logDir,
		out:       os.Stdout,
		http: &http.Client{
			Timeout: 120 * time.Second,
		},
	}
	e.identityLookup = e.getIdentity
	e.lookupIPv4 = firstIPv4ForHost
	e.reverseLookup = lookupHostFromIP
	return e, nil
}

func (e *env) scan() error {
	e.printf("Discovering boxes by hostname on port %d: box-01, box-02, ...\n", e.port)

	results := make([]boxRecord, 0)
	for i := 1; ; i++ {
		hostBase := fmt.Sprintf("box-%02d", i)
		host, id, err := e.getIdentityForBoxIndex(i)
		if err != nil {
			if i == 1 {
				e.printf("No boxes discovered (failed at %s/%s.local: %v)\n", hostBase, hostBase, err)
			} else {
				e.printf("Stopped discovery at %s/%s.local (not found/reachable)\n", hostBase, hostBase)
			}
			break
		}

		addr := host
		if resolved, err := e.lookupIPv4(host); err == nil {
			addr = resolved
		}

		results = append(results, boxRecord{Host: hostBase, IP: addr, MAC: id.MAC, Name: id.Name})
		e.printf("Found %s at %s (%d total)\n", host, addr, len(results))
	}

	if err := e.writeBoxes(results); err != nil {
		return err
	}

	if len(results) == 0 {
		e.println("No boxes found.")
		return nil
	}

	e.printf("Found %d box(es). Saved to %s\n", len(results), e.boxesFile)
	return e.listBoxes()
}

func (e *env) getIdentityForBoxIndex(i int) (string, *identityResponse, error) {
	candidates := []string{
		fmt.Sprintf("box-%02d", i),
		fmt.Sprintf("box-%02d.local", i),
	}
	var errs []string
	for _, host := range candidates {
		// Try hostname directly first.
		if id, err := e.identityLookup(host); err == nil {
			return host, id, nil
		} else {
			errs = append(errs, fmt.Sprintf("%s: %v", host, err))
		}

		// Then try resolved IPv4 for this hostname, if available.
		if resolved, err := e.lookupIPv4(host); err == nil {
			if id, err := e.identityLookup(resolved); err == nil {
				return host, id, nil
			} else {
				errs = append(errs, fmt.Sprintf("%s (%s): %v", host, resolved, err))
			}
		}
	}
	return "", nil, errors.New(strings.Join(errs, "; "))
}

func (e *env) listBoxes() error {
	boxes, err := e.readBoxesRequired()
	if err != nil {
		return err
	}

	e.println("\nKnown RATS boxes:")
	e.println("=================")
	if len(boxes) == 0 {
		e.println("No boxes discovered. Run: rats_client_go scan")
		return nil
	}

	for _, b := range boxes {
		host := b.Host
		if strings.TrimSpace(host) == "" {
			if resolved, err := e.reverseLookup(b.IP); err == nil {
				host = resolved
			} else {
				host = "(unknown-host)"
			}
		}
		displayName := host
		if strings.TrimSpace(b.Name) != "" {
			displayName = b.Name
		}
		e.printf("%s\t%s\t%s\t%s\n", host, displayName, b.IP, b.MAC)
	}

	e.println("\nExample commands:")
	e.println("rats_client_go run box-01 five_choice --mouse-id M123")
	e.println("rats_client_go status box-01")
	e.println("rats_client_go stop box-01")
	return nil
}

func (e *env) run(identifier, command string) error {
	if strings.TrimSpace(command) == "" {
		return errors.New("command is required")
	}
	ip, err := e.getBoxIP(identifier)
	if err != nil {
		return err
	}

	var resp runResponse
	if err := e.requestJSON(http.MethodPost, e.url(ip, "/run"), map[string]string{"command": command}, &resp); err != nil {
		return fmt.Errorf("failed to start: %w", err)
	}
	if !resp.Success {
		return errors.New("server returned unsuccessful response")
	}

	e.printf("Started successfully (PID: %d)\n", resp.PID)
	e.printf("Command: %s\n", resp.FullCommand)
	e.printf("Data directory: %s\n", resp.RunDir)
	e.printf("Use 'rats_client_go status %s' to monitor progress\n", identifier)
	e.printf("Use 'rats_client_go stop %s' to stop the run\n", identifier)
	return nil
}

func (e *env) prime(identifier string) error {
	ip, err := e.getBoxIP(identifier)
	if err != nil {
		return err
	}

	var resp runResponse
	if err := e.requestJSON(http.MethodPost, e.url(ip, "/prime"), nil, &resp); err != nil {
		return fmt.Errorf("failed to start prime pump: %w", err)
	}
	if !resp.Success {
		return errors.New("server returned unsuccessful response")
	}

	e.printf("Pump priming started (PID: %d)\n", resp.PID)
	e.printf("Use 'rats_client_go status %s' to monitor\n", identifier)
	e.printf("Use 'rats_client_go stop %s' to stop priming\n", identifier)
	return nil
}

func (e *env) runScript(identifier, script, args, scriptContent string) error {
	if strings.TrimSpace(script) == "" {
		return errors.New("script is required")
	}
	ip, err := e.getBoxIP(identifier)
	if err != nil {
		return err
	}

	var resp runResponse
	body := map[string]string{
		"script": script,
		"args":   args,
	}
	if scriptContent != "" {
		body["script_content"] = scriptContent
	}
	if err := e.requestJSON(http.MethodPost, e.url(ip, "/script"), body, &resp); err != nil {
		return fmt.Errorf("failed to start script: %w", err)
	}
	if !resp.Success {
		return errors.New("server returned unsuccessful response")
	}

	e.printf("Script started successfully (PID: %d)\n", resp.PID)
	e.printf("Command: %s\n", resp.FullCommand)
	e.printf("Data directory: %s\n", resp.RunDir)
	e.printf("Use 'rats_client_go status %s' to monitor progress\n", identifier)
	e.printf("Use 'rats_client_go stop %s' to stop the script\n", identifier)
	return nil
}

// parseScriptArgs parses the argument tokens after <box_name> for the script command.
// Supports:
//
//	<script> [args...]
//	[args...] --stream-source <local_path> [args...]
//
// Returns (script name, args string, file content string, error).
func parseScriptArgs(tokens []string) (script, args, content string, err error) {
	if len(tokens) == 0 {
		return "", "", "", errors.New("script or --stream-source is required")
	}

	for i, tok := range tokens {
		if tok != "--stream-source" {
			continue
		}
		if i+1 >= len(tokens) {
			return "", "", "", errors.New("--stream-source requires a file path argument")
		}
		localPath := tokens[i+1]
		if filepath.Ext(localPath) != ".py" {
			return "", "", "", errors.New("source file must be a .py file")
		}
		data, err := os.ReadFile(localPath)
		if err != nil {
			return "", "", "", fmt.Errorf("failed to read source file: %w", err)
		}
		remaining := append(append([]string{}, tokens[:i]...), tokens[i+2:]...)
		return filepath.Base(localPath), strings.Join(remaining, " "), string(data), nil
	}

	// No --stream-source: first token is the remote script name.
	return tokens[0], strings.Join(tokens[1:], " "), "", nil
}

func (e *env) stop(identifier string) error {
	ip, err := e.getBoxIP(identifier)
	if err != nil {
		return err
	}

	var resp stopResponse
	if err := e.requestJSON(http.MethodDelete, e.url(ip, "/run"), nil, &resp); err != nil {
		return fmt.Errorf("failed to stop: %w", err)
	}
	if !resp.Stopped {
		return errors.New("server returned not stopped")
	}

	e.printf("Stopped (exit code: %d)\n", resp.ExitCode)
	e.printf("Log saved to: %s\n", resp.LogPath)

	if resp.LogContent != nil && strings.TrimSpace(*resp.LogContent) != "" {
		e.println("\nFinal log (last 20 lines):")
		for _, line := range tailLines(*resp.LogContent, 20) {
			e.println(line)
		}

		// Parse and display session statistics if the log contains trial data.
		if stats, err := eventlog.ParseContent(*resp.LogContent); err == nil && eventlog.HasTrials(stats) {
			e.println("")
			e.println(eventlog.FormatReport(stats))
		}
	}

	_ = os.Remove(e.logCachePath(ip))
	return nil
}

func (e *env) update(identifier, branch string) error {
	ip, err := e.getBoxIP(identifier)
	if err != nil {
		return err
	}

	var body any
	if branch != "" {
		body = map[string]string{"branch": branch}
	}

	var resp updateResponse
	if err := e.requestJSON(http.MethodPost, e.url(ip, "/update"), body, &resp); err != nil {
		return fmt.Errorf("failed to update server: %w", err)
	}
	if !resp.Success {
		return errors.New("server returned unsuccessful response")
	}

	e.printf("Update request accepted for %s\n", identifier)
	e.printf("Message: %s\n", resp.Message)
	if resp.CommitBefore != "" || resp.CommitAfter != "" {
		e.printf("Commit: %s -> %s\n", resp.CommitBefore, resp.CommitAfter)
	}
	if resp.Restarting {
		e.println("Server is restarting to apply the new binary.")
	} else {
		e.println("Server binary did not change; no restart was required.")
	}
	return nil
}

func (e *env) status(identifier string) error {
	if strings.TrimSpace(identifier) != "" {
		return e.statusSingle(identifier)
	}

	boxes, err := e.readBoxesRequired()
	if err != nil {
		return err
	}

	e.println("\nStatus of all boxes:")
	e.println("====================")

	for _, b := range boxes {
		display := b.Host
		if strings.TrimSpace(b.Name) != "" {
			display = b.Name
		}
		if strings.TrimSpace(display) == "" {
			display = b.IP
		}
		e.printf("\n--- %s (%s) ---\n", display, b.IP)
		if err := e.statusSingle(b.IP); err != nil {
			e.printf("Could not check status: %v\n", err)
		}
	}

	return nil
}

func (e *env) statusSingle(identifier string) error {
	ip, err := e.getBoxIP(identifier)
	if err != nil {
		return err
	}

	var resp statusResponse
	if err := e.requestJSON(http.MethodGet, e.url(ip, "/status"), nil, &resp); err != nil {
		return fmt.Errorf("could not connect to %s: %w", ip, err)
	}

	if !resp.Running {
		if resp.Command != nil || resp.LogContent != nil || resp.ExitCode != nil {
			command := "none"
			if resp.Command != nil && *resp.Command != "" {
				command = *resp.Command
			}
			exitCode := "unknown"
			if resp.ExitCode != nil {
				exitCode = strconv.Itoa(*resp.ExitCode)
			}
			e.printf("LAST RUN EXITED: %s (exit code: %s)\n", command, exitCode)
			if resp.LogContent != nil && *resp.LogContent != "" {
				e.println("\nRecent log output (last 50 lines):")
				for _, line := range tailLines(*resp.LogContent, 50) {
					e.println(line)
				}
			}
			_ = os.Remove(e.logCachePath(ip))
			return nil
		}
		e.println("IDLE: Ready to run commands")
		_ = os.Remove(e.logCachePath(ip))
		return nil
	}

	command := "none"
	if resp.Command != nil && *resp.Command != "" {
		command = *resp.Command
	}
	started := "n/a"
	if resp.StartedAt != nil && *resp.StartedAt != "" {
		started = *resp.StartedAt
	}

	e.printf("RUNNING: %s (started: %s)\n", command, started)

	if resp.LogContent == nil || *resp.LogContent == "" {
		return nil
	}

	cachePath := e.logCachePath(ip)
	newLines := splitLines(*resp.LogContent)

	oldContent, err := os.ReadFile(cachePath)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("failed to read log cache: %w", err)
		}
		if err := os.WriteFile(cachePath, []byte(*resp.LogContent), 0o644); err != nil {
			return fmt.Errorf("failed to write log cache: %w", err)
		}
		e.println("\nRecent log output (last 50 lines):")
		for _, line := range tailLines(*resp.LogContent, 50) {
			e.println(line)
		}
		return nil
	}

	oldLines := splitLines(string(oldContent))
	if len(newLines) > len(oldLines) {
		e.printf("\nNew log output (%d -> %d lines):\n", len(oldLines), len(newLines))
		for _, line := range newLines[len(oldLines):] {
			e.println(line)
		}
	}

	if err := os.WriteFile(cachePath, []byte(*resp.LogContent), 0o644); err != nil {
		return fmt.Errorf("failed to update log cache: %w", err)
	}

	return nil
}

func (e *env) getIdentity(ip string) (*identityResponse, error) {
	var resp identityResponse
	if err := e.requestJSON(http.MethodGet, e.url(ip, "/identity"), nil, &resp); err != nil {
		return nil, err
	}
	if strings.TrimSpace(resp.MAC) == "" {
		return nil, errors.New("empty MAC in response")
	}
	return &resp, nil
}

func (e *env) getBoxIP(identifier string) (string, error) {
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return "", errors.New("box name/IP required")
	}
	if isIPv4(identifier) {
		return identifier, nil
	}

	boxes, err := e.readBoxesOptional()
	if err != nil {
		return "", err
	}
	for _, b := range boxes {
		if b.IP == identifier {
			return b.IP, nil
		}
		if b.Host == identifier {
			return b.IP, nil
		}
		if b.Name != "" && b.Name == identifier {
			return b.IP, nil
		}
	}

	// Fall back to treating identifier as a hostname (e.g. box-01).
	return identifier, nil
}

func isIPv4(s string) bool {
	ip := net.ParseIP(s)
	return ip != nil && ip.To4() != nil
}

func firstIPv4ForHost(host string) (string, error) {
	ips, err := net.LookupIP(host)
	if err != nil {
		return "", err
	}
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return v4.String(), nil
		}
	}
	return "", fmt.Errorf("no IPv4 address found for host %s", host)
}

func lookupHostFromIP(ip string) (string, error) {
	names, err := net.LookupAddr(ip)
	if err != nil {
		return "", err
	}
	for _, name := range names {
		name = strings.TrimSuffix(strings.TrimSpace(name), ".")
		if strings.HasSuffix(name, ".local") {
			name = strings.TrimSuffix(name, ".local")
		}
		if name != "" {
			return name, nil
		}
	}
	return "", fmt.Errorf("no PTR hostname for %s", ip)
}

func (e *env) readBoxesRequired() ([]boxRecord, error) {
	boxes, err := e.readBoxesOptional()
	if err != nil {
		return nil, err
	}
	if boxes == nil {
		return nil, errors.New("no boxes discovered yet; run: rats_client_go scan")
	}
	return boxes, nil
}

func (e *env) readBoxesOptional() ([]boxRecord, error) {
	data, err := os.ReadFile(e.boxesFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read boxes cache: %w", err)
	}
	var boxes []boxRecord
	if err := json.Unmarshal(data, &boxes); err != nil {
		return nil, fmt.Errorf("failed to parse boxes cache: %w", err)
	}
	return boxes, nil
}

func (e *env) writeBoxes(boxes []boxRecord) error {
	if err := os.MkdirAll(e.cacheDir, 0o755); err != nil {
		return fmt.Errorf("failed to create cache dir: %w", err)
	}
	data, err := json.MarshalIndent(boxes, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode boxes cache: %w", err)
	}
	if err := os.WriteFile(e.boxesFile, data, 0o644); err != nil {
		return fmt.Errorf("failed to write boxes cache: %w", err)
	}
	return nil
}

func (e *env) logCachePath(ip string) string {
	safeIP := strings.ReplaceAll(ip, ":", "_")
	return filepath.Join(e.logDir, safeIP+".log")
}

func (e *env) url(ip, path string) string {
	if e.baseURL != "" {
		return strings.TrimRight(e.baseURL, "/") + path
	}
	return fmt.Sprintf("http://%s:%d%s", ip, e.port, path)
}

func (e *env) printf(format string, args ...any) {
	fmt.Fprintf(e.out, format, args...)
}

func (e *env) println(args ...any) {
	fmt.Fprintln(e.out, args...)
}

func (e *env) requestJSON(method, url string, body any, out any) error {
	var reqBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("failed to encode request: %w", err)
		}
		reqBody = bytes.NewReader(data)
	}

	req, err := http.NewRequest(method, url, reqBody)
	if err != nil {
		return fmt.Errorf("failed to build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := e.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respData, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}

	if resp.StatusCode >= 400 {
		var apiErr apiError
		if err := json.Unmarshal(respData, &apiErr); err == nil && strings.TrimSpace(apiErr.Detail) != "" {
			return fmt.Errorf("%s (%d)", apiErr.Detail, resp.StatusCode)
		}
		return fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(respData)))
	}

	if out != nil {
		if err := json.Unmarshal(respData, out); err != nil {
			return fmt.Errorf("failed to decode response JSON: %w", err)
		}
	}
	return nil
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return []string{}
	}
	return strings.Split(s, "\n")
}

func tailLines(s string, n int) []string {
	lines := splitLines(s)
	if len(lines) <= n {
		return lines
	}
	return lines[len(lines)-n:]
}

func must(err error) {
	if err != nil {
		die(err.Error())
	}
}

func die(msg string) {
	fmt.Fprintf(os.Stderr, "ERROR: %s\n", msg)
	os.Exit(1)
}

func usage() {
	fmt.Print(`RATS Box Client (Go) - Control RATS boxes via network

Usage:
  rats_client_go scan
  rats_client_go list
  rats_client_go status [box_name|ip]
  rats_client_go run <box_name|ip> <command>
  rats_client_go script <box_name|ip> <script> [args...]
  rats_client_go script <box_name|ip> --stream-source <local_path> [args...]
  rats_client_go prime <box_name|ip>
  rats_client_go stop <box_name|ip>
  rats_client_go update <box_name|ip> [branch]

Box name = OS hostname. To rename a box: SSH in and run
  sudo hostnamectl set-hostname <newname>

How 'run' works:
  Everything after <box_name|ip> is passed through to src/main_box_control.py.
  Example:
    rats_client_go run box-01 five_choice --mouse-id M123 --num-trials 30
  Avoid argument values with spaces for now. The server re-splits the command string,
  so values like --name "Five Choice Task" will not survive intact.

Examples:
  Discover boxes and cache their names/IPs:
    rats_client_go scan
    rats_client_go list
    rats_client_go status

  Run the main box control script through /run:
    rats_client_go run box-01 five_choice
    rats_client_go run box-01 five_choice --mouse-id M123 --num-trials 30

  Prime the food pump through /prime:
    rats_client_go prime box-01
    rats_client_go status box-01
    rats_client_go stop box-01

  Run any Python script under src through /script:
    rats_client_go script box-01 hardware_sanity.py
    rats_client_go script box-01 prime_pump.py stats
    rats_client_go script box-01 prime_pump.py long_running_test --total-target-iterations 1000

  Upload and run a local diagnostic script through /script:
    rats_client_go script box-01 --stream-source ./my_diag.py
    rats_client_go script box-01 --stream-source ./my_diag.py --target M123

  Check run progress and stop a run:
    rats_client_go status box-01
    rats_client_go stop box-01

  Update the Go server in place through /update:
    rats_client_go update box-01
    rats_client_go update box-01 feature-branch

Endpoints Covered By These Commands:
  GET    /identity    -> scan
  POST   /identity    -> name
  POST   /run         -> run
  POST   /script      -> script (remote path or --stream-source upload)
  POST   /prime       -> prime
  GET    /status      -> status
  DELETE /run         -> stop
  POST   /update      -> update
  local cache only    -> list, check-names
  direct only         -> GET /health (no dedicated client command)

Environment variables:
  RATS_PORT       Server port (default: 8000)
  RATS_NETWORK    Network prefix (default: 192.168.0)
  RATS_CACHE_DIR  Cache directory (default: os.UserCacheDir()/rats_client)
`)
}
