package eventlog

import (
	"fmt"
	"math"
	"strings"
)

// FormatReport generates a human-readable report from parsed statistics.
func FormatReport(stats map[string]interface{}) string {
	lines := []string{}
	add := func(s string) { lines = append(lines, s) }

	add(strings.Repeat("=", 80))
	add("FIVE-CHOICE TASK ANALYSIS REPORT")
	add(strings.Repeat("=", 80))
	add("")

	meta := GetMap(stats, "session_metadata")

	add("SESSION INFORMATION")
	add(strings.Repeat("-", 80))
	add(fmt.Sprintf("  Script Name:       %s", strOrUnknown(meta, "script_name")))
	mouseID := GetStr(meta, "mouse_id")
	if mouseID == "" {
		mouseID = "Unknown"
	}
	add(fmt.Sprintf("  Mouse ID:          %s", mouseID))
	add(fmt.Sprintf("  Start Time:        %s", strOrUnknown(meta, "session_start")))
	add(fmt.Sprintf("  End Time:          %s", strOrUnknown(meta, "session_end")))
	duration := meta["session_duration_seconds"]
	var durationStr string
	if duration == nil {
		durationStr = "Unknown"
	} else {
		durationStr = fmt.Sprintf("%.2f seconds", ToFloat(duration))
	}
	add(fmt.Sprintf("  Duration:          %s", durationStr))
	add(fmt.Sprintf("  Trials Expected:   %s", intOrUnknown(meta, "trials_expected")))
	add(fmt.Sprintf("  Trials Completed:  %s", intOrUnknown(meta, "trials_completed")))

	add("")
	add("SCRIPT PARAMETERS")
	add(strings.Repeat("-", 80))
	add(fmt.Sprintf("  Trials:            %s", intOrUnknown(meta, "num_trials")))

	allowMultiple := meta["allow_multiple_touches"]
	mode := "Test"
	if b, ok := allowMultiple.(bool); ok && b {
		mode = "Training"
	}
	add(fmt.Sprintf("  Mode:              %s (allow_multiple_touches=%v)", mode, allowMultiple))

	timeoutVal := meta["touch_task_timeout"]
	var timeoutStr string
	if timeoutVal == nil {
		timeoutStr = "(not available)"
	} else {
		f := ToFloat(timeoutVal)
		if math.IsInf(f, 1) {
			timeoutStr = "inf"
		} else {
			timeoutStr = fmt.Sprintf("%.1f", f)
		}
	}
	add(fmt.Sprintf("  Timeout:           %s seconds", timeoutStr))

	foodVal := meta["food_reward_amount"]
	var foodStr string
	if foodVal == nil {
		foodStr = "(not available)"
	} else {
		foodStr = fmt.Sprintf("%.1f units", ToFloat(foodVal))
	}
	add(fmt.Sprintf("  Food Reward:       %s", foodStr))

	itiVal := meta["inter_trial_interval"]
	var itiStr string
	if itiVal == nil {
		itiStr = "(not available)"
	} else {
		itiStr = fmt.Sprintf("%.1f seconds", ToFloat(itiVal))
	}
	add(fmt.Sprintf("  Inter-Trial:       %s", itiStr))

	add("")

	overall := GetMap(stats, "overall_aggregate")
	if len(overall) > 0 {
		acc := GetMap(overall, "accuracy")
		add("OVERALL PERFORMANCE")
		add(strings.Repeat("-", 80))
		trialsCompleted := GetIntVal(meta, "trials_completed")
		totalTrials := trialsCompleted
		if totalTrials == 0 {
			totalTrials = GetIntVal(acc, "total_correct") + GetIntVal(acc, "total_incorrect") + GetIntVal(acc, "total_omissions")
		}
		add(fmt.Sprintf("  Accuracy:          %6.1f%%  (%d/%d trials)",
			ToFloat(acc["accuracy_rate"])*100, GetIntVal(acc, "total_correct"), totalTrials))
		add(fmt.Sprintf("  Errors:            %6.1f%%  (%d incorrect responses)",
			ToFloat(acc["error_rate"])*100, GetIntVal(acc, "total_incorrect")))
		add(fmt.Sprintf("  Omissions:         %6.1f%%  (%d timeouts)",
			ToFloat(acc["omission_rate"])*100, GetIntVal(acc, "total_omissions")))
		if eng := GetMap(overall, "engagement"); len(eng) > 0 {
			add(fmt.Sprintf("  Attention Index:   %6.1f%%", ToFloat(eng["attention_index"])*100))
		}
		add("")
	}

	if len(overall) > 0 {
		lat := GetMap(overall, "response_latency")
		if lat["mean"] != nil {
			add("RESPONSE LATENCY")
			add(strings.Repeat("-", 80))
			add(fmt.Sprintf("  Mean:              %6.3f seconds", ToFloat(lat["mean"])))
			add(fmt.Sprintf("  Median:            %6.3f seconds", ToFloat(lat["median"])))
			if lat["stdev"] != nil {
				add(fmt.Sprintf("  Std Dev:           %6.3f seconds", ToFloat(lat["stdev"])))
			}
			if lat["min"] != nil && lat["max"] != nil {
				add(fmt.Sprintf("  Range:             %.3f - %.3f seconds", ToFloat(lat["min"]), ToFloat(lat["max"])))
			}
			add(fmt.Sprintf("  Valid Responses:   %d", GetIntVal(lat, "count")))
			add("")
		}
	}

	if len(overall) > 0 {
		food := GetMap(overall, "food_reward")
		if len(food) > 0 {
			add("FOOD REWARDS")
			add(strings.Repeat("-", 80))
			add(fmt.Sprintf("  Total Dispensed:   %d", GetIntVal(food, "total_dispensed")))
			if food["mean_retrieval_latency"] != nil {
				add(fmt.Sprintf("  Mean Retrieval:    %.3f seconds", ToFloat(food["mean_retrieval_latency"])))
			}
			if _, ok := food["retrieval_rate"]; ok {
				add(fmt.Sprintf("  Retrieval Rate:    %6.1f%%", ToFloat(food["retrieval_rate"])*100))
			}
			add("")
		}
	}

	spatial := GetMap(stats, "spatial_by_pad")
	byPad := GetMap(spatial, "by_pad")
	if len(byPad) > 0 {
		add("SPATIAL ANALYSIS (BY PAD)")
		add(strings.Repeat("-", 80))
		add("  Pad | Trials | Correct | Incorrect | Accuracy | Mean Latency")
		add("  " + strings.Repeat("-", 62))
		for pad := 0; pad < 5; pad++ {
			data := GetMap(byPad, padKey(pad))
			if len(data) == 0 {
				continue
			}
			latVal := data["mean_latency"]
			var latStr string
			if latVal == nil {
				latStr = "N/A"
			} else {
				latStr = fmt.Sprintf("%.3fs", ToFloat(latVal))
			}
			add(fmt.Sprintf("   %d  | %6d | %7d | %9d | %7.1f%% | %12s",
				pad,
				GetIntVal(data, "total_trials"),
				GetIntVal(data, "correct"),
				GetIntVal(data, "incorrect"),
				ToFloat(data["accuracy"])*100,
				latStr))
		}
		if bias, ok := spatial["spatial_bias_score"]; ok {
			add(fmt.Sprintf("  Spatial Bias:      %6.1f%%", ToFloat(bias)*100))
		}
		add("")
	}

	temporal := GetMap(stats, "temporal_over_time")
	if accTime := GetMap(temporal, "accuracy_over_time"); len(accTime) > 0 {
		add("TEMPORAL ANALYSIS (LEARNING/FATIGUE)")
		add(strings.Repeat("-", 80))
		add(fmt.Sprintf("  First Quartile:    %6.1f%%", ToFloat(accTime["first_quartile_accuracy"])*100))
		add(fmt.Sprintf("  Last Quartile:     %6.1f%%", ToFloat(accTime["last_quartile_accuracy"])*100))
		add(fmt.Sprintf("  Change:            %+6.1f%%", ToFloat(accTime["change"])*100))

		if latTime := GetMap(temporal, "latency_over_time"); latTime["first_quartile_mean"] != nil && latTime["last_quartile_mean"] != nil {
			add(fmt.Sprintf("  Latency Q1:        %.3fs", ToFloat(latTime["first_quartile_mean"])))
			add(fmt.Sprintf("  Latency Q4:        %.3fs", ToFloat(latTime["last_quartile_mean"])))
			if latTime["change"] != nil {
				add(fmt.Sprintf("  Latency Change:    %+.3fs", ToFloat(latTime["change"])))
			}
		}
		add("")
	}

	if len(overall) > 0 {
		punishment := GetMap(overall, "punishment")
		if GetIntVal(punishment, "total_punishments") > 0 {
			add("PUNISHMENT")
			add(strings.Repeat("-", 80))
			add(fmt.Sprintf("  Total Events:      %d", GetIntVal(punishment, "total_punishments")))
			add(fmt.Sprintf("  Punishment Rate:   %6.1f%%", ToFloat(punishment["punishment_rate"])*100))
			add("")
		}
	}

	add(strings.Repeat("=", 80))
	trialCount := GetIntVal(meta, "trials_completed")
	if trialCount == 0 {
		if perTrial, ok := stats["per_trial_data"].([]map[string]interface{}); ok {
			trialCount = len(perTrial)
		}
	}
	if trialCount > 0 {
		add(fmt.Sprintf("Report generated from: %d trials", trialCount))
	} else {
		add("Report generated from log file")
	}
	add(strings.Repeat("=", 80))

	return strings.Join(lines, "\n")
}

