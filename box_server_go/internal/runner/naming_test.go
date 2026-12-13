package runner

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBuildRunName(t *testing.T) {
	ts := time.Date(2026, 5, 3, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name    string
		box     string
		mouse   string
		index   int
		want    string
	}{
		{"basic", "boxA", "M042", 42, "00042_20260503_120000_boxA_M042"},
		{"first run", "boxA", "M042", 1, "00001_20260503_120000_boxA_M042"},
		{"empty box defaults to unknown", "", "M042", 7, "00007_20260503_120000_unknown_M042"},
		{"empty mouse defaults to unknown", "boxA", "", 7, "00007_20260503_120000_boxA_unknown"},
		{"both empty", "", "", 1, "00001_20260503_120000_unknown_unknown"},
		{"sanitizes spaces and slashes in box", "Box A/1", "M042", 1, "00001_20260503_120000_Box_A_1_M042"},
		{"sanitizes mouse id", "boxA", "Mouse 42!", 1, "00001_20260503_120000_boxA_Mouse_42_"},
		{"preserves dot and dash", "box.A-1", "M.42-x", 1, "00001_20260503_120000_box.A-1_M.42-x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildRunName(ts, tc.box, tc.mouse, tc.index)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSanitizeNameField(t *testing.T) {
	cases := map[string]string{
		"":                "",
		"ok_name-1.2":     "ok_name-1.2",
		"with spaces":     "with_spaces",
		"a/b\\c":          "a_b_c",
		"semi;colon&pipe": "semi_colon_pipe",
		"héllo":           "h_llo",
	}
	for in, want := range cases {
		if got := sanitizeNameField(in); got != want {
			t.Errorf("sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExtractMouseID(t *testing.T) {
	cases := []struct {
		command string
		want    string
	}{
		{"five_choice --mouse-id M042", "M042"},
		{"five_choice --mouse-id=M042", "M042"},
		{"five_choice --num-trials 30 --mouse-id M042", "M042"},
		{"five_choice --num-trials 30 --mouse-id=M042 --inter-trial-interval 2.0", "M042"},
		{`five_choice --name "Five Choice Task" --mouse-id M042`, "M042"},
		{"five_choice", "unknown"},
		{"five_choice --mouse-id", "unknown"},
		{"", "unknown"},
		{"pd --mouse-id Mouse_007", "Mouse_007"},
	}
	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			if got := extractMouseID(tc.command); got != tc.want {
				t.Errorf("extractMouseID(%q) = %q, want %q", tc.command, got, tc.want)
			}
		})
	}
}

func TestResolveNextIndex(t *testing.T) {
	t.Run("empty dir", func(t *testing.T) {
		dir := t.TempDir()
		if got := resolveNextIndex(dir); got != 1 {
			t.Errorf("got %d, want 1", got)
		}
	})

	t.Run("missing dir", func(t *testing.T) {
		if got := resolveNextIndex("/nonexistent/path"); got != 1 {
			t.Errorf("got %d, want 1", got)
		}
	})

	t.Run("ignores legacy names", func(t *testing.T) {
		dir := t.TempDir()
		mkdir(t, dir, "20260503_120000_boxA")
		mkdir(t, dir, "session_log_old")
		if got := resolveNextIndex(dir); got != 1 {
			t.Errorf("got %d, want 1", got)
		}
	})

	t.Run("max + 1 from prefix", func(t *testing.T) {
		dir := t.TempDir()
		mkdir(t, dir, "00001_20260503_120000_boxA_M001")
		mkdir(t, dir, "00042_20260503_120000_boxA_M042")
		mkdir(t, dir, "00010_20260503_120000_boxA_M010")
		if got := resolveNextIndex(dir); got != 43 {
			t.Errorf("got %d, want 43", got)
		}
	})

	t.Run("scans multiple dirs", func(t *testing.T) {
		d1 := t.TempDir()
		d2 := t.TempDir()
		mkdir(t, d1, "00010_x")
		mkdir(t, d2, "00099_x")
		if got := resolveNextIndex(d1, d2); got != 100 {
			t.Errorf("got %d, want 100", got)
		}
	})

	t.Run("non-numeric prefix ignored", func(t *testing.T) {
		dir := t.TempDir()
		mkdir(t, dir, "abcde_20260503_120000_boxA_M042")
		mkdir(t, dir, "00005_20260503_120000_boxA_M005")
		if got := resolveNextIndex(dir); got != 6 {
			t.Errorf("got %d, want 6", got)
		}
	})
}

func mkdir(t *testing.T, parent, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(parent, name), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", name, err)
	}
}
