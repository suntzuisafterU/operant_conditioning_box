# Event Log Parser for Five-Choice Task

A comprehensive parser for analyzing event logs from five-choice task behavioral experiments.

## Features

Parses event logs and extracts statistics organized into five pattern categories:

### 1. **Overall/Aggregate Statistics**
- Accuracy rates (correct, incorrect, omissions)
- Response latency metrics (mean, median, std dev, min/max)
- Food reward statistics
- Punishment metrics
- Engagement scores

### 2. **Per-Trial Data**
- Individual trial outcomes
- Response latencies
- Target vs actual pad positions
- Food rewards and punishments

### 3. **Spatial Analysis (by Pad)**
- Accuracy by touch pad position (0-4)
- Mean latency per pad
- Response distribution across pads
- Spatial bias detection

### 4. **Temporal Analysis (Over Time)**
- Performance trends across trial quartiles
- Learning curve detection
- Fatigue/attention decline
- Latency changes over session

### 5. **Distribution Statistics**
- Latency distributions and quartiles
- Outlier detection
- Statistical properties

## Usage

### Command Line

**Human-readable report (default):**
```bash
# Single file
python event_log_parsing.py experiment.log

# Multiple files
python event_log_parsing.py session1.log session2.log session3.log

# Using wildcards
python event_log_parsing.py sessions/*.log
```

**JSON output for programmatic use:**
```bash
# Single file (outputs just the stats)
python event_log_parsing.py experiment.log --json

# Multiple files (outputs dictionary keyed by filename)
python event_log_parsing.py session*.log --json > results.json
```

**Save JSON to file:**
```bash
python event_log_parsing.py my_experiment.log --json > results.json
```

**View help:**
```bash
python event_log_parsing.py --help
```

### Multi-File Analysis

When parsing multiple files:

- **Human-readable output**: Each file gets its own report with a clear separator showing the filename
- **JSON output**: Results are returned as a dictionary keyed by log file path
- **Error handling**: If some files fail to parse, the script continues with the others and reports errors to stderr
- **Exit codes**:
  - `0`: All files parsed successfully
  - `1`: No files could be parsed
  - `2`: Some files parsed, but some failed

**Example: Analyzing a training progression:**
```bash
# View all three sessions
python event_log_parsing.py session_01.log session_02.log session_03.log

# Export for analysis in Python/R
python event_log_parsing.py session_*.log --json > training_data.json
```

### As a Module

```python
from event_log_parsing.event_log_parsing import EventLogParser

parser = EventLogParser()
stats = parser.parse_file('my_experiment.log')

# Access statistics
print(f"Accuracy: {stats['overall_aggregate']['accuracy']['accuracy_rate']:.1%}")
print(f"Mean latency: {stats['overall_aggregate']['response_latency']['mean']:.3f}s")
```

## Log Format

The parser expects event logs in this format:

```
TIMESTAMP - events - INFO - <Script Name> started
TIMESTAMP - events - INFO - Took <latency> seconds to give <amount> amount of <type> food
TIMESTAMP - events - INFO - Started trial <n> of <total>
TIMESTAMP - events - INFO - success/failure touch event. Recieved touch on index <i> with latency <lat>. Expected index <expected>
TIMESTAMP - events - INFO - House light turned on/off
TIMESTAMP - events - INFO - <Script Name> finished
```

## Output Structure

```json
{
  "session_metadata": {
    "script_name": "Five Choice Level 1 Training",
    "session_start": "2025-11-02T18:18:51.451000",
    "session_end": "2025-11-02T18:18:51.566000",
    "session_duration_seconds": 0.115,
    "trials_expected": 100,
    "trials_completed": 100
  },
  "overall_aggregate": { ... },
  "per_trial_data": [ ... ],
  "spatial_by_pad": { ... },
  "temporal_over_time": { ... },
  "distribution": { ... }
}
```

## Statistics Matrix

| **Measurement Type** | **Overall/Aggregate** | **Per-Trial** | **Spatial** | **Temporal** | **Distribution** |
|---------------------|---------------------|--------------|------------|-------------|----------------|
| Accuracy | Total rates, percentages | Trial outcome | Per-pad accuracy | Learning curves | Binomial tests |
| Response Latency | Mean, median, SD | Trial latency | Per-pad latency | Trends over time | Histograms, quartiles |
| Omissions | Total count, rate | Timeout flag | Per-pad omissions | Attention lapses | Clustering |
| Food/Reward | Total dispensed, retrieval rate | Food given, latency | Per-pad rewards | Motivation trends | Satiation curves |
| Spatial Patterns | Bias score, perseveration | Response/target pads | Transitions | Position drift | Chi-square tests |
| Punishment | Count, duration, rate | Applied flag | Per-pad punishments | Effectiveness | Post-punishment effects |

## Testing

```bash
# From the repository root:
PYTHONPATH=src python -m unittest src.event_log_parsing.test.test_event_log_parsing -v
```

## Example Usage

### View Human-Readable Report
```bash
# View report directly
python event_log_parsing.py experiment_2025-11-02.log

# Parse multiple logs
for log in test_logs/*.log; do
  echo "=== $log ==="
  python event_log_parsing.py "$log"
  echo ""
done
```

### Programmatic Analysis
```bash
# Get JSON for further processing
python event_log_parsing.py experiment_2025-11-02.log --json > results.json

# Extract specific statistics with jq
cat results.json | jq '.overall_aggregate.accuracy'
cat results.json | jq '.spatial_by_pad.by_pad'
cat results.json | jq '.temporal_over_time.accuracy_over_time'

# Quick summary of all logs
for log in test_logs/*.log; do
  python event_log_parsing.py "$log" --json | \
    jq -r '[.session_metadata.script_name, .overall_aggregate.accuracy.accuracy_rate] | @tsv'
done
```

## Key Metrics

**Attention Index**: Correct responses / Total trials
**Accuracy Rate**: Correct / (Correct + Incorrect + Omissions)
**Spatial Bias**: Max response frequency / Total trials
**Learning Effect**: Last quartile accuracy - First quartile accuracy

## Requirements

- Python 3.7+
- No external dependencies (uses only standard library)

## Notes

- Timestamps are parsed but not required for statistics calculation
- Initial food rewards (before first trial) are counted separately
- Timeout trials are identified by `None` response index
- Punishment is detected by house light events
