"""Tests for event log parsing."""

import unittest
import json
import os
import sys
import re

from event_log_parsing.event_log_parsing import EventLogParser
from common.constants import (
    GIVE_FOOD_LOG_MESSAGE,
    SEND_TOUCH_TASK_LOG_MESSAGE,
    HOUSE_LIGHT_SWITCH_LOG_MESSAGE,
    SCRIPT_PARAMETERS_LOG_MESSAGE,
    SESSION_START_LOG_MESSAGE
)


class TestEventLogParsing(unittest.TestCase):
    """Test the event log parser."""
    
    def setUp(self):
        """Set up test fixtures."""
        self.test_logs_dir = os.path.join(
            os.path.dirname(__file__),
            '../../control_task_user_scripts/test/test_logs'
        )
    
    def test_parse_perfect_performance(self):
        """Test parsing a perfect performance log."""
        log_file = os.path.join(self.test_logs_dir, 'test_perfect_performance.log')
        
        if not os.path.exists(log_file):
            self.skipTest(f"Log file not found: {log_file}")
        
        parser = EventLogParser()
        stats = parser.parse_file(log_file)
        
        # Check metadata
        self.assertIn('session_metadata', stats)
        self.assertEqual(stats['session_metadata']['script_name'], 'Perfect Test')
        self.assertEqual(stats['session_metadata']['trials_completed'], 3)
        
        # Check overall stats
        overall = stats['overall_aggregate']
        self.assertEqual(overall['accuracy']['total_correct'], 3)
        self.assertEqual(overall['accuracy']['total_incorrect'], 0)
        self.assertEqual(overall['accuracy']['accuracy_rate'], 1.0)
        
        # Check food rewards
        self.assertEqual(overall['food_reward']['total_dispensed'], 4)  # 3 + initial
        
    def test_parse_mixed_performance(self):
        """Test parsing a mixed performance log."""
        log_file = os.path.join(self.test_logs_dir, 'test_mixed_performance.log')
        
        if not os.path.exists(log_file):
            self.skipTest(f"Log file not found: {log_file}")
        
        parser = EventLogParser()
        stats = parser.parse_file(log_file)
        
        # Check metadata
        self.assertEqual(stats['session_metadata']['script_name'], 'Mixed Test')
        self.assertEqual(stats['session_metadata']['trials_completed'], 5)
        
        # Check accuracy
        overall = stats['overall_aggregate']
        correct = overall['accuracy']['total_correct']
        incorrect = overall['accuracy']['total_incorrect']
        
        self.assertGreater(correct, 0)
        self.assertGreater(incorrect, 0)
        self.assertEqual(correct + incorrect, 5)
        
    def test_food_retrieval_rate_calculation(self):
        """Test that food retrieval rate is calculated correctly and never exceeds 100%."""
        log_file = os.path.join(self.test_logs_dir, 'test_perfect_performance.log')
        
        if not os.path.exists(log_file):
            self.skipTest(f"Log file not found: {log_file}")
        
        parser = EventLogParser()
        stats = parser.parse_file(log_file)
        
        overall = stats['overall_aggregate']
        food_stats = overall['food_reward']
        
        # Retrieval rate should never exceed 100%
        retrieval_rate = food_stats['retrieval_rate']
        self.assertLessEqual(retrieval_rate, 1.0, 
                           f"Retrieval rate {retrieval_rate:.1%} exceeds 100%!")
        
        # Retrieval rate should be >= 0
        self.assertGreaterEqual(retrieval_rate, 0.0,
                              "Retrieval rate cannot be negative!")
        
        # For perfect performance with all food retrieved, should be close to 100%
        # (allowing for initial food reward which may or may not be counted as "retrieved")
        total_dispensed = food_stats['total_dispensed']
        self.assertEqual(total_dispensed, 4)  # 1 initial + 3 for correct responses
        
        # If retrieval rate is calculated correctly:
        # retrieval_rate = food_retrieved / food_dispensed
        # For perfect performance, this should be close to 100% (all food was retrieved)
        self.assertGreater(retrieval_rate, 0.9, 
                         "Expected high retrieval rate for perfect performance")
    
    def test_parse_timeout_scenario(self):
        """Test parsing a timeout scenario log."""
        log_file = os.path.join(self.test_logs_dir, 'test_no_response_timeout.log')
        
        if not os.path.exists(log_file):
            self.skipTest(f"Log file not found: {log_file}")
        
        parser = EventLogParser()
        stats = parser.parse_file(log_file)
        
        # This test actually has slow incorrect responses (1.0 sec), not true timeouts
        # The log shows "incorrect" events (wrong pad touched after timeout threshold)
        # not "omission" events (no response at all)
        overall = stats['overall_aggregate']
        self.assertEqual(overall['accuracy']['total_correct'], 0)
        self.assertEqual(overall['accuracy']['total_incorrect'], 3)
        self.assertEqual(overall['accuracy']['total_omissions'], 0)
        
        # Check that response latencies are approximately 1.0 (the configured delay)
        per_trial = stats['per_trial_data']
        for trial in per_trial:
            self.assertAlmostEqual(trial['response_latency'], 1.0, places=1)
    
    def test_spatial_analysis(self):
        """Test spatial statistics calculation."""
        log_file = os.path.join(self.test_logs_dir, 'test_perfect_performance.log')
        
        if not os.path.exists(log_file):
            self.skipTest(f"Log file not found: {log_file}")
        
        parser = EventLogParser()
        stats = parser.parse_file(log_file)
        
        spatial = stats['spatial_by_pad']
        self.assertIn('by_pad', spatial)
        self.assertIn('response_distribution', spatial)
        
        # In perfect performance, all responses should be correct
        for pad_key, pad_data in spatial['by_pad'].items():
            self.assertEqual(pad_data['accuracy'], 1.0)
    
    def test_temporal_analysis(self):
        """Test temporal statistics calculation."""
        log_file = os.path.join(self.test_logs_dir, 'test_imperfect_performance.log')
        
        if not os.path.exists(log_file):
            self.skipTest(f"Log file not found: {log_file}")
        
        parser = EventLogParser()
        stats = parser.parse_file(log_file)
        
        temporal = stats['temporal_over_time']
        self.assertIn('accuracy_over_time', temporal)
        self.assertIn('latency_over_time', temporal)
        
        # Check that quartile analysis is present
        acc = temporal['accuracy_over_time']
        self.assertIsNotNone(acc['first_quartile_accuracy'])
        self.assertIsNotNone(acc['last_quartile_accuracy'])
    
    def test_per_trial_data(self):
        """Test per-trial data extraction."""
        log_file = os.path.join(self.test_logs_dir, 'test_perfect_performance.log')
        
        if not os.path.exists(log_file):
            self.skipTest(f"Log file not found: {log_file}")
        
        parser = EventLogParser()
        stats = parser.parse_file(log_file)
        
        trials = stats['per_trial_data']
        self.assertEqual(len(trials), 3)
        
        # Check trial structure
        for trial in trials:
            self.assertIn('trial_number', trial)
            self.assertIn('target_pad', trial)
            self.assertIn('response_pad', trial)
            self.assertIn('status', trial)
            self.assertIn('response_latency', trial)
            self.assertIn('food_given', trial)


