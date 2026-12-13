#!/usr/bin/env python3
"""
Event Log Parser for Five-Choice Task

Parses event logs from five-choice task experiments and outputs comprehensive statistics.
"""

import re
import sys
import json
from dataclasses import dataclass, asdict
from datetime import datetime
from typing import List, Optional, Dict, Any
from collections import defaultdict, Counter
import statistics


@dataclass
class TrialData:
    """Data structure for a single trial."""
    script_name: str
    trial_number: int
    start_timestamp: Optional[datetime]
    status: Optional[str]  # correct | incorrect | omission
    target_pad: Optional[int]
    response_pad: Optional[int]
    response_latency: Optional[float]
    food_given: bool
    food_retrieval_latency: Optional[float]
    punishment_applied: bool
    punishment_duration: Optional[float]
    inter_trial_interval: Optional[float] = None


@dataclass
class SessionMetadata:
    """Metadata for the session."""
    script_name: str
    session_start: Optional[datetime]
    session_end: Optional[datetime]
    total_trials_expected: Optional[int]
    mouse_id: Optional[str] = None
    allow_multiple_touches: Optional[bool] = None
    touch_task_timeout: Optional[float] = None
    food_reward_amount: Optional[float] = None
    num_trials: Optional[int] = None
    inter_trial_interval: Optional[float] = None
    

