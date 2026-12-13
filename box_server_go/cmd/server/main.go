// RATS Box Server - FastAPI-equivalent HTTP server in Go.
//
// Endpoints:
//   - GET  /identity  - Get box MAC address and human-readable name
//   - POST /run       - Start a control script subprocess
//   - GET  /status    - Get current run status and log content
//   - DELETE /run     - Stop current run and return final log content
//   - GET  /health    - Health check
//
// Usage:
//
//	go run ./cmd/server
//	go run ./cmd/server --port 8080 --script-path /path/to/main_box_control.py
//
// Build for Raspberry Pi:
//
//	GOOS=linux GOARCH=arm64 go build -o rats_server ./cmd/server
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"box_server/internal/config"
	"box_server/internal/handlers"
	"box_server/internal/hwlock"
	"box_server/internal/recdebug"
	"box_server/internal/recorder"
	"box_server/internal/runner"
	"box_server/internal/updater"
	"box_server/internal/videos"
)

type serverConfig struct {
	port          int
	host          string
	scriptPath    string
	primePumpPath string
	dataDir       string
	iface         string
	cameraDevice  string
	videoDir      string
	videoCapBytes int64
	recDebugLog   string

	// for testing.
	mockLog string
}

func parseConfig(args []string) serverConfig {
	fs := flag.NewFlagSet("rats-server", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	cfg := serverConfig{}
	fs.IntVar(&cfg.port, "port", 8000, "Port to listen on")
	fs.StringVar(&cfg.host, "host", "0.0.0.0", "Host to bind to")
	fs.StringVar(&cfg.scriptPath, "script-path", "", "Path to main_box_control.py")
	fs.StringVar(&cfg.primePumpPath, "prime-pump-path", "", "Path to prime_pump.py (default: auto-derived from script-path)")
	fs.StringVar(&cfg.dataDir, "data-dir", "", "Base directory for run data (default: ~/rats_data)")
	fs.StringVar(&cfg.iface, "interface", config.DefaultInterface, "Network interface for MAC address")
	fs.StringVar(&cfg.cameraDevice, "camera-device", "/dev/video0", "V4L2 camera device path; empty disables recording")
	fs.StringVar(&cfg.videoDir, "video-dir", "", "Directory for recorded MP4 files (default: ~/rats_videos); empty disables recording")
	fs.StringVar(&cfg.recDebugLog, "rec-debug-log", "", "Optional path for the recording-pipeline debug log (default: <video-dir>/recorder-debug.log when recording is enabled). Empty + recording disabled = debug lines go to the main server log only.")

	capFlag := byteSize{Value: videos.DefaultCapBytes}
	fs.Var(&capFlag, "video-cap-bytes", "Eviction cap for the videos dir; accepts plain bytes or K/M/G/Ki/Mi/Gi/MB/GB suffixes (default 10G)")

	fs.StringVar(&cfg.mockLog, "mock-log", "", "Optional path to the mock log file for use when testing")

	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "RATS Box Server - HTTP server for Raspberry Pi box control\n\n")
		fmt.Fprintf(fs.Output(), "Usage:\n  rats-server [flags]\n\nFlags:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			os.Exit(0)
		}
		os.Exit(2)
	}

	cfg.videoCapBytes = capFlag.Value

	if cfg.scriptPath == "" {
		cfg.scriptPath = resolveScriptPath(defaultScriptCandidates())
	}

	if cfg.primePumpPath == "" && cfg.scriptPath != "" {
		cfg.primePumpPath = filepath.Join(filepath.Dir(cfg.scriptPath), "prime_pump.py")
	}

	return cfg
}

func defaultScriptCandidates() []string {
	return []string{
		"../src/main_box_control.py",
		"src/main_box_control.py",
		"/home/pi/RATS/src/main_box_control.py",
	}
}

func resolveScriptPath(candidates []string) string {
	for _, candidate := range candidates {
		abs, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		if _, err := os.Stat(abs); err == nil {
			return abs
		}
	}
	return ""
}

func buildMux(h *handlers.Handlers) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /identity", h.GetIdentity)
	mux.HandleFunc("POST /run", h.StartRun)
	mux.HandleFunc("POST /script", h.RunScript)
	mux.HandleFunc("GET /status", h.GetStatus)
	mux.HandleFunc("DELETE /run", h.StopRun)
	mux.HandleFunc("POST /prime", h.PrimePump)
	mux.HandleFunc("POST /update", h.UpdateServer)
	mux.HandleFunc("GET /health", h.HealthCheck)
	mux.HandleFunc("GET /commands", h.GetCommands)
	mux.HandleFunc("GET /version", h.GetVersion)
	mux.HandleFunc("GET /videos", h.ListVideos)
	mux.HandleFunc("GET /videos/{hash}", h.GetVideo)
	return mux
}

func computeVersion(repoRoot string) string {
	cmd := exec.Command("git", "rev-parse", "--short", "HEAD")
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func deriveRepoRoot(scriptPath string) string {
	if scriptPath == "" {
		if cwd, err := os.Getwd(); err == nil {
			return cwd
		}
		return ""
	}
	return filepath.Dir(filepath.Dir(scriptPath))
}

// buildRecorder returns the ffmpeg-backed Starter and the resolved
// video directory, or (nil, "") if recording should be disabled. The
// runner treats nil/empty as "don't record".
func buildRecorder(cfg serverConfig) (recorder.Starter, string) {
	if cfg.cameraDevice == "" {
		return nil, ""
	}
	videoDir := cfg.videoDir
	if videoDir == "" {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return nil, ""
		}
		videoDir = filepath.Join(homeDir, "rats_videos")
	}
	return recorder.NewFFmpegStarter(cfg.cameraDevice), videoDir
}

