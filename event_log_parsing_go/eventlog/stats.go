package eventlog

import (
	"math"
	"sort"
	"strconv"
)

var posInf = math.Inf(1)

func mean(xs []float64) float64 {
	s := 0.0
	for _, v := range xs {
		s += v
	}
	return s / float64(len(xs))
}

// median returns the median, matching Python statistics.median exactly (mean of two
// middle elements for even-length slices).
func median(xs []float64) float64 {
	sorted := make([]float64, len(xs))
	copy(sorted, xs)
	sort.Float64s(sorted)
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2.0
}

// sampleStdev returns the sample standard deviation (n-1 divisor), matching
// Python statistics.stdev. Returns 0 if len == 1.
func sampleStdev(xs []float64) float64 {
	if len(xs) <= 1 {
		return 0.0
	}
	m := mean(xs)
	sum := 0.0
	for _, v := range xs {
		d := v - m
		sum += d * d
	}
	return math.Sqrt(sum / float64(len(xs)-1))
}

type padAgg struct {
	correct   int
	incorrect int
	omission  int
	total     int
	latencies []float64
}

func (p *EventLogParser) calculateStatistics() map[string]interface{} {
	if len(p.trials) == 0 {
		return map[string]interface{}{"error": "No trials found in log"}
	}
	return map[string]interface{}{
		"session_metadata":   p.getSessionMetadata(),
		"overall_aggregate":  p.calculateOverallStats(),
		"per_trial_data":     p.getPerTrialData(),
		"spatial_by_pad":     p.calculateSpatialStats(),
		"temporal_over_time": p.calculateTemporalStats(),
		"distribution":       p.calculateDistributionStats(),
	}
}

func (p *EventLogParser) getSessionMetadata() map[string]interface{} {
	if p.metadata == nil {
		return map[string]interface{}{}
	}
	m := p.metadata

	var duration interface{}
	if m.SessionStart != nil && m.SessionEnd != nil {
		duration = m.SessionEnd.Sub(*m.SessionStart).Seconds()
	}

	var sessionStartStr, sessionEndStr interface{}
	if m.SessionStart != nil {
		s := m.SessionStart.Format(isoLayout)
		sessionStartStr = s
	}
	if m.SessionEnd != nil {
		s := m.SessionEnd.Format(isoLayout)
		sessionEndStr = s
	}

	var trialsExpected interface{}
	if m.TotalTrialsExpected != nil {
		trialsExpected = *m.TotalTrialsExpected
	}

	result := orderedMap{
		{"script_name", m.ScriptName},
		{"session_start", sessionStartStr},
		{"session_end", sessionEndStr},
		{"session_duration_seconds", duration},
		{"trials_expected", trialsExpected},
		{"trials_completed", len(p.trials)},
	}

	var mouseID interface{}
	if m.MouseID != nil {
		mouseID = *m.MouseID
	}
	result = append(result, kv{"mouse_id", mouseID})

	var allowMultiple interface{}
	if m.AllowMultipleTouches != nil {
		allowMultiple = *m.AllowMultipleTouches
	}
	var touchTimeout interface{}
	if m.TouchTaskTimeout != nil {
		touchTimeout = jsonFloat(*m.TouchTaskTimeout)
	}
	var foodReward interface{}
	if m.FoodRewardAmount != nil {
		foodReward = *m.FoodRewardAmount
	}
	var numTrials interface{}
	if m.NumTrials != nil {
		numTrials = *m.NumTrials
	}
	var iti interface{}
	if m.InterTrialInterval != nil {
		iti = *m.InterTrialInterval
	}

	result = append(result,
		kv{"allow_multiple_touches", allowMultiple},
		kv{"touch_task_timeout", touchTimeout},
		kv{"food_reward_amount", foodReward},
		kv{"num_trials", numTrials},
		kv{"inter_trial_interval", iti},
	)
	return result.toMap()
}

