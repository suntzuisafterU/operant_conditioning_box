package updater

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	defaultBuildDir    = "build"
	defaultBinaryName  = "rats_server"
	defaultNextSuffix  = ".next"
	defaultGoCachePath = "/tmp/rats-go-cache"
)

type Result struct {
	Success       bool   `json:"success"`
	Message       string `json:"message"`
	RepoChanged   bool   `json:"repo_changed"`
	ServerChanged bool   `json:"server_changed"`
	Restarting    bool   `json:"restarting"`
	CommitBefore  string `json:"commit_before,omitempty"`
	CommitAfter   string `json:"commit_after,omitempty"`
}

type Updater interface {
	Update(branch string) (*Result, error)
}

type commandRunner interface {
	Run(dir string, env []string, name string, args ...string) error
	Output(dir string, env []string, name string, args ...string) ([]byte, error)
}

type execRunner struct{}

func (execRunner) Run(dir string, env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s failed: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return nil
}

func (execRunner) Output(dir string, env []string, name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s %s failed: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

type Config struct {
	RepoRoot       string
	CurrentExePath string
	Args           []string
	Env            []string
	BuildDir       string
	BinaryName     string
}

type RealUpdater struct {
	repoRoot       string
	currentExePath string
	args           []string
	env            []string
	buildDir       string
	binaryName     string
	runner         commandRunner
	sleepFn        func(time.Duration)
	execFn         func(string, []string, []string) error
	logf           func(string, ...any)
}

func New(cfg Config) *RealUpdater {
	buildDir := cfg.BuildDir
	if buildDir == "" {
		buildDir = defaultBuildDir
	}
	binaryName := cfg.BinaryName
	if binaryName == "" {
		binaryName = defaultBinaryName
	}
	return &RealUpdater{
		repoRoot:       cfg.RepoRoot,
		currentExePath: cfg.CurrentExePath,
		args:           append([]string(nil), cfg.Args...),
		env:            append([]string(nil), cfg.Env...),
		buildDir:       buildDir,
		binaryName:     binaryName,
		runner:         execRunner{},
		sleepFn:        time.Sleep,
		execFn:         func(path string, args []string, env []string) error { return syscall.Exec(path, args, env) },
		logf:           log.Printf,
	}
}

func (u *RealUpdater) Update(branch string) (*Result, error) {
	if strings.TrimSpace(u.repoRoot) == "" {
		return nil, errors.New("repo root is not configured")
	}

	serverDir := filepath.Join(u.repoRoot, "box_server_go")
	nextBinaryPath := filepath.Join(serverDir, u.buildDir, u.binaryName+defaultNextSuffix)

	commitBefore, err := u.gitCommit()
	if err != nil {
		return nil, err
	}

	if branch = strings.TrimSpace(branch); branch != "" {
		if err := u.runner.Run(u.repoRoot, nil, "git", "checkout", branch); err != nil {
			return nil, err
		}
	}

	if err := u.runner.Run(u.repoRoot, nil, "git", "pull", "--ff-only"); err != nil {
		return nil, err
	}

	commitAfter, err := u.gitCommit()
	if err != nil {
		return nil, err
	}

	buildPath := os.Getenv("PATH")
	if !strings.Contains(buildPath, "/usr/local/go/bin") {
		if buildPath == "" {
			buildPath = "/usr/local/go/bin"
		} else {
			buildPath = buildPath + ":/usr/local/go/bin"
		}
	}
	buildEnv := []string{
		"GOCACHE=" + defaultGoCachePath,
		"PATH=" + buildPath,
	}
	if err := u.runner.Run(serverDir, buildEnv, "make", "build", "BINARY_NAME="+u.binaryName+defaultNextSuffix); err != nil {
		return nil, err
	}

	repoChanged := commitBefore != commitAfter
	serverChanged, err := u.serverChanged(commitBefore, commitAfter)
	if err != nil {
		return nil, err
	}

	result := &Result{
		Success:       true,
		RepoChanged:   repoChanged,
		ServerChanged: serverChanged,
		Restarting:    serverChanged,
		CommitBefore:  commitBefore,
		CommitAfter:   commitAfter,
	}

	if !serverChanged {
		result.Message = "Repository updated; running Go server binary is unchanged"
		_ = os.Remove(nextBinaryPath)
		return result, nil
	}

	result.Message = "Repository updated; Go server binary changed and restart has been scheduled"
	go u.applyAfterResponse(nextBinaryPath)
	return result, nil
}

func (u *RealUpdater) gitCommit() (string, error) {
	output, err := u.runner.Output(u.repoRoot, nil, "git", "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

func (u *RealUpdater) serverChanged(commitBefore, commitAfter string) (bool, error) {
	if commitBefore == "" || commitAfter == "" || commitBefore == commitAfter {
		return false, nil
	}
	output, err := u.runner.Output(u.repoRoot, nil, "git", "diff", "--name-only", commitBefore, commitAfter, "--", "box_server_go")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(output)) != "", nil
}

func (u *RealUpdater) applyAfterResponse(nextBinaryPath string) {
	u.sleepFn(750 * time.Millisecond)

	if strings.TrimSpace(u.currentExePath) == "" {
		u.logf("update: current executable path is not configured")
		return
	}
	if err := copyFile(nextBinaryPath, u.currentExePath, 0o755); err != nil {
		u.logf("update: failed to replace installed server binary: %v", err)
		return
	}
	_ = os.Remove(nextBinaryPath)

	env := u.env
	if len(env) == 0 {
		env = os.Environ()
	}
	args := u.args
	if len(args) == 0 {
		args = []string{u.currentExePath}
	}

	if err := u.execFn(u.currentExePath, args, env); err != nil {
		u.logf("update: failed to exec new server binary: %v", err)
	}
}

func copyFile(src, dst string, mode os.FileMode) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, mode)
}