class TestRegexPatterns(unittest.TestCase):
    """Test that parser regexes work with actual log message templates."""
    
    def setUp(self):
        """Set up parser for regex testing."""
        self.parser = EventLogParser()
    
    def test_touch_event_regex_with_success_template(self):
        """Test touch event regex matches correct template from constants."""
        # Generate a log message using the actual template with proper log prefix
        log_message = "events - INFO - " + SEND_TOUCH_TASK_LOG_MESSAGE.format(
            touch_status="correct",
            i=2,
            latency=0.15,
            expected_index=2
        )
        
        # Test that the regex matches
        match = re.search(self.parser.touch_event_pattern, log_message)
        self.assertIsNotNone(match, f"Pattern did not match: {log_message}")
        
        # Verify extracted values
        self.assertEqual(match.group(1), "correct")  # status
        self.assertEqual(match.group(2), "2")  # response index
        self.assertEqual(match.group(3), "0.15")  # latency
        self.assertEqual(match.group(4), "2")  # expected index
    
    def test_touch_event_regex_with_failure_template(self):
        """Test touch event regex matches incorrect template from constants."""
        log_message = "events - INFO - " + SEND_TOUCH_TASK_LOG_MESSAGE.format(
            touch_status="incorrect",
            i=3,
            latency=1.25,
            expected_index=1
        )
        
        match = re.search(self.parser.touch_event_pattern, log_message)
        self.assertIsNotNone(match, f"Pattern did not match: {log_message}")
        
        self.assertEqual(match.group(1), "incorrect")
        self.assertEqual(match.group(2), "3")
        self.assertEqual(match.group(3), "1.25")
        self.assertEqual(match.group(4), "1")
    
    def test_touch_event_regex_with_none_response(self):
        """Test touch event regex handles None response (timeout)."""
        log_message = "events - INFO - " + SEND_TOUCH_TASK_LOG_MESSAGE.format(
            touch_status="incorrect",
            i=None,
            latency=5.00,
            expected_index=4
        )
        
        match = re.search(self.parser.touch_event_pattern, log_message)
        self.assertIsNotNone(match, f"Pattern did not match: {log_message}")
        
        self.assertEqual(match.group(1), "incorrect")
        self.assertEqual(match.group(2), "None")
        self.assertEqual(match.group(3), "5.00")
        self.assertEqual(match.group(4), "4")
    
    def test_food_event_regex_with_template(self):
        """Test food event regex matches template from constants."""
        log_message = "events - INFO - " + GIVE_FOOD_LOG_MESSAGE.format(
            latency=0.45,
            amount_food=45.0,
            type_of_food="wet"
        )
        
        match = re.search(self.parser.food_event_pattern, log_message)
        self.assertIsNotNone(match, f"Pattern did not match: {log_message}")
        
        self.assertEqual(match.group(1), "0.45")  # latency
        self.assertEqual(match.group(2), "45.0")  # amount
        self.assertEqual(match.group(3), "wet")  # type
    
    def test_food_event_regex_with_different_amounts(self):
        """Test food event regex handles different food amounts."""
        test_cases = [
            (0.01, 20.0, "wet"),
            (1.50, 45.0, "dry"),
            (0.123, 30.5, "wet"),
        ]
        
        for latency, amount, food_type in test_cases:
            with self.subTest(latency=latency, amount=amount):
                log_message = "events - INFO - " + GIVE_FOOD_LOG_MESSAGE.format(
                    latency=latency,
                    amount_food=amount,
                    type_of_food=food_type
                )
                
                match = re.search(self.parser.food_event_pattern, log_message)
                self.assertIsNotNone(match, f"Pattern did not match: {log_message}")
                
                # Verify extracted latency matches (formatted value)
                formatted_latency = f"{latency:.2f}"
                self.assertEqual(match.group(1), formatted_latency)
    
    def test_house_light_regex_with_on_template(self):
        """Test house light regex matches 'on' template from constants."""
        log_message = "events - INFO - " + HOUSE_LIGHT_SWITCH_LOG_MESSAGE.format(
            light_status="on"
        )
        
        match = re.search(self.parser.house_light_pattern, log_message)
        self.assertIsNotNone(match, f"Pattern did not match: {log_message}")
        
        self.assertEqual(match.group(1), "on")
    
    def test_house_light_regex_with_off_template(self):
        """Test house light regex matches 'off' template from constants."""
        log_message = "events - INFO - " + HOUSE_LIGHT_SWITCH_LOG_MESSAGE.format(
            light_status="off"
        )
        
        match = re.search(self.parser.house_light_pattern, log_message)
        self.assertIsNotNone(match, f"Pattern did not match: {log_message}")
        
        self.assertEqual(match.group(1), "off")
    
    def test_script_parameters_regex_with_template(self):
        """Test script parameters regex matches template from constants."""
        log_message = "events - INFO - " + SCRIPT_PARAMETERS_LOG_MESSAGE.format(
            allow_multiple_touches=True,
            touch_task_timeout=10.0,
            food_reward_amount=45.0,
            num_trials=5,
            inter_trial_interval=1.5
        )
        
        match = re.search(self.parser.script_parameters_pattern, log_message)
        self.assertIsNotNone(match, f"Pattern did not match: {log_message}")
        
        self.assertEqual(match.group(1), "True")
        self.assertEqual(match.group(2), "10.0")
        self.assertEqual(match.group(3), "45.0")
        self.assertEqual(match.group(4), "5")
        self.assertEqual(match.group(5), "1.5")
    
    def test_script_parameters_regex_with_infinity_timeout(self):
        """Test script parameters regex handles infinite timeout."""
        log_message = "events - INFO - " + SCRIPT_PARAMETERS_LOG_MESSAGE.format(
            allow_multiple_touches=False,
            touch_task_timeout=float('inf'),
            food_reward_amount=30.0,
            num_trials=10,
            inter_trial_interval=2.0
        )
        
        match = re.search(self.parser.script_parameters_pattern, log_message)
        self.assertIsNotNone(match, f"Pattern did not match: {log_message}")
        
        self.assertEqual(match.group(1), "False")
        self.assertEqual(match.group(2), "inf")
        self.assertEqual(match.group(3), "30.0")
        self.assertEqual(match.group(4), "10")
        self.assertEqual(match.group(5), "2.0")
    
    def test_session_start_regex_with_template(self):
        """Test session start regex matches template from constants."""
        log_message = "events - INFO - " + SESSION_START_LOG_MESSAGE.format(mouse_id="M123")
        
        match = re.search(self.parser.session_start_pattern, log_message)
        self.assertIsNotNone(match, f"Pattern did not match: {log_message}")
        
        self.assertEqual(match.group(1), "M123")
    
    def test_full_log_line_parsing(self):
        """Test parsing complete log lines with timestamp and level."""
        # Simulate complete log lines as they appear in real logs
        timestamp = "2025-11-02 13:59:43,012"
        logger_name = "events"
        level = "INFO"
        
        touch_log = f"{timestamp} - {logger_name} - {level} - " + SEND_TOUCH_TASK_LOG_MESSAGE.format(
            touch_status="correct",
            i=0,
            latency=0.01,
            expected_index=0
        )
        
        food_log = f"{timestamp} - {logger_name} - {level} - " + GIVE_FOOD_LOG_MESSAGE.format(
            latency=0.01,
            amount_food=45.0,
            type_of_food="wet"
        )
        
        house_light_log = f"{timestamp} - {logger_name} - {level} - " + HOUSE_LIGHT_SWITCH_LOG_MESSAGE.format(
            light_status="on"
        )
        
        # Verify all patterns match in complete log lines
        self.assertIsNotNone(re.search(self.parser.touch_event_pattern, touch_log))
        self.assertIsNotNone(re.search(self.parser.food_event_pattern, food_log))
        self.assertIsNotNone(re.search(self.parser.house_light_pattern, house_light_log))


if __name__ == '__main__':
    unittest.main()

