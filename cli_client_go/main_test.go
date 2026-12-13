package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func testEnv(t *testing.T) (*env, *bytes.Buffer) {
	t.Helper()

	cacheDir := t.TempDir()
	out := &bytes.Buffer{}
	e := &env{
		port:      defaultPort,
		network:   defaultNetwork,
		cacheDir:  cacheDir,
		boxesFile: filepath.Join(cacheDir, "boxes.json"),
		logDir:    filepath.Join(cacheDir, "log_cache"),
		baseURL:   "http://example.test",
		out:       out,
		http:      &http.Client{},
	}
	if err := os.MkdirAll(e.logDir, 0o755); err != nil {
		t.Fatalf("failed to create log dir: %v", err)
	}
	e.identityLookup = e.getIdentity
	e.lookupIPv4 = firstIPv4ForHost
	e.reverseLookup = lookupHostFromIP
	return e, out
}

func TestRunPostsCommandAndPrintsSummary(t *testing.T) {
	var gotMethod, gotPath, gotContentType, gotCommand string

	e, out := testEnv(t)
	e.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotContentType = r.Header.Get("Content-Type")

		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("failed to decode request body: %v", err)
		}
		gotCommand = body["command"]

		return jsonResponse(http.StatusOK, `{"success":true,"pid":123,"run_dir":"/tmp/run","log_path":"/tmp/run/session.log","full_command":"python3 main_box_control.py five_choice --mouse-id M123"}`), nil
	})

	if err := e.run("box-01", "five_choice --mouse-id M123"); err != nil {
		t.Fatalf("run returned error: %v", err)
	}

	if gotMethod != http.MethodPost {
		t.Fatalf("expected POST, got %s", gotMethod)
	}
	if gotPath != "/run" {
		t.Fatalf("expected path /run, got %s", gotPath)
	}
	if gotContentType != "application/json" {
		t.Fatalf("expected json content-type, got %q", gotContentType)
	}
	if gotCommand != "five_choice --mouse-id M123" {
		t.Fatalf("expected command to round-trip, got %q", gotCommand)
	}

	output := out.String()
	if !strings.Contains(output, "Started successfully (PID: 123)") {
		t.Fatalf("expected PID in output, got %q", output)
	}
	if !strings.Contains(output, "Data directory: /tmp/run") {
		t.Fatalf("expected run dir in output, got %q", output)
	}
}

func TestScriptPostsScriptEndpointAndPrintsSummary(t *testing.T) {
	var gotMethod, gotPath, gotScript, gotArgs string

	e, out := testEnv(t)
	e.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotMethod = r.Method
		gotPath = r.URL.Path

		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("failed to decode request body: %v", err)
		}
		gotScript = body["script"]
		gotArgs = body["args"]

		return jsonResponse(http.StatusOK, `{"success":true,"pid":124,"run_dir":"/tmp/script","log_path":"/tmp/script/session.log","full_command":"python3 /home/pi/RATS/src/hardware_sanity.py --quick"}`), nil
	})

	if err := e.runScript("box-01", "hardware_sanity.py", "--quick", ""); err != nil {
		t.Fatalf("runScript returned error: %v", err)
	}

	if gotMethod != http.MethodPost {
		t.Fatalf("expected POST, got %s", gotMethod)
	}
	if gotPath != "/script" {
		t.Fatalf("expected path /script, got %s", gotPath)
	}
	if gotScript != "hardware_sanity.py" {
		t.Fatalf("expected script to round-trip, got %q", gotScript)
	}
	if gotArgs != "--quick" {
		t.Fatalf("expected args to round-trip, got %q", gotArgs)
	}

	output := out.String()
	if !strings.Contains(output, "Script started successfully (PID: 124)") {
		t.Fatalf("expected script output, got %q", output)
	}
}

func TestPrimePostsPrimeEndpoint(t *testing.T) {
	var gotMethod, gotPath string

	e, out := testEnv(t)
	e.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		return jsonResponse(http.StatusOK, `{"success":true,"pid":77,"run_dir":"/tmp/prime","log_path":"/tmp/prime/session.log","full_command":"python3 prime_pump.py prime --no-confirm"}`), nil
	})

	if err := e.prime("box-02"); err != nil {
		t.Fatalf("prime returned error: %v", err)
	}

	if gotMethod != http.MethodPost {
		t.Fatalf("expected POST, got %s", gotMethod)
	}
	if gotPath != "/prime" {
		t.Fatalf("expected path /prime, got %s", gotPath)
	}
	if !strings.Contains(out.String(), "Pump priming started (PID: 77)") {
		t.Fatalf("expected prime output, got %q", out.String())
	}
}

