package eventlog

import (
	"math"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
)

// testLogsDir returns the path to the shared test log fixtures.
func testLogsDir(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	// thisFile is in event_log_parsing_go/eventlog/ — go up two dirs to reach repo root
	root := filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))
	return filepath.Join(root, "src/control_task_user_scripts/test/test_logs")
}

// ─── Regex pattern tests ───

func TestTouchEventRegexCorrect(t *testing.T) {
	p := NewEventLogParser()
	line := "events - INFO - correct touch event. Recieved touch on index 2 with latency 0.15. Expected index 2"
	m := p.reTouchEvent.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("pattern did not match: %s", line)
	}
	if m[1] != "correct" || m[2] != "2" || m[3] != "0.15" || m[4] != "2" {
		t.Errorf("unexpected groups: %v", m[1:])
	}
}

func TestTouchEventRegexIncorrect(t *testing.T) {
	p := NewEventLogParser()
	line := "events - INFO - incorrect touch event. Recieved touch on index 3 with latency 1.25. Expected index 1"
	m := p.reTouchEvent.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("pattern did not match: %s", line)
	}
	if m[1] != "incorrect" || m[2] != "3" || m[3] != "1.25" || m[4] != "1" {
		t.Errorf("unexpected groups: %v", m[1:])
	}
}

func TestTouchEventRegexNoneResponse(t *testing.T) {
	p := NewEventLogParser()
	line := "events - INFO - incorrect touch event. Recieved touch on index None with latency 5.00. Expected index 4"
	m := p.reTouchEvent.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("pattern did not match: %s", line)
	}
	if m[1] != "incorrect" || m[2] != "None" || m[3] != "5.00" || m[4] != "4" {
		t.Errorf("unexpected groups: %v", m[1:])
	}
}

func TestFoodEventRegex(t *testing.T) {
	p := NewEventLogParser()
	line := "events - INFO - Took 0.45 seconds to give 45.0 amount of wet food"
	m := p.reFoodEvent.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("pattern did not match: %s", line)
	}
	if m[1] != "0.45" || m[2] != "45.0" || m[3] != "wet" {
		t.Errorf("unexpected groups: %v", m[1:])
	}
}

func TestFoodEventRegexVariousAmounts(t *testing.T) {
	p := NewEventLogParser()
	cases := []struct{ latency, amount, foodType, wantLatency string }{
		{"0.01", "20.0", "wet", "0.01"},
		{"1.50", "45.0", "dry", "1.50"},
		{"0.12", "30.5", "wet", "0.12"},
	}
	for _, tc := range cases {
		line := "events - INFO - Took " + tc.latency + " seconds to give " + tc.amount + " amount of " + tc.foodType + " food"
		m := p.reFoodEvent.FindStringSubmatch(line)
		if m == nil {
			t.Errorf("pattern did not match: %s", line)
			continue
		}
		if m[1] != tc.wantLatency {
			t.Errorf("latency: got %q want %q", m[1], tc.wantLatency)
		}
	}
}

func TestHouseLightRegexOn(t *testing.T) {
	p := NewEventLogParser()
	line := "events - INFO - House light turned on"
	m := p.reHouseLight.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("pattern did not match: %s", line)
	}
	if m[1] != "on" {
		t.Errorf("got %q want %q", m[1], "on")
	}
}

func TestHouseLightRegexOff(t *testing.T) {
	p := NewEventLogParser()
	line := "events - INFO - House light turned off"
	m := p.reHouseLight.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("pattern did not match: %s", line)
	}
	if m[1] != "off" {
		t.Errorf("got %q want %q", m[1], "off")
	}
}

func TestScriptParametersRegex(t *testing.T) {
	p := NewEventLogParser()
	line := "events - INFO - Script parameters: allow_multiple_touches=True, touch_task_timeout=10.0, food_reward_amount=45.0, num_trials=5, inter_trial_interval=1.5"
	m := p.reScriptParameters.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("pattern did not match: %s", line)
	}
	if m[1] != "True" || m[2] != "10.0" || m[3] != "45.0" || m[4] != "5" || m[5] != "1.5" {
		t.Errorf("unexpected groups: %v", m[1:])
	}
}