func (p *EventLogParser) calculateOverallStats() map[string]interface{} {
	correctCount, incorrectCount, omissionCount := 0, 0, 0
	for _, t := range p.trials {
		switch ptrStr(t.Status) {
		case "correct":
			correctCount++
		case "incorrect":
			incorrectCount++
		case "omission":
			omissionCount++
		}
	}
	total := len(p.trials)

	var latencies []float64
	for _, t := range p.trials {
		if t.ResponseLatency != nil && ptrStr(t.Status) != "omission" {
			latencies = append(latencies, *t.ResponseLatency)
		}
	}

	trialFoodCount := 0
	for _, t := range p.trials {
		if t.FoodGiven {
			trialFoodCount++
		}
	}
	foodGivenCount := trialFoodCount + p.initialFoodCount

	var foodLatencies []float64
	for _, t := range p.trials {
		if t.FoodRetrievalLatency != nil {
			foodLatencies = append(foodLatencies, *t.FoodRetrievalLatency)
		}
	}

	punishmentCount := 0
	for _, t := range p.trials {
		if t.PunishmentApplied {
			punishmentCount++
		}
	}

	accuracyRate, errorRate, omissionRate := 0.0, 0.0, 0.0
	if total > 0 {
		accuracyRate = float64(correctCount) / float64(total)
		errorRate = float64(incorrectCount) / float64(total)
		omissionRate = float64(omissionCount) / float64(total)
	}

	var latMean, latMedian, latStdev, latMin, latMax interface{}
	if len(latencies) > 0 {
		latMean = mean(latencies)
		latMedian = median(latencies)
		if len(latencies) > 1 {
			latStdev = sampleStdev(latencies)
		}
		mn, mx := latencies[0], latencies[0]
		for _, v := range latencies[1:] {
			if v < mn {
				mn = v
			}
			if v > mx {
				mx = v
			}
		}
		latMin, latMax = mn, mx
	}

	retrievalRate := 0.0
	if trialFoodCount > 0 {
		retrievalRate = float64(len(foodLatencies)) / float64(trialFoodCount)
	}
	var meanFoodLat, medianFoodLat interface{}
	if len(foodLatencies) > 0 {
		meanFoodLat = mean(foodLatencies)
		medianFoodLat = median(foodLatencies)
	}

	completionRate := 1.0
	if p.totalTrialsExpected != nil && *p.totalTrialsExpected > 0 {
		completionRate = float64(total) / float64(*p.totalTrialsExpected)
	}
	attentionIndex := 0.0
	if total > 0 {
		attentionIndex = float64(correctCount) / float64(total)
	}
	punishmentRate := 0.0
	if total > 0 {
		punishmentRate = float64(punishmentCount) / float64(total)
	}

	return orderedMap{
		{"accuracy", orderedMap{
			{"total_correct", correctCount},
			{"total_incorrect", incorrectCount},
			{"total_omissions", omissionCount},
			{"accuracy_rate", accuracyRate},
			{"error_rate", errorRate},
			{"omission_rate", omissionRate},
		}.toMap()},
		{"response_latency", orderedMap{
			{"mean", latMean},
			{"median", latMedian},
			{"stdev", latStdev},
			{"min", latMin},
			{"max", latMax},
			{"count", len(latencies)},
		}.toMap()},
		{"food_reward", orderedMap{
			{"total_dispensed", foodGivenCount},
			{"retrieval_rate", retrievalRate},
			{"mean_retrieval_latency", meanFoodLat},
			{"median_retrieval_latency", medianFoodLat},
		}.toMap()},
		{"punishment", orderedMap{
			{"total_punishments", punishmentCount},
			{"punishment_rate", punishmentRate},
		}.toMap()},
		{"engagement", orderedMap{
			{"completion_rate", completionRate},
			{"attention_index", attentionIndex},
		}.toMap()},
	}.toMap()
}