func TestUpdatePostsUpdateEndpoint(t *testing.T) {
	var gotMethod, gotPath string

	e, out := testEnv(t)
	e.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		return jsonResponse(http.StatusOK, `{"success":true,"message":"Repository updated; Go server binary changed and restart has been scheduled","repo_changed":true,"server_changed":true,"restarting":true,"commit_before":"old","commit_after":"new"}`), nil
	})

	if err := e.update("box-9", ""); err != nil {
		t.Fatalf("update returned error: %v", err)
	}

	if gotMethod != http.MethodPost {
		t.Fatalf("expected POST, got %s", gotMethod)
	}
	if gotPath != "/update" {
		t.Fatalf("expected path /update, got %s", gotPath)
	}
	output := out.String()
	if !strings.Contains(output, "Update request accepted for box-9") {
		t.Fatalf("expected update summary, got %q", output)
	}
	if !strings.Contains(output, "Server is restarting to apply the new binary.") {
		t.Fatalf("expected restart message, got %q", output)
	}
}

func TestStatusSingleCachesInitialLogAndPrintsOnlyNewLinesOnNextPoll(t *testing.T) {
	var calls int

	e, out := testEnv(t)
	e.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		switch calls {
		case 1:
			return jsonResponse(http.StatusOK, `{"running":true,"command":"five_choice","started_at":"2026-03-30T12:00:00Z","log_content":"line1\nline2\n"}`), nil
		case 2:
			return jsonResponse(http.StatusOK, `{"running":true,"command":"five_choice","started_at":"2026-03-30T12:00:00Z","log_content":"line1\nline2\nline3\nline4\n"}`), nil
		default:
			t.Fatalf("unexpected extra status call: %d", calls)
			return nil, nil
		}
	})

	if err := e.statusSingle("box-01"); err != nil {
		t.Fatalf("first statusSingle returned error: %v", err)
	}

	firstOutput := out.String()
	if !strings.Contains(firstOutput, "Recent log output (last 50 lines):") {
		t.Fatalf("expected initial recent log output, got %q", firstOutput)
	}
	if !strings.Contains(firstOutput, "line1") || !strings.Contains(firstOutput, "line2") {
		t.Fatalf("expected initial log lines, got %q", firstOutput)
	}

	cachePath := e.logCachePath("box-01")
	cacheData, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("expected log cache file: %v", err)
	}
	if string(cacheData) != "line1\nline2\n" {
		t.Fatalf("unexpected initial cache content: %q", string(cacheData))
	}

	out.Reset()
	if err := e.statusSingle("box-01"); err != nil {
		t.Fatalf("second statusSingle returned error: %v", err)
	}

	secondOutput := out.String()
	if !strings.Contains(secondOutput, "New log output (2 -> 4 lines):") {
		t.Fatalf("expected delta log output, got %q", secondOutput)
	}
	if strings.Contains(secondOutput, "line1") || strings.Contains(secondOutput, "line2") {
		t.Fatalf("expected only new lines in second output, got %q", secondOutput)
	}
	if !strings.Contains(secondOutput, "line3") || !strings.Contains(secondOutput, "line4") {
		t.Fatalf("expected appended lines in second output, got %q", secondOutput)
	}
}

func TestStatusSingleShowsLastExitWhenNotRunning(t *testing.T) {
	e, out := testEnv(t)
	e.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusOK, `{"running":false,"command":"five_choice broken","exit_code":2,"log_content":"usage: bad args\n"}`), nil
	})

	if err := e.statusSingle("box-01"); err != nil {
		t.Fatalf("statusSingle returned error: %v", err)
	}

	output := out.String()
	if !strings.Contains(output, "LAST RUN EXITED: five_choice broken (exit code: 2)") {
		t.Fatalf("expected last-exit summary, got %q", output)
	}
	if !strings.Contains(output, "usage: bad args") {
		t.Fatalf("expected log tail, got %q", output)
	}
}