func TestScriptParametersRegexInfTimeout(t *testing.T) {
	p := NewEventLogParser()
	line := "events - INFO - Script parameters: allow_multiple_touches=False, touch_task_timeout=inf, food_reward_amount=30.0, num_trials=10, inter_trial_interval=2.0"
	m := p.reScriptParameters.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("pattern did not match: %s", line)
	}
	if m[1] != "False" || m[2] != "inf" || m[3] != "30.0" || m[4] != "10" || m[5] != "2.0" {
		t.Errorf("unexpected groups: %v", m[1:])
	}
}

func TestSessionStartRegex(t *testing.T) {
	p := NewEventLogParser()
	line := "events - INFO - Session started for mouse_id: M123"
	m := p.reSessionStart.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("pattern did not match: %s", line)
	}
	if m[1] != "M123" {
		t.Errorf("got %q want %q", m[1], "M123")
	}
}

func TestScriptStartNotShadowedBySessionPattern(t *testing.T) {
	p := NewEventLogParser()
	line := "2025-11-02 13:59:43,012 - events - INFO - Perfect Test started"
	if p.reSessionStart.MatchString(line) {
		t.Error("session_start pattern incorrectly matched script_start line")
	}
	if !p.reScriptStart.MatchString(line) {
		t.Error("script_start pattern did not match")
	}
}

func TestScriptStartNotMatchSessionStarted(t *testing.T) {
	p := NewEventLogParser()
	line := "events - INFO - Session started for mouse_id: test_mouse"
	if p.reScriptStart.MatchString(line) {
		t.Error("script_start pattern incorrectly matched session-start line")
	}
}

// ─── Timestamp parsing ───

func TestParseTimestamp(t *testing.T) {
	p := NewEventLogParser()
	line := "2026-01-11 15:06:37,154 - events - INFO - Perfect Test started"
	ts := p.parseTimestamp(line)
	if ts == nil {
		t.Fatal("expected non-nil timestamp")
	}
	if ts.Year() != 2026 || ts.Month() != 1 || ts.Day() != 11 {
		t.Errorf("wrong date: %v", ts)
	}
	if ts.Hour() != 15 || ts.Minute() != 6 || ts.Second() != 37 {
		t.Errorf("wrong time: %v", ts)
	}
	if ts.Nanosecond()/1e6 != 154 {
		t.Errorf("wrong milliseconds: got %d want 154", ts.Nanosecond()/1e6)
	}
}

func TestTimestampISOFormat(t *testing.T) {
	p := NewEventLogParser()
	line := "2026-01-11 15:06:37,154 - events - INFO - x"
	ts := p.parseTimestamp(line)
	got := ts.Format(isoLayout)
	want := "2026-01-11T15:06:37.154000"
	if got != want {
		t.Errorf("isoformat: got %q want %q", got, want)
	}
}

// ─── Parser integration tests ───

func TestParsePerfectPerformance(t *testing.T) {
	logFile := filepath.Join(testLogsDir(t), "test_perfect_performance.log")
	p := NewEventLogParser()
	stats, err := p.ParseFile(logFile)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}

	meta := GetMap(stats, "session_metadata")
	if meta["script_name"] != "Perfect Test" {
		t.Errorf("script_name: got %v", meta["script_name"])
	}
	if GetIntVal(meta, "trials_completed") != 3 {
		t.Errorf("trials_completed: got %v", meta["trials_completed"])
	}

	overall := GetMap(stats, "overall_aggregate")
	acc := GetMap(overall, "accuracy")
	if GetIntVal(acc, "total_correct") != 3 {
		t.Errorf("total_correct: got %v", acc["total_correct"])
	}
	if GetIntVal(acc, "total_incorrect") != 0 {
		t.Errorf("total_incorrect: got %v", acc["total_incorrect"])
	}
	if ToFloat(acc["accuracy_rate"]) != 1.0 {
		t.Errorf("accuracy_rate: got %v", acc["accuracy_rate"])
	}

	food := GetMap(overall, "food_reward")
	if GetIntVal(food, "total_dispensed") != 4 {
		t.Errorf("total_dispensed: got %v (want 4 = 3 trial + 1 initial)", food["total_dispensed"])
	}
	if ToFloat(food["retrieval_rate"]) > 1.0 {
		t.Errorf("retrieval_rate %v exceeds 1.0", food["retrieval_rate"])
	}
}