class EventLogParser:
    """Parser for five-choice task event logs."""
    
    def __init__(self):
        self.metadata = None
        self.session_end = None
        self.session_start = None
        self.total_trials_expected=None
        self.trials: List[TrialData] = []
        self.current_trial: Optional[TrialData] = None
        self.script_name: Optional[str] = None
        self.initial_food_count: int = 0
        
        # Regex patterns
        self.timestamp_pattern = r'(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2},\d{3})'
        # Anchored to end-of-line so "Session started for mouse_id: X" and
        # other "... started ..." events cannot be misread as the script-start line.
        self.script_start_pattern = r'events - INFO - (.+) started$'
        self.script_end_pattern = r'events - INFO - (.+) finished$'
        self.session_start_pattern = r'events - INFO - Session started for mouse_id: (.+)'
        self.script_parameters_pattern = r'events - INFO - Script parameters: allow_multiple_touches=(True|False), touch_task_timeout=([\d.]+|inf), food_reward_amount=([\d.]+), num_trials=(\d+), inter_trial_interval=([\d.]+)'
        self.trial_start_pattern = r'events - INFO - Started trial (\d+) of (\d+)'
        self.touch_event_pattern = r'events - INFO - (correct|incorrect|omission) touch event\. Recieved touch on index (\d+|None) with latency ([\d.]+)\. Expected index (\d+)'
        self.food_event_pattern = r'events - INFO - Took ([\d.]+) seconds to give ([\d.]+) amount of (\w+) food'
        self.house_light_pattern = r'events - INFO - House light turned (on|off)'
        
    def parse_file(self, filepath: str) -> Dict[str, Any]:
        """Parse a log file and return structured data."""
        with open(filepath, 'r') as f:
            lines = f.readlines()
        
        for line in lines:
            self._parse_line(line.strip())
            
        return self._calculate_statistics()
    
    def _parse_timestamp(self, line: str) -> Optional[datetime]:
        """Extract timestamp from log line."""
        match = re.search(self.timestamp_pattern, line)
        if match:
            return datetime.strptime(match.group(1), '%Y-%m-%d %H:%M:%S,%f')
        return None
    
    def _ensure_metadata(self, timestamp: Optional[datetime] = None):
        """Lazily create SessionMetadata so later event lines don't silently
        drop their fields when the script-start line is missing or arrives late."""
        if self.metadata is None:
            self.metadata = SessionMetadata(
                script_name=self.script_name or "Unknown",
                session_start=timestamp,
                session_end=None,
                total_trials_expected=None,
            )

    def _parse_line(self, line: str):
        """Parse a single log line."""
        timestamp = self._parse_timestamp(line)

        # Session start (mouse_id) — checked before script_start_pattern so the
        # greedy "(.+) started" cannot shadow this line.
        match = re.search(self.session_start_pattern, line)
        if match:
            self._ensure_metadata(timestamp)
            self.metadata.mouse_id = match.group(1)
            return

        # Script start
        match = re.search(self.script_start_pattern, line)
        if match:
            script_name = match.group(1)
            self.script_name = script_name
            if self.metadata is None:
                self.metadata = SessionMetadata(
                    script_name=script_name,
                    session_start=timestamp,
                    session_end=None,
                    total_trials_expected=None
                )
            else:
                # Metadata was created lazily by an earlier event line; fill in
                # the real script name and the authoritative start timestamp.
                self.metadata.script_name = script_name
                if self.metadata.session_start is None:
                    self.metadata.session_start = timestamp
            return

        # Script end
        match = re.search(self.script_end_pattern, line)
        if match:
            # HACK
            self.session_end = timestamp
            if self.metadata:
                self.metadata.session_end = timestamp
            return

        # Script parameters
        match = re.search(self.script_parameters_pattern, line)
        if match:
            self._ensure_metadata(timestamp)
            allow_multiple_touches = match.group(1) == 'True'
            touch_task_timeout = float('inf') if match.group(2) == 'inf' else float(match.group(2))
            food_reward_amount = float(match.group(3))
            num_trials = int(match.group(4))
            inter_trial_interval = float(match.group(5))

            self.metadata.allow_multiple_touches = allow_multiple_touches
            self.metadata.touch_task_timeout = touch_task_timeout
            self.metadata.food_reward_amount = food_reward_amount
            self.metadata.num_trials = num_trials
            self.metadata.inter_trial_interval = inter_trial_interval
            return

        # Trial start
        match = re.search(self.trial_start_pattern, line)
        if match:
            trial_num = int(match.group(1))
            total_trials = int(match.group(2))

            # HACK
            self.total_trials_expected = total_trials
            self._ensure_metadata(timestamp)
            self.metadata.total_trials_expected = total_trials
            
            self.current_trial = TrialData(
                script_name=self.script_name or "Unknown",
                trial_number=trial_num,
                start_timestamp=timestamp,
                status=None,
                target_pad=None,
                response_pad=None,
                response_latency=None,
                food_given=False,
                food_retrieval_latency=None,
                punishment_applied=False,
                punishment_duration=None
            )

            self.trials.append(self.current_trial)
            
            return
        
        # Touch event
        match = re.search(self.touch_event_pattern, line)
        if match and self.current_trial:
            status = match.group(1)
            assert status in ('correct', 'incorrect', 'omission'), 'Unexpected status'
            response = match.group(2)
            latency = float(match.group(3))
            expected = int(match.group(4))
            
            self.current_trial.target_pad = expected
            self.current_trial.response_pad = int(response) if response != "None" else None
            self.current_trial.response_latency = latency
            self.current_trial.status = status  # correct | incorrect | omission
            return
        
        # Food event
        match = re.search(self.food_event_pattern, line)
        if match:
            latency = float(match.group(1))
            if self.current_trial:
                self.current_trial.food_given = True
                self.current_trial.food_retrieval_latency = latency
            else:
                # Initial food reward before any trials
                self.initial_food_count += 1
            return
        
        # House light (punishment indicator)
        match = re.search(self.house_light_pattern, line)
        if match and self.current_trial:
            if match.group(1) == "on":
                self.current_trial.punishment_applied = True
            return
    
    def _calculate_statistics(self) -> Dict[str, Any]:
        """Calculate comprehensive statistics from parsed trials."""
        if not self.trials:
            return {"error": "No trials found in log"}
        
        stats = {
            "session_metadata": self._get_session_metadata(),
            "overall_aggregate": self._calculate_overall_stats(),
            "per_trial_data": self._get_per_trial_data(),
            "spatial_by_pad": self._calculate_spatial_stats(),
            "temporal_over_time": self._calculate_temporal_stats(),
            "distribution": self._calculate_distribution_stats()
        }
        
        return stats
    
    def _get_session_metadata(self) -> Dict[str, Any]:
        """Get session-level metadata."""
        if not self.metadata:
            return {}
        
        duration = None
        if self.metadata.session_start and self.metadata.session_end:
            duration = (self.metadata.session_end - self.metadata.session_start).total_seconds()
        
        metadata_dict = {
            "script_name": self.metadata.script_name,
            "session_start": self.metadata.session_start.isoformat() if self.metadata.session_start else None,
            "session_end": self.metadata.session_end.isoformat() if self.metadata.session_end else None,
            "session_duration_seconds": duration,
            "trials_expected": self.metadata.total_trials_expected,
            "trials_completed": len(self.trials)
        }
        
        # Add mouse_id if available
        metadata_dict["mouse_id"] = self.metadata.mouse_id
        
        # Add script parameters if available
        metadata_dict["allow_multiple_touches"] = self.metadata.allow_multiple_touches
        metadata_dict["touch_task_timeout"] = self.metadata.touch_task_timeout
        metadata_dict["food_reward_amount"] = self.metadata.food_reward_amount
        metadata_dict["num_trials"] = self.metadata.num_trials
        metadata_dict["inter_trial_interval"] = self.metadata.inter_trial_interval
        
        return metadata_dict
    
    def _calculate_overall_stats(self) -> Dict[str, Any]:
        """Calculate overall aggregate statistics."""
        correct_count = sum(1 for t in self.trials if t.status == 'correct')
        incorrect_count = sum(1 for t in self.trials if t.status == 'incorrect')
        omission_count = sum(1 for t in self.trials if t.status == 'omission')
        total = len(self.trials)
        
        # Latencies (excluding omissions)
        latencies = [t.response_latency for t in self.trials if t.response_latency and t.status != 'omission']
        
        # Food statistics
        trial_food_given_count = sum(1 for t in self.trials if t.food_given)  # Only trial-based food
        food_given_count = trial_food_given_count + self.initial_food_count
        food_latencies = [t.food_retrieval_latency for t in self.trials if t.food_retrieval_latency]
        
        # Punishment statistics
        punishment_count = sum(1 for t in self.trials if t.punishment_applied)
        
        return {
            "accuracy": {
                "total_correct": correct_count,
                "total_incorrect": incorrect_count,
                "total_omissions": omission_count,
                "accuracy_rate": correct_count / total if total > 0 else 0,
                "error_rate": incorrect_count / total if total > 0 else 0,
                "omission_rate": omission_count / total if total > 0 else 0
            },
            "response_latency": {
                "mean": statistics.mean(latencies) if latencies else None,
                "median": statistics.median(latencies) if latencies else None,
                "stdev": statistics.stdev(latencies) if len(latencies) > 1 else None,
                "min": min(latencies) if latencies else None,
                "max": max(latencies) if latencies else None,
                "count": len(latencies)
            },
            "food_reward": {
                "total_dispensed": food_given_count,
                "retrieval_rate": len(food_latencies) / trial_food_given_count if trial_food_given_count > 0 else 0,
                "mean_retrieval_latency": statistics.mean(food_latencies) if food_latencies else None,
                "median_retrieval_latency": statistics.median(food_latencies) if food_latencies else None
            },
            "punishment": {
                "total_punishments": punishment_count,
                "punishment_rate": punishment_count / total if total > 0 else 0
            },
            "engagement": {
                "completion_rate": total / self.total_trials_expected if self.total_trials_expected else 1.0,
                "attention_index": correct_count / total if total > 0 else 0
            }
        }
    
    def _get_per_trial_data(self) -> List[Dict[str, Any]]:
        """Get per-trial data."""
        return [
            {
                "trial_number": t.trial_number,
                "target_pad": t.target_pad,
                "response_pad": t.response_pad,
                "status": t.status,
                "response_latency": t.response_latency,
                "food_given": t.food_given,
                "food_retrieval_latency": t.food_retrieval_latency,
                "punishment_applied": t.punishment_applied
            }
            for t in self.trials
        ]
    
    def _calculate_spatial_stats(self) -> Dict[str, Any]:
        """Calculate spatial statistics by pad."""
        pad_stats = defaultdict(lambda: {"correct": 0, "incorrect": 0, "omission":0, "total": 0, "latencies": []})
        
        for trial in self.trials:
            if trial.target_pad is not None:
                pad = trial.target_pad
                pad_stats[pad]["total"] += 1
                
                pad_stats[pad][trial.status] += 1
                
                if trial.response_latency and trial.status != 'omission':
                    pad_stats[pad]["latencies"].append(trial.response_latency)
        
        # Calculate per-pad metrics
        spatial = {}
        for pad in range(5):
            if pad in pad_stats:
                data = pad_stats[pad]
                total = data["total"]
                spatial[f"pad_{pad}"] = {
                    "total_trials": total,
                    "correct": data["correct"],
                    "incorrect": data["incorrect"],
                    "accuracy": data["correct"] / total if total > 0 else 0,
                    "mean_latency": statistics.mean(data["latencies"]) if data["latencies"] else None
                }
        
        # Response frequency
        response_counts = Counter(t.response_pad for t in self.trials if t.response_pad is not None)
        
        return {
            "by_pad": spatial,
            "response_distribution": dict(response_counts),
            "spatial_bias_score": max(response_counts.values()) / len(self.trials) if response_counts else 0
        }
    
    def _calculate_temporal_stats(self) -> Dict[str, Any]:
        """Calculate temporal statistics over time."""
        n = len(self.trials)
        quartile_size = n // 4
        
        if quartile_size == 0:
            return {"note": "Insufficient trials for temporal analysis"}
        
        # Quartile analysis
        q1_trials = self.trials[:quartile_size]
        q4_trials = self.trials[-quartile_size:]
        
        q1_accuracy = sum(1 for t in q1_trials if t.status == 'correct') / len(q1_trials) if q1_trials else 0
        q4_accuracy = sum(1 for t in q4_trials if t.status == 'correct') / len(q4_trials) if q4_trials else 0
        
        # Latency trends
        all_latencies = [(t.trial_number, t.response_latency) 
                        for t in self.trials if t.response_latency and t.status != 'omission']
        
        q1_latencies = [lat for _, lat in all_latencies[:len(all_latencies)//4]] if all_latencies else []
        q4_latencies = [lat for _, lat in all_latencies[-len(all_latencies)//4:]] if all_latencies else []
        
        return {
            "accuracy_over_time": {
                "first_quartile_accuracy": q1_accuracy,
                "last_quartile_accuracy": q4_accuracy,
                "change": q4_accuracy - q1_accuracy
            },
            "latency_over_time": {
                "first_quartile_mean": statistics.mean(q1_latencies) if q1_latencies else None,
                "last_quartile_mean": statistics.mean(q4_latencies) if q4_latencies else None,
                "change": statistics.mean(q4_latencies) - statistics.mean(q1_latencies) if q1_latencies and q4_latencies else None
            },
            "omissions_over_time": {
                "first_quartile_omissions": sum(1 for t in q1_trials if t.status == 'omission'),
                "last_quartile_omissions": sum(1 for t in q4_trials if t.status == 'omission')
            }
        }
    
    def _calculate_distribution_stats(self) -> Dict[str, Any]:
        """Calculate distribution statistics."""
        # Latency distribution
        latencies = [t.response_latency for t in self.trials if t.response_latency and t.status != 'omission']
        
        if not latencies:
            return {"note": "No latency data available"}
        
        # Quartiles
        sorted_lat = sorted(latencies)
        n = len(sorted_lat)
        
        return {
            "latency_distribution": {
                "q1": sorted_lat[n//4] if n > 0 else None,
                "q2_median": sorted_lat[n//2] if n > 0 else None,
                "q3": sorted_lat[3*n//4] if n > 0 else None,
                "iqr": sorted_lat[3*n//4] - sorted_lat[n//4] if n > 3 else None
            },
            "outliers": {
                "count": len([lat for lat in latencies if lat > statistics.mean(latencies) + 2*statistics.stdev(latencies)]) if len(latencies) > 1 else 0
            }
        }


def format_report(stats: Dict[str, Any]) -> str:
    """
    Format statistics as a human-readable report.
    
    Args:
        stats: Parsed statistics dictionary
    
    Returns:
        Formatted report string
    """
    lines = []
    
    # Header
    lines.append("=" * 80)
    lines.append("FIVE-CHOICE TASK ANALYSIS REPORT")
    lines.append("=" * 80)
    lines.append("")
    
    # Session metadata
    meta = stats.get('session_metadata', {})
    lines.append("SESSION INFORMATION")
    lines.append("-" * 80)
    lines.append(f"  Script Name:       {meta.get('script_name', 'Unknown')}")
    lines.append(f"  Mouse ID:          {meta.get('mouse_id') or 'Unknown'}")
    lines.append(f"  Start Time:        {meta.get('session_start', 'Unknown')}")
    lines.append(f"  End Time:          {meta.get('session_end', 'Unknown')}")
    duration = meta.get('session_duration_seconds')
    duration_str = f"{duration:.2f} seconds" if duration is not None else "Unknown"
    lines.append(f"  Duration:          {duration_str}")
    lines.append(f"  Trials Expected:   {meta.get('trials_expected', 'Unknown')}")
    lines.append(f"  Trials Completed:  {meta.get('trials_completed', 'Unknown')}")
    
    # Script parameters
    lines.append("")
    lines.append("SCRIPT PARAMETERS")
    lines.append("-" * 80)
    lines.append(f"  Trials:            {meta.get('num_trials', 'Unknown')}")
    mode = "Training" if meta.get('allow_multiple_touches') else "Test"
    lines.append(f"  Mode:              {mode} (allow_multiple_touches={meta.get('allow_multiple_touches', 'Unknown')})")

    timeout_str = meta.get('touch_task_timeout', '(not available)')
    if isinstance(timeout_str, float):
        timeout_str = "inf" if timeout_str == float('inf') else f"{timeout_str:.1f}"
    lines.append(f"  Timeout:           {timeout_str} seconds")

    food_reward_str = meta.get('food_reward_amount', '(not available)')
    if isinstance(food_reward_str, float):
        food_reward_str = f"{food_reward_str:.1f} units"
    lines.append(f"  Food Reward:       {food_reward_str}")

    inter_trial_str = meta.get('inter_trial_interval', '(not available)')
    if isinstance(inter_trial_str, float):
        inter_trial_str = f"{inter_trial_str:.1f} seconds"
    lines.append(f"  Inter-Trial:       {inter_trial_str}")
    
    lines.append("")
    
    # Overall performance
    overall = stats.get('overall_aggregate', {})
    if overall:
        acc = overall.get('accuracy', {})
        lines.append("OVERALL PERFORMANCE")
        lines.append("-" * 80)
        total_trials = meta.get('trials_completed', acc.get('total_correct', 0) + acc.get('total_incorrect', 0) + acc.get('total_omissions', 0))
        lines.append(f"  Accuracy:          {acc.get('accuracy_rate', 0):6.1%}  ({acc.get('total_correct', 0)}/{total_trials} trials)")
        lines.append(f"  Errors:            {acc.get('error_rate', 0):6.1%}  ({acc.get('total_incorrect', 0)} incorrect responses)")
        lines.append(f"  Omissions:         {acc.get('omission_rate', 0):6.1%}  ({acc.get('total_omissions', 0)} timeouts)")
        if 'engagement' in overall:
            lines.append(f"  Attention Index:   {overall['engagement'].get('attention_index', 0):6.1%}")
        lines.append("")
    
    # Response latency
    if overall:
        lat = overall.get('response_latency', {})
        if lat and lat.get('mean') is not None:
            lines.append("RESPONSE LATENCY")
            lines.append("-" * 80)
            lines.append(f"  Mean:              {lat['mean']:6.3f} seconds")
            lines.append(f"  Median:            {lat['median']:6.3f} seconds")
            if lat.get('stdev'):
                lines.append(f"  Std Dev:           {lat['stdev']:6.3f} seconds")
            if lat.get('min') is not None and lat.get('max') is not None:
                lines.append(f"  Range:             {lat['min']:.3f} - {lat['max']:.3f} seconds")
            lines.append(f"  Valid Responses:   {lat.get('count', 0)}")
            lines.append("")
    
    # Food/reward
    if overall:
        food = overall.get('food_reward', {})
        if food:
            lines.append("FOOD REWARDS")
            lines.append("-" * 80)
            lines.append(f"  Total Dispensed:   {food.get('total_dispensed', 0)}")
            if food.get('mean_retrieval_latency'):
                lines.append(f"  Mean Retrieval:    {food['mean_retrieval_latency']:.3f} seconds")
            if 'retrieval_rate' in food:
                lines.append(f"  Retrieval Rate:    {food['retrieval_rate']:6.1%}")
            lines.append("")
    
    # Spatial analysis
    spatial = stats.get('spatial_by_pad', {})
    if spatial and 'by_pad' in spatial and spatial['by_pad']:
        lines.append("SPATIAL ANALYSIS (BY PAD)")
        lines.append("-" * 80)
        lines.append("  Pad | Trials | Correct | Incorrect | Accuracy | Mean Latency")
        lines.append("  " + "-" * 62)
        for pad in range(5):
            pad_key = f"pad_{pad}"
            if pad_key in spatial['by_pad']:
                data = spatial['by_pad'][pad_key]
                lat_str = f"{data.get('mean_latency', 0):.3f}s" if data.get('mean_latency') else "N/A"
                lines.append(f"   {pad}  | {data.get('total_trials', 0):6d} | {data.get('correct', 0):7d} | "
                           f"{data.get('incorrect', 0):9d} | {data.get('accuracy', 0):7.1%} | {lat_str:>12}")
        if 'spatial_bias_score' in spatial:
            lines.append(f"  Spatial Bias:      {spatial['spatial_bias_score']:6.1%}")
        lines.append("")
    
    # Temporal analysis
    temporal = stats.get('temporal_over_time', {})
    if 'accuracy_over_time' in temporal:
        lines.append("TEMPORAL ANALYSIS (LEARNING/FATIGUE)")
        lines.append("-" * 80)
        acc_time = temporal['accuracy_over_time']
        lines.append(f"  First Quartile:    {acc_time['first_quartile_accuracy']:6.1%}")
        lines.append(f"  Last Quartile:     {acc_time['last_quartile_accuracy']:6.1%}")
        lines.append(f"  Change:            {acc_time['change']:+6.1%}")
        
        if 'latency_over_time' in temporal:
            lat_time = temporal['latency_over_time']
            if lat_time['first_quartile_mean'] and lat_time['last_quartile_mean']:
                lines.append(f"  Latency Q1:        {lat_time['first_quartile_mean']:.3f}s")
                lines.append(f"  Latency Q4:        {lat_time['last_quartile_mean']:.3f}s")
                if lat_time['change']:
                    lines.append(f"  Latency Change:    {lat_time['change']:+.3f}s")
        lines.append("")
    
    # Punishment
    if overall:
        punishment = overall.get('punishment', {})
        if punishment and punishment.get('total_punishments', 0) > 0:
            lines.append("PUNISHMENT")
            lines.append("-" * 80)
            lines.append(f"  Total Events:      {punishment['total_punishments']}")
            lines.append(f"  Punishment Rate:   {punishment.get('punishment_rate', 0):6.1%}")
            lines.append("")
    
    # Footer
    lines.append("=" * 80)
    trial_count = meta.get('trials_completed', len(stats.get('per_trial_data', [])))
    if trial_count > 0:
        lines.append(f"Report generated from: {trial_count} trials")
    else:
        lines.append("Report generated from log file")
    lines.append("=" * 80)
    
    return "\n".join(lines)


def main():
    """Main entry point for the script."""
    import argparse
    
    parser = argparse.ArgumentParser(
        description='Parse five-choice task event logs and generate statistics',
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog="""
Examples:
  # Human-readable report for single file
  python event_log_parsing.py experiment.log
  
  # Multiple files
  python event_log_parsing.py session1.log session2.log session3.log
  
  # JSON output for programmatic use
  python event_log_parsing.py experiment.log --json
  
  # Multiple files as JSON
  python event_log_parsing.py session*.log --json > results.json
        """
    )
    parser.add_argument('log_files', nargs='+', 
                       help='Path(s) to event log file(s) to parse')
    parser.add_argument('--json', action='store_true', 
                       help='Output as JSON instead of formatted report')
    
    args = parser.parse_args()
    
    results = {}
    
    for log_file in args.log_files:
        log_parser = EventLogParser()
        stats = log_parser.parse_file(log_file)
        results[log_file] = stats
    
    if not results:
        print("Error: No files were successfully parsed", file=sys.stderr)
        sys.exit(1)
    
    if args.json:
        # Output as JSON for programmatic use
        if len(results) == 1:
            # Single file: output just the stats for backwards compatibility
            print(json.dumps(list(results.values())[0], indent=2))
        else:
            # Multiple files: output dictionary keyed by filename
            print(json.dumps(results, indent=2))
    else:
        # Output as human-readable report(s)
        for i, (log_file, stats) in enumerate(results.items()):
            if len(results) > 1:
                # Multiple files: add file separator
                if i > 0:
                    print("\n" * 3)
                print("=" * 80)
                print(f"FILE: {log_file}")
                print("=" * 80)
                print()
            
            print(format_report(stats))


if __name__ == "__main__":
    main()

