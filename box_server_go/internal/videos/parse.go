package videos

import (
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// canonicalNameRe captures the structured fields of a canonical run
// filename. The first three fields have fixed shape; the remainder
// (box + mouse) is split heuristically on the *last* underscore in the
// suffix, which is correct as long as the mouse id contains no
// underscores. Boot rescan only uses this for orphan files where we
// have no other source of metadata; for normal runs the runner passes
// the meta directly via NotifyClosed.
var canonicalNameRe = regexp.MustCompile(`^(\d{5})_(\d{8})_(\d{6})_(.+)\.mp4$`)

type parsedName struct {
	Index     int
	StartedAt time.Time
	BoxName   string
	MouseID   string
}

// parseFilename extracts what it can from a canonical .mp4 name.
// Returns ok=false if the name doesn't match the expected shape.
func parseFilename(name string) (parsedName, bool) {
	m := canonicalNameRe.FindStringSubmatch(name)
	if m == nil {
		return parsedName{}, false
	}
	idx, err := strconv.Atoi(m[1])
	if err != nil {
		return parsedName{}, false
	}
	ts, err := time.Parse("20060102_150405", m[2]+"_"+m[3])
	if err != nil {
		return parsedName{}, false
	}

	tail := m[4]
	box, mouse := splitBoxMouse(tail)

	return parsedName{
		Index:     idx,
		StartedAt: ts,
		BoxName:   box,
		MouseID:   mouse,
	}, true
}

// splitBoxMouse partitions "<box>_<mouse>" by splitting on the last
// underscore. If there is no underscore the whole string is returned
// as the box and mouse is empty.
func splitBoxMouse(s string) (box, mouse string) {
	i := strings.LastIndex(s, "_")
	if i < 0 {
		return s, ""
	}
	return s[:i], s[i+1:]
}

// sortByIndex sorts entries ascending by Index in place.
func sortByIndex(entries []Entry) {
	sort.Slice(entries, func(i, j int) bool { return entries[i].Index < entries[j].Index })
}

// logf is the package logger. Using slog so callers can attach
// structured context if they want; defaults to the standard logger.
func logf(format string, args ...any) {
	slog.Default().Warn("videos", "msg", fmt.Sprintf(format, args...))
}