// unwrapSentinel flattens a sentinel-wrapped orderedMap for testing.
func unwrapSentinel(m map[string]interface{}) map[string]interface{} {
	if om, ok := m["\x00ordered"].(orderedMap); ok {
		result := make(map[string]interface{}, len(om))
		for _, pair := range om {
			result[pair.key] = pair.val
		}
		return result
	}
	return m
}

func TestParsePerfectPerformancePerTrialData(t *testing.T) {
	logFile := filepath.Join(testLogsDir(t), "test_perfect_performance.log")
	p := NewEventLogParser()
	stats, err := p.ParseFile(logFile)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	trials, ok := stats["per_trial_data"].([]map[string]interface{})
	if !ok {
		t.Fatalf("per_trial_data is not []map[string]interface{}")
	}
	if len(trials) != 3 {
		t.Fatalf("expected 3 trials, got %d", len(trials))
	}
	for i, rawTrial := range trials {
		trial := unwrapSentinel(rawTrial)
		for _, key := range []string{"trial_number", "target_pad", "response_pad", "status", "response_latency", "food_given"} {
			if _, exists := trial[key]; !exists {
				t.Errorf("trial %d missing key %q", i, key)
			}
		}
	}
}

func TestParseTimeoutScenario(t *testing.T) {
	logFile := filepath.Join(testLogsDir(t), "test_no_response_timeout.log")
	p := NewEventLogParser()
	stats, err := p.ParseFile(logFile)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	overall := GetMap(stats, "overall_aggregate")
	acc := GetMap(overall, "accuracy")
	if GetIntVal(acc, "total_correct") != 0 {
		t.Errorf("total_correct: got %v want 0", acc["total_correct"])
	}
	if GetIntVal(acc, "total_incorrect") != 3 {
		t.Errorf("total_incorrect: got %v want 3", acc["total_incorrect"])
	}
	if GetIntVal(acc, "total_omissions") != 0 {
		t.Errorf("total_omissions: got %v want 0", acc["total_omissions"])
	}
}

func TestSpatialAnalysisPerfect(t *testing.T) {
	logFile := filepath.Join(testLogsDir(t), "test_perfect_performance.log")
	p := NewEventLogParser()
	stats, err := p.ParseFile(logFile)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	spatial := GetMap(stats, "spatial_by_pad")
	byPad := GetMap(spatial, "by_pad")
	if len(byPad) == 0 {
		t.Fatal("by_pad is empty")
	}
	for pad := 0; pad < 5; pad++ {
		data := GetMap(byPad, padKey(pad))
		if len(data) == 0 {
			continue
		}
		if acc := ToFloat(data["accuracy"]); acc != 1.0 {
			t.Errorf("pad %d accuracy: got %v want 1.0", pad, acc)
		}
	}
}

func TestInfTimeoutParsed(t *testing.T) {
	p := NewEventLogParser()
	line := "2026-01-01 00:00:00,000 - events - INFO - Script parameters: allow_multiple_touches=False, touch_task_timeout=inf, food_reward_amount=30.0, num_trials=10, inter_trial_interval=2.0"
	p.parseLine(line)
	if p.metadata == nil || p.metadata.TouchTaskTimeout == nil {
		t.Fatal("metadata not populated")
	}
	if !math.IsInf(*p.metadata.TouchTaskTimeout, 1) {
		t.Errorf("TouchTaskTimeout: got %v want +Inf", *p.metadata.TouchTaskTimeout)
	}
}