func (p *EventLogParser) getPerTrialData() []map[string]interface{} {
	out := make([]map[string]interface{}, len(p.trials))
	for i, t := range p.trials {
		var targetPad, responsePad, status, responseLat, foodRetLat interface{}
		if t.TargetPad != nil {
			targetPad = *t.TargetPad
		}
		if t.ResponsePad != nil {
			responsePad = *t.ResponsePad
		}
		if t.Status != nil {
			status = *t.Status
		}
		if t.ResponseLatency != nil {
			responseLat = *t.ResponseLatency
		}
		if t.FoodRetrievalLatency != nil {
			foodRetLat = *t.FoodRetrievalLatency
		}
		out[i] = orderedMap{
			{"trial_number", t.TrialNumber},
			{"target_pad", targetPad},
			{"response_pad", responsePad},
			{"status", status},
			{"response_latency", responseLat},
			{"food_given", t.FoodGiven},
			{"food_retrieval_latency", foodRetLat},
			{"punishment_applied", t.PunishmentApplied},
		}.toMap()
	}
	return out
}

func (p *EventLogParser) calculateSpatialStats() map[string]interface{} {
	padStats := map[int]*padAgg{}

	for _, trial := range p.trials {
		if trial.TargetPad == nil {
			continue
		}
		pad := *trial.TargetPad
		if padStats[pad] == nil {
			padStats[pad] = &padAgg{}
		}
		agg := padStats[pad]
		agg.total++
		switch ptrStr(trial.Status) {
		case "correct":
			agg.correct++
		case "incorrect":
			agg.incorrect++
		case "omission":
			agg.omission++
		}
		if trial.ResponseLatency != nil && ptrStr(trial.Status) != "omission" {
			agg.latencies = append(agg.latencies, *trial.ResponseLatency)
		}
	}

	byPad := orderedMap{}
	for pad := 0; pad < 5; pad++ {
		agg, ok := padStats[pad]
		if !ok {
			continue
		}
		total := agg.total
		accuracy := 0.0
		if total > 0 {
			accuracy = float64(agg.correct) / float64(total)
		}
		var meanLat interface{}
		if len(agg.latencies) > 0 {
			meanLat = mean(agg.latencies)
		}
		byPad = append(byPad, kv{
			key: padKey(pad),
			val: orderedMap{
				{"total_trials", total},
				{"correct", agg.correct},
				{"incorrect", agg.incorrect},
				{"accuracy", accuracy},
				{"mean_latency", meanLat},
			}.toMap(),
		})
	}

	responseCounts := map[int]int{}
	for _, t := range p.trials {
		if t.ResponsePad != nil {
			responseCounts[*t.ResponsePad]++
		}
	}

	spatialBias := 0.0
	if len(responseCounts) > 0 {
		maxCount := 0
		for _, c := range responseCounts {
			if c > maxCount {
				maxCount = c
			}
		}
		spatialBias = float64(maxCount) / float64(len(p.trials))
	}

	responseDist := orderedMap{}
	for _, pad := range sortedIntKeys(responseCounts) {
		responseDist = append(responseDist, kv{strconv.Itoa(pad), responseCounts[pad]})
	}

	return orderedMap{
		{"by_pad", byPad.toMap()},
		{"response_distribution", responseDist.toMap()},
		{"spatial_bias_score", spatialBias},
	}.toMap()
}