func TestStopPrintsTailAndClearsLogCache(t *testing.T) {
	e, out := testEnv(t)
	e.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodDelete {
			t.Fatalf("expected DELETE, got %s", r.Method)
		}
		if r.URL.Path != "/run" {
			t.Fatalf("expected path /run, got %s", r.URL.Path)
		}
		return jsonResponse(http.StatusOK, `{"stopped":true,"exit_code":0,"log_path":"/tmp/run/session.log","run_dir":"/tmp/run","log_content":"a\nb\nc\n"}`), nil
	})

	cachePath := e.logCachePath("box-01")
	if err := os.WriteFile(cachePath, []byte("old log"), 0o644); err != nil {
		t.Fatalf("failed to seed log cache: %v", err)
	}

	if err := e.stop("box-01"); err != nil {
		t.Fatalf("stop returned error: %v", err)
	}

	output := out.String()
	if !strings.Contains(output, "Stopped (exit code: 0)") {
		t.Fatalf("expected stop summary, got %q", output)
	}
	if !strings.Contains(output, "Final log (last 20 lines):") {
		t.Fatalf("expected final log section, got %q", output)
	}
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Fatalf("expected log cache to be removed, stat err=%v", err)
	}
}

func TestScanUsesInjectedLookupAndWritesBoxesCache(t *testing.T) {
	e, out := testEnv(t)
	e.identityLookup = func(host string) (*identityResponse, error) {
		switch host {
		case "box-01":
			return &identityResponse{MAC: "aa:bb", Name: "Alpha"}, nil
		case "box-02":
			return &identityResponse{MAC: "cc:dd", Name: ""}, nil
		default:
			return nil, fmt.Errorf("not found")
		}
	}
	e.lookupIPv4 = func(host string) (string, error) {
		switch host {
		case "box-01":
			return "192.168.0.11", nil
		case "box-02":
			return "192.168.0.12", nil
		default:
			return "", fmt.Errorf("no ip")
		}
	}
	e.reverseLookup = func(ip string) (string, error) {
		return "", fmt.Errorf("unused")
	}

	if err := e.scan(); err != nil {
		t.Fatalf("scan returned error: %v", err)
	}

	var boxes []boxRecord
	data, err := os.ReadFile(e.boxesFile)
	if err != nil {
		t.Fatalf("failed to read boxes cache: %v", err)
	}
	if err := json.Unmarshal(data, &boxes); err != nil {
		t.Fatalf("failed to decode boxes cache: %v", err)
	}

	if len(boxes) != 2 {
		t.Fatalf("expected 2 boxes, got %d", len(boxes))
	}
	if boxes[0].Host != "box-01" || boxes[0].IP != "192.168.0.11" || boxes[0].MAC != "aa:bb" {
		t.Fatalf("unexpected first box record: %+v", boxes[0])
	}
	if boxes[1].Host != "box-02" || boxes[1].IP != "192.168.0.12" || boxes[1].MAC != "cc:dd" {
		t.Fatalf("unexpected second box record: %+v", boxes[1])
	}

	output := out.String()
	if !strings.Contains(output, "Found 2 box(es). Saved to") {
		t.Fatalf("expected scan summary, got %q", output)
	}
	if !strings.Contains(output, "Stopped discovery at box-03/box-03.local") {
		t.Fatalf("expected scan to stop at first missing box, got %q", output)
	}
}