func TestResponseDistributionKeys(t *testing.T) {
	logFile := filepath.Join(testLogsDir(t), "test_perfect_performance.log")
	p := NewEventLogParser()
	stats, err := p.ParseFile(logFile)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	spatial := GetMap(stats, "spatial_by_pad")
	rdRaw := spatial["response_distribution"]
	sentinelMap, ok := rdRaw.(map[string]interface{})
	if !ok {
		t.Fatalf("response_distribution is %T", rdRaw)
	}
	om, ok := sentinelMap["\x00ordered"].(orderedMap)
	if !ok {
		t.Fatalf("expected orderedMap inside sentinel")
	}
	badKey := regexp.MustCompile(`^pad_`)
	for _, pair := range om {
		if badKey.MatchString(pair.key) {
			t.Errorf("response_distribution key %q should be a number string, not pad_N", pair.key)
		}
	}
}

func TestParseContent(t *testing.T) {
	// Test that ParseContent produces the same result as ParseFile for a known fixture.
	import_content := `2026-01-11 15:06:37,154 - events - INFO - Quick Test started
2026-01-11 15:06:37,154 - events - INFO - Session started for mouse_id: mouse_42
2026-01-11 15:06:37,154 - events - INFO - Script parameters: allow_multiple_touches=True, touch_task_timeout=10.0, food_reward_amount=45.0, num_trials=1, inter_trial_interval=1.0
2026-01-11 15:06:37,165 - events - INFO - Started trial 1 of 1
2026-01-11 15:06:37,175 - events - INFO - correct touch event. Recieved touch on index 2 with latency 0.50. Expected index 2
2026-01-11 15:06:37,186 - events - INFO - Took 0.10 seconds to give 45.0 amount of wet food
2026-01-11 15:06:37,261 - events - INFO - Quick Test finished`

	stats, err := ParseContent(import_content)
	if err != nil {
		t.Fatalf("ParseContent: %v", err)
	}
	if !HasTrials(stats) {
		t.Fatal("expected HasTrials to be true")
	}
	meta := GetMap(stats, "session_metadata")
	if GetStr(meta, "mouse_id") != "mouse_42" {
		t.Errorf("mouse_id: got %v", meta["mouse_id"])
	}
	overall := GetMap(stats, "overall_aggregate")
	acc := GetMap(overall, "accuracy")
	if GetIntVal(acc, "total_correct") != 1 {
		t.Errorf("total_correct: got %v", acc["total_correct"])
	}
}

// ─── Statistics helper tests ───

func TestMean(t *testing.T) {
	if got := mean([]float64{1, 2, 3}); got != 2.0 {
		t.Errorf("mean([1,2,3]) = %v", got)
	}
}

func TestMedianOdd(t *testing.T) {
	if got := median([]float64{3, 1, 2}); got != 2.0 {
		t.Errorf("median odd: %v", got)
	}
}

func TestMedianEven(t *testing.T) {
	if got := median([]float64{1, 2, 3, 4}); got != 2.5 {
		t.Errorf("median even: got %v want 2.5", got)
	}
}

func TestSampleStdev(t *testing.T) {
	xs := []float64{2, 4, 4, 4, 5, 5, 7, 9}
	got := sampleStdev(xs)
	want := math.Sqrt(32.0 / 7.0)
	if math.Abs(got-want) > 1e-10 {
		t.Errorf("sampleStdev: got %v want %v", got, want)
	}
}

func TestSampleStdevSingleValue(t *testing.T) {
	if got := sampleStdev([]float64{5.0}); got != 0.0 {
		t.Errorf("stdev of single value: got %v want 0.0", got)
	}
}
