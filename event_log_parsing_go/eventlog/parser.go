// Package eventlog parses five-choice task event logs and produces statistics.
package eventlog

import (
	"bufio"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// timestampLayout matches Python's '%Y-%m-%d %H:%M:%S,%f' with 3-digit milliseconds.
const timestampLayout = "2006-01-02 15:04:05,000"

// isoLayout matches Python's datetime.isoformat() output (microsecond precision, no tz).
const isoLayout = "2006-01-02T15:04:05.000000"

// TrialData holds data for a single trial. Pointer fields are Optional (nil == Python None).
type TrialData struct {
	ScriptName           string
	TrialNumber          int
	StartTimestamp       *time.Time
	Status               *string // "correct" | "incorrect" | "omission"
	TargetPad            *int
	ResponsePad          *int
	ResponseLatency      *float64
	FoodGiven            bool
	FoodRetrievalLatency *float64
	PunishmentApplied    bool
	PunishmentDuration   *float64
	InterTrialInterval   *float64
}

// SessionMetadata holds session-level metadata.
type SessionMetadata struct {
	ScriptName           string
	SessionStart         *time.Time
	SessionEnd           *time.Time
	TotalTrialsExpected  *int
	MouseID              *string
	AllowMultipleTouches *bool
	TouchTaskTimeout     *float64
	FoodRewardAmount     *float64
	NumTrials            *int
	InterTrialInterval   *float64
}

// EventLogParser is the main parser, mirroring the Python class.
type EventLogParser struct {
	metadata            *SessionMetadata
	sessionEnd          *time.Time
	sessionStart        *time.Time
	totalTrialsExpected *int
	trials              []*TrialData
	currentTrial        *TrialData
	scriptName          string
	initialFoodCount    int

	reTimestamp        *regexp.Regexp
	reScriptStart      *regexp.Regexp
	reScriptEnd        *regexp.Regexp
	reSessionStart     *regexp.Regexp
	reScriptParameters *regexp.Regexp
	reTrialStart       *regexp.Regexp
	reTouchEvent       *regexp.Regexp
	reFoodEvent        *regexp.Regexp
	reHouseLight       *regexp.Regexp
}

// NewEventLogParser constructs a parser with all regexps precompiled.
func NewEventLogParser() *EventLogParser {
	return &EventLogParser{
		reTimestamp:        regexp.MustCompile(`(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2},\d{3})`),
		reScriptStart:      regexp.MustCompile(`events - INFO - (.+) started$`),
		reScriptEnd:        regexp.MustCompile(`events - INFO - (.+) finished$`),
		reSessionStart:     regexp.MustCompile(`events - INFO - Session started for mouse_id: (.+)`),
		reScriptParameters: regexp.MustCompile(`events - INFO - Script parameters: allow_multiple_touches=(True|False), touch_task_timeout=([\d.]+|inf), food_reward_amount=([\d.]+), num_trials=(\d+), inter_trial_interval=([\d.]+)`),
		reTrialStart:       regexp.MustCompile(`events - INFO - Started trial (\d+) of (\d+)`),
		reTouchEvent:       regexp.MustCompile(`events - INFO - (correct|incorrect|omission) touch event\. Recieved touch on index (\d+|None) with latency ([\d.]+)\. Expected index (\d+)`),
		reFoodEvent:        regexp.MustCompile(`events - INFO - Took ([\d.]+) seconds to give ([\d.]+) amount of (\w+) food`),
		reHouseLight:       regexp.MustCompile(`events - INFO - House light turned (on|off)`),
	}
}

// ParseFile reads a log file and returns computed statistics.
func (p *EventLogParser) ParseFile(filepath string) (map[string]interface{}, error) {
	f, err := os.Open(filepath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return p.ParseReader(f)
}

// ParseContent parses a log from a string (e.g. an API response body) and returns statistics.
func (p *EventLogParser) ParseContent(content string) (map[string]interface{}, error) {
	return p.ParseReader(strings.NewReader(content))
}

// ParseReader parses log lines from any io.Reader.
func (p *EventLogParser) ParseReader(r io.Reader) (map[string]interface{}, error) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		p.parseLine(strings.TrimRight(scanner.Text(), "\r\n"))
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return p.calculateStatistics(), nil
}

// ParseContent is a convenience function that creates a new parser and parses a string.
func ParseContent(content string) (map[string]interface{}, error) {
	return NewEventLogParser().ParseContent(content)
}

// parseTimestamp extracts a time.Time from a log line, returning nil if absent.
func (p *EventLogParser) parseTimestamp(line string) *time.Time {
	m := p.reTimestamp.FindStringSubmatch(line)
	if m == nil {
		return nil
	}
	t, err := time.Parse(timestampLayout, m[1])
	if err != nil {
		return nil
	}
	return &t
}

// ensureMetadata lazily creates SessionMetadata.
func (p *EventLogParser) ensureMetadata(ts *time.Time) {
	if p.metadata != nil {
		return
	}
	name := p.scriptName
	if name == "" {
		name = "Unknown"
	}
	p.metadata = &SessionMetadata{
		ScriptName:   name,
		SessionStart: ts,
	}
}

// parseLine dispatches a single stripped log line to the appropriate handler.
// Order must match Python: session_start before script_start.
func (p *EventLogParser) parseLine(line string) {
	ts := p.parseTimestamp(line)

	// Session start (mouse_id) — checked before script_start so the greedy
	// "(.+) started" pattern cannot shadow this line.
	if m := p.reSessionStart.FindStringSubmatch(line); m != nil {
		p.ensureMetadata(ts)
		mouseID := m[1]
		p.metadata.MouseID = &mouseID
		return
	}

	// Script start
	if m := p.reScriptStart.FindStringSubmatch(line); m != nil {
		scriptName := m[1]
		p.scriptName = scriptName
		if p.metadata == nil {
			p.metadata = &SessionMetadata{
				ScriptName:   scriptName,
				SessionStart: ts,
			}
		} else {
			p.metadata.ScriptName = scriptName
			if p.metadata.SessionStart == nil {
				p.metadata.SessionStart = ts
			}
		}
		return
	}

	// Script end
	if m := p.reScriptEnd.FindStringSubmatch(line); m != nil {
		_ = m
		p.sessionEnd = ts
		if p.metadata != nil {
			p.metadata.SessionEnd = ts
		}
		return
	}

	// Script parameters
	if m := p.reScriptParameters.FindStringSubmatch(line); m != nil {
		p.ensureMetadata(ts)
		allowMultiple := m[1] == "True"
		var timeout float64
		if m[2] == "inf" {
			timeout = posInf
		} else {
			timeout, _ = strconv.ParseFloat(m[2], 64)
		}
		foodAmount, _ := strconv.ParseFloat(m[3], 64)
		numTrials, _ := strconv.Atoi(m[4])
		iti, _ := strconv.ParseFloat(m[5], 64)

		p.metadata.AllowMultipleTouches = &allowMultiple
		p.metadata.TouchTaskTimeout = &timeout
		p.metadata.FoodRewardAmount = &foodAmount
		p.metadata.NumTrials = &numTrials
		p.metadata.InterTrialInterval = &iti
		return
	}

	// Trial start
	if m := p.reTrialStart.FindStringSubmatch(line); m != nil {
		trialNum, _ := strconv.Atoi(m[1])
		totalTrials, _ := strconv.Atoi(m[2])

		p.totalTrialsExpected = &totalTrials
		p.ensureMetadata(ts)
		p.metadata.TotalTrialsExpected = &totalTrials

		scriptName := p.scriptName
		if scriptName == "" {
			scriptName = "Unknown"
		}
		trial := &TrialData{
			ScriptName:     scriptName,
			TrialNumber:    trialNum,
			StartTimestamp: ts,
		}
		p.trials = append(p.trials, trial)
		p.currentTrial = trial
		return
	}

	// Touch event
	if m := p.reTouchEvent.FindStringSubmatch(line); m != nil && p.currentTrial != nil {
		status := m[1]
		p.currentTrial.Status = &status

		responseStr := m[2]
		if responseStr != "None" {
			v, _ := strconv.Atoi(responseStr)
			p.currentTrial.ResponsePad = &v
		}

		lat, _ := strconv.ParseFloat(m[3], 64)
		p.currentTrial.ResponseLatency = &lat

		expected, _ := strconv.Atoi(m[4])
		p.currentTrial.TargetPad = &expected
		return
	}

	// Food event
	if m := p.reFoodEvent.FindStringSubmatch(line); m != nil {
		lat, _ := strconv.ParseFloat(m[1], 64)
		if p.currentTrial != nil {
			p.currentTrial.FoodGiven = true
			p.currentTrial.FoodRetrievalLatency = &lat
		} else {
			p.initialFoodCount++
		}
		return
	}

	// House light (punishment indicator)
	if m := p.reHouseLight.FindStringSubmatch(line); m != nil && p.currentTrial != nil {
		if m[1] == "on" {
			p.currentTrial.PunishmentApplied = true
		}
		return
	}
}