// GetMap retrieves and unwraps a nested map by key. Returns empty map if missing.
func GetMap(m map[string]interface{}, key string) map[string]interface{} {
	v, ok := m[key]
	if !ok || v == nil {
		return map[string]interface{}{}
	}
	if inner, ok := v.(map[string]interface{}); ok {
		if om, ok := inner["\x00ordered"].(orderedMap); ok {
			result := make(map[string]interface{}, len(om))
			for _, pair := range om {
				result[pair.key] = pair.val
			}
			return result
		}
		return inner
	}
	return map[string]interface{}{}
}

// GetStr retrieves a string value by key, returning "" if missing or non-string.
func GetStr(m map[string]interface{}, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func strOrUnknown(m map[string]interface{}, key string) string {
	s := GetStr(m, key)
	if s == "" {
		return "Unknown"
	}
	return s
}

func intOrUnknown(m map[string]interface{}, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return "Unknown"
	}
	return fmt.Sprintf("%v", v)
}

// GetIntVal retrieves an int-like value by key.
func GetIntVal(m map[string]interface{}, key string) int {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch n := v.(type) {
	case int:
		return n
	case float64:
		return int(n)
	case int64:
		return int(n)
	}
	return 0
}

// ToFloat converts any numeric interface value to float64.
func ToFloat(v interface{}) float64 {
	if v == nil {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case jsonFloat:
		return float64(n)
	}
	return 0
}

// HasTrials reports whether the stats map contains at least one parsed trial.
func HasTrials(stats map[string]interface{}) bool {
	if _, ok := stats["error"]; ok {
		return false
	}
	perTrial, ok := stats["per_trial_data"].([]map[string]interface{})
	return ok && len(perTrial) > 0
}