func TestParseScriptArgs(t *testing.T) {
	t.Run("remote script no args", func(t *testing.T) {
		script, args, content, err := parseScriptArgs([]string{"hardware_sanity.py"})
		if err != nil || script != "hardware_sanity.py" || args != "" || content != "" {
			t.Fatalf("got script=%q args=%q content=%q err=%v", script, args, content, err)
		}
	})

	t.Run("remote script with args", func(t *testing.T) {
		script, args, content, err := parseScriptArgs([]string{"hardware_sanity.py", "--quick", "--verbose"})
		if err != nil || script != "hardware_sanity.py" || args != "--quick --verbose" || content != "" {
			t.Fatalf("got script=%q args=%q content=%q err=%v", script, args, content, err)
		}
	})

	t.Run("stream source reads file and uses basename", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "my_diag.py")
		if err := os.WriteFile(f, []byte("print('hi')"), 0o644); err != nil {
			t.Fatalf("failed to write temp file: %v", err)
		}
		script, args, content, err := parseScriptArgs([]string{"--stream-source", f})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if script != "my_diag.py" {
			t.Fatalf("expected basename 'my_diag.py', got %q", script)
		}
		if content != "print('hi')" {
			t.Fatalf("expected file content, got %q", content)
		}
		if args != "" {
			t.Fatalf("expected empty args, got %q", args)
		}
	})

	t.Run("stream source with surrounding args", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "my_diag.py")
		os.WriteFile(f, []byte("x"), 0o644)
		script, args, content, err := parseScriptArgs([]string{"--verbose", "--stream-source", f, "--target", "M123"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if script != "my_diag.py" {
			t.Fatalf("expected basename, got %q", script)
		}
		if args != "--verbose --target M123" {
			t.Fatalf("expected remaining args, got %q", args)
		}
		if content != "x" {
			t.Fatalf("expected content, got %q", content)
		}
	})

	t.Run("stream source missing path arg", func(t *testing.T) {
		_, _, _, err := parseScriptArgs([]string{"--stream-source"})
		if err == nil || !strings.Contains(err.Error(), "--stream-source requires") {
			t.Fatalf("expected --stream-source error, got %v", err)
		}
	})

	t.Run("stream source non-py file", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "script.sh")
		os.WriteFile(f, []byte("#!/bin/sh"), 0o644)
		_, _, _, err := parseScriptArgs([]string{"--stream-source", f})
		if err == nil || !strings.Contains(err.Error(), "must be a .py file") {
			t.Fatalf("expected .py error, got %v", err)
		}
	})

	t.Run("stream source file not found", func(t *testing.T) {
		_, _, _, err := parseScriptArgs([]string{"--stream-source", "/nonexistent/file.py"})
		if err == nil || !strings.Contains(err.Error(), "failed to read source file") {
			t.Fatalf("expected read error, got %v", err)
		}
	})

	t.Run("empty args", func(t *testing.T) {
		_, _, _, err := parseScriptArgs([]string{})
		if err == nil {
			t.Fatal("expected error for empty args")
		}
	})
}

func TestRunScriptSendsContentWhenProvided(t *testing.T) {
	var gotScript, gotContent, gotArgs string

	e, out := testEnv(t)
	e.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		gotScript = body["script"]
		gotContent = body["script_content"]
		gotArgs = body["args"]
		return jsonResponse(http.StatusOK, `{"success":true,"pid":99,"run_dir":"/tmp/s","log_path":"/tmp/s/session.log","full_command":"python3 my_diag.py"}`), nil
	})

	if err := e.runScript("box-01", "my_diag.py", "--flag", "print('hi')"); err != nil {
		t.Fatalf("runScript returned error: %v", err)
	}

	if gotScript != "my_diag.py" {
		t.Fatalf("expected script 'my_diag.py', got %q", gotScript)
	}
	if gotContent != "print('hi')" {
		t.Fatalf("expected content to be sent, got %q", gotContent)
	}
	if gotArgs != "--flag" {
		t.Fatalf("expected args '--flag', got %q", gotArgs)
	}
	if !strings.Contains(out.String(), "Script started successfully (PID: 99)") {
		t.Fatalf("expected output, got %q", out.String())
	}
}

func TestRunScriptOmitsContentWhenEmpty(t *testing.T) {
	var gotBody map[string]string

	e, _ := testEnv(t)
	e.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		return jsonResponse(http.StatusOK, `{"success":true,"pid":1,"run_dir":"/tmp","log_path":"/tmp/s.log","full_command":"python3 foo.py"}`), nil
	})

	e.runScript("box-01", "foo.py", "", "")

	if _, ok := gotBody["script_content"]; ok {
		t.Fatalf("expected script_content absent when empty, but it was present")
	}
}

func TestRequestJSONFormatsAPIDetailErrors(t *testing.T) {
	e, _ := testEnv(t)
	e.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusConflict, `{"detail":"hardware is busy"}`), nil
	})

	var out map[string]any
	err := e.requestJSON(http.MethodPost, e.url("box-01", "/run"), map[string]string{"command": "x"}, &out)
	if err == nil {
		t.Fatal("expected requestJSON to return an error")
	}
	if err.Error() != "hardware is busy (409)" {
		t.Fatalf("unexpected error: %v", err)
	}
}