func (p *EventLogParser) calculateTemporalStats() map[string]interface{} {
	n := len(p.trials)
	quartileSize := n / 4

	if quartileSize == 0 {
		return orderedMap{{"note", "Insufficient trials for temporal analysis"}}.toMap()
	}

	q1Trials := p.trials[:quartileSize]
	q4Trials := p.trials[n-quartileSize:]

	q1Acc, q4Acc := 0.0, 0.0
	if len(q1Trials) > 0 {
		q1Correct := 0
		for _, t := range q1Trials {
			if ptrStr(t.Status) == "correct" {
				q1Correct++
			}
		}
		q1Acc = float64(q1Correct) / float64(len(q1Trials))
	}
	if len(q4Trials) > 0 {
		q4Correct := 0
		for _, t := range q4Trials {
			if ptrStr(t.Status) == "correct" {
				q4Correct++
			}
		}
		q4Acc = float64(q4Correct) / float64(len(q4Trials))
	}

	type trialLat struct {
		n   int
		lat float64
	}
	var allLats []trialLat
	for _, t := range p.trials {
		if t.ResponseLatency != nil && ptrStr(t.Status) != "omission" {
			allLats = append(allLats, trialLat{t.TrialNumber, *t.ResponseLatency})
		}
	}

	var q1Lats, q4Lats []float64
	if len(allLats) > 0 {
		q1End := len(allLats) / 4
		q4Start := len(allLats) - len(allLats)/4
		for _, tl := range allLats[:q1End] {
			q1Lats = append(q1Lats, tl.lat)
		}
		for _, tl := range allLats[q4Start:] {
			q4Lats = append(q4Lats, tl.lat)
		}
	}

	var q1LatMean, q4LatMean, latChange interface{}
	if len(q1Lats) > 0 {
		q1LatMean = mean(q1Lats)
	}
	if len(q4Lats) > 0 {
		q4LatMean = mean(q4Lats)
	}
	if len(q1Lats) > 0 && len(q4Lats) > 0 {
		latChange = mean(q4Lats) - mean(q1Lats)
	}

	q1Omissions, q4Omissions := 0, 0
	for _, t := range q1Trials {
		if ptrStr(t.Status) == "omission" {
			q1Omissions++
		}
	}
	for _, t := range q4Trials {
		if ptrStr(t.Status) == "omission" {
			q4Omissions++
		}
	}

	return orderedMap{
		{"accuracy_over_time", orderedMap{
			{"first_quartile_accuracy", q1Acc},
			{"last_quartile_accuracy", q4Acc},
			{"change", q4Acc - q1Acc},
		}.toMap()},
		{"latency_over_time", orderedMap{
			{"first_quartile_mean", q1LatMean},
			{"last_quartile_mean", q4LatMean},
			{"change", latChange},
		}.toMap()},
		{"omissions_over_time", orderedMap{
			{"first_quartile_omissions", q1Omissions},
			{"last_quartile_omissions", q4Omissions},
		}.toMap()},
	}.toMap()
}

func (p *EventLogParser) calculateDistributionStats() map[string]interface{} {
	var latencies []float64
	for _, t := range p.trials {
		if t.ResponseLatency != nil && ptrStr(t.Status) != "omission" {
			latencies = append(latencies, *t.ResponseLatency)
		}
	}

	if len(latencies) == 0 {
		return orderedMap{{"note", "No latency data available"}}.toMap()
	}

	sorted := make([]float64, len(latencies))
	copy(sorted, latencies)
	sort.Float64s(sorted)
	n := len(sorted)

	var q1, q2, q3, iqr interface{}
	if n > 0 {
		q1 = sorted[n/4]
		q2 = sorted[n/2]
		q3 = sorted[3*n/4]
	}
	if n > 3 {
		iqr = sorted[3*n/4] - sorted[n/4]
	}

	outlierCount := 0
	if len(latencies) > 1 {
		m := mean(latencies)
		s := sampleStdev(latencies)
		for _, v := range latencies {
			if v > m+2*s {
				outlierCount++
			}
		}
	}

	return orderedMap{
		{"latency_distribution", orderedMap{
			{"q1", q1},
			{"q2_median", q2},
			{"q3", q3},
			{"iqr", iqr},
		}.toMap()},
		{"outliers", orderedMap{
			{"count", outlierCount},
		}.toMap()},
	}.toMap()
}

func ptrStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func padKey(pad int) string {
	return "pad_" + strconv.Itoa(pad)
}

func sortedIntKeys(m map[int]int) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}