func deriveSrcRoot(scriptPath string) string {
	if scriptPath == "" {
		return ""
	}
	return filepath.Dir(scriptPath)
}

func main() {
	cfg := parseConfig(os.Args[1:])

	// Auto-detect script path if not provided (only in non-mock mode)
	if cfg.mockLog == "" && cfg.scriptPath == "" {
		// Try to find it relative to the executable or in common locations
		candidates := []string{
			"../src/main_box_control.py",
			"src/main_box_control.py",
			"/home/pi/RATS/src/main_box_control.py",
		}
		for _, candidate := range candidates {
			if abs, err := filepath.Abs(candidate); err == nil {
				if _, err := os.Stat(abs); err == nil {
					cfg.scriptPath = abs
					break
				}
			}
		}
	}

	// Create run manager (real or mock). videoMgr is hoisted so the
	// handlers wiring below can attach it as the GET /videos backend.
	var rm runner.Runner
	var videoMgr *videos.Manager
	if cfg.mockLog != "" {
		// Verify mock log file exists
		if _, err := os.Stat(cfg.mockLog); os.IsNotExist(err) {
			log.Fatalf("Mock log file not found: %s", cfg.mockLog)
		}
		rm = runner.NewMockRunManager(cfg.dataDir, cfg.mockLog)
		log.Printf("MOCK MODE: Using sample log from %s", cfg.mockLog)
	} else {
		recStarter, videoDir := buildRecorder(cfg)

		// Open the dedicated recorder-debug log. Default location lives
		// next to the videos so a single `ls ~/rats_videos/` shows MP4s
		// + sidecars + the diagnostic log together.
		recLogPath := cfg.recDebugLog
		if recLogPath == "" && videoDir != "" {
			recLogPath = filepath.Join(videoDir, "recorder-debug.log")
		}
		if err := recdebug.Init(recLogPath); err != nil {
			log.Printf("WARNING: failed to open recorder debug log %q: %v (debug lines will go to main log)", recLogPath, err)
		} else if recLogPath != "" {
			log.Printf("Recorder debug log: %s", recLogPath)
		}
		defer recdebug.Close()

		var notifier videos.Notifier
		if recStarter != nil {
			cap := cfg.videoCapBytes
			if cap <= 0 {
				cap = videos.DefaultCapBytes
			}
			mgr, err := videos.New(videoDir, cap)
			if err != nil {
				log.Fatalf("videos manager: %v", err)
			}
			mgr.Start()
			defer mgr.Stop()
			notifier = mgr
			videoMgr = mgr
			log.Printf("Videos manager started: dir=%s cap=%d bytes", videoDir, cap)
		}
		recdebug.Logf("buildRecorder: cameraDevice=%q videoDir=%q recStarter=%T", cfg.cameraDevice, videoDir, recStarter)
		rrm := runner.NewRunManager(cfg.dataDir, cfg.scriptPath, recStarter, videoDir, notifier)
		rm = rrm
		if recStarter == nil {
			log.Printf("Recording disabled (camera-device empty or video-dir resolution failed)")
			recdebug.Logf("notifier=%T videoMgr=%v - downstream pipeline inactive", notifier, videoMgr != nil)
		} else {
			log.Printf("Recording enabled: device=%s video-dir=%s", cfg.cameraDevice, videoDir)
			recdebug.Logf("notifier=%T videoMgr=%v", notifier, videoMgr != nil)
			if err := recStarter.Probe(); err != nil {
				log.Printf("WARNING: recorder probe failed: %v", err)
				log.Printf("WARNING: runs will start but no MP4 will be written until this is fixed")
				rrm.SetRecorderHealth(err.Error())
			} else {
				log.Printf("Recorder probe ok (binary + encoder available)")
			}
		}
	}

	// Create hardware lock (shared across all hardware-touching endpoints)
	hwLock := hwlock.New()

	// Create handlers
	repoRoot := deriveRepoRoot(cfg.scriptPath)
	exePath, _ := os.Executable()
	up := updater.New(updater.Config{
		RepoRoot:       repoRoot,
		CurrentExePath: exePath,
		Args:           os.Args,
		Env:            os.Environ(),
	})
	h := handlers.New(rm, hwLock, cfg.iface, cfg.primePumpPath, deriveSrcRoot(cfg.scriptPath), computeVersion(repoRoot), up)
	if videoMgr != nil {
		h.SetVideoStore(videoMgr)
	}
	mux := buildMux(h)

	// Start server
	addr := fmt.Sprintf("%s:%d", cfg.host, cfg.port)
	log.Printf("RATS Box Server starting on %s", addr)
	if cfg.scriptPath != "" {
		log.Printf("Script path: %s", cfg.scriptPath)
	} else {
		log.Printf("Warning: No script path configured")
	}

	log.Printf("Data directory: %s", func() string {
		if cfg.dataDir != "" {
			return cfg.dataDir
		}
		homeDir, _ := os.UserHomeDir()
		return filepath.Join(homeDir, "rats_data")
	}())

	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}
