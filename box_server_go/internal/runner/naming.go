// Naming convention for run dirs, log files, and (later) video files.
//
// Every run produces one canonical name string that is reused as:
//   - the run-dir basename under ~/rats_data/
//   - the log filename stem inside that dir (replaces the old session.log)
//   - the video filename stem in ~/rats_videos/ (Phase 2+)
//
// Format:
//
//	<5-digit-idx>_<YYYYMMDD_HHMMSS>_<box-name>_<mouse-id>
//
// The index is monotonic across runs and is derived at run-start from the
// highest existing index in the data and video dirs, so eviction of older
// videos can never lower future indexes (the highest is always preserved
// in ~/rats_data/, which is never evicted).
package runner

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// indexDigits is the zero-padded width of the run-index prefix.
	// Five digits gives room for 99,999 runs per box; widening this format
	// later requires a one-shot rename of historical run dirs to keep
	// lexicographic sort order matching numeric order.
	indexDigits = 5
)

// indexPrefixRe matches the leading "NNNNN_" of a canonical run name.
var indexPrefixRe = regexp.MustCompile(`^(\d{5})_`)

// buildRunName produces the canonical name for a new run.
// Empty boxName or mouseID fall back to "unknown" so the name shape is
// always five underscore-separated fields.
func buildRunName(t time.Time, boxName, mouseID string, index int) string {
	if boxName == "" {
		boxName = "unknown"
	}
	if mouseID == "" {
		mouseID = "unknown"
	}
	return fmt.Sprintf("%0*d_%s_%s_%s",
		indexDigits, index,
		t.Format("20060102_150405"),
		sanitizeNameField(boxName),
		sanitizeNameField(mouseID),
	)
}

// sanitizeNameField replaces any character outside [A-Za-z0-9_.-] with _.
// Used on the box name and mouse id so user input can't introduce path
// separators or shell metacharacters into filenames.
func sanitizeNameField(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z',
			r >= 'a' && r <= 'z',
			r >= '0' && r <= '9',
			r == '_', r == '.', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}

// extractMouseID scans the shell-split command tokens for `--mouse-id <v>`
// or `--mouse-id=<v>` and returns the value. Returns "unknown" if no
// such flag is present.
func extractMouseID(command string) string {
	tokens := shellSplit(command)
	for i, tok := range tokens {
		if tok == "--mouse-id" {
			if i+1 < len(tokens) {
				return tokens[i+1]
			}
			return "unknown"
		}
		if strings.HasPrefix(tok, "--mouse-id=") {
			return strings.TrimPrefix(tok, "--mouse-id=")
		}
	}
	return "unknown"
}

// resolveNextIndex scans the given directories for entries whose names
// start with a 5-digit underscore prefix and returns max+1. The first
// run with no prior history returns 1. Missing or unreadable directories
// are silently skipped so a fresh box (no rats_videos/ yet) still works.
func resolveNextIndex(dirs ...string) int {
	max := 0
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			m := indexPrefixRe.FindStringSubmatch(e.Name())
			if m == nil {
				continue
			}
			n, err := strconv.Atoi(m[1])
			if err != nil {
				continue
			}
			if n > max {
				max = n
			}
		}
	}
	return max + 1
}
