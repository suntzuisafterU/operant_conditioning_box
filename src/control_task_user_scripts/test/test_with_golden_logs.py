"""
Tests using golden log file comparison with FakeTaskScriptAPI.

This demonstrates mock-free testing without needing:
- The mock library
- Actual hardware
- Complex mock setup

Key features:
- Each test creates its own unique log file in test_logs/ directory
- All events are recorded in a unified chronological list
- Golden file comparison for deterministic validation
- Fresh FakeTaskScriptAPI instance per test

Run with UPDATE_GOLDEN=1 to update golden files when you know output is correct.
"""

import unittest
import asyncio
import functools
import os
import re
import shutil
import logging
import time

# Import the fake API and the scripts to test
from control_task_script_api.test_fixtures import FakeTaskScriptAPI, FoodEvent, TouchEvent, HouseLightEvent
from control_task_user_scripts.five_choice_default_user_scripts import (
    _FiveChoiceInitialTouchTrainingScript,
    FiveChoiceLevel1TrainingScript
)
from common.logging_config import get_event_logger, get_logger, GlobalLoggerConfig


def async_test(f):
    """Decorator to run async tests in unittest."""
    @functools.wraps(f)
    def wrapper(*args, **kwargs):
        return asyncio.run(f(*args, **kwargs))
    return wrapper


def sanitize_log_content(content: str) -> str:
    """ Sanitize log content for comparison by removing variable data.  """
    # Remove timestamps (format: YYYY-MM-DD HH:MM:SS,mmm)
    content = re.sub(r'\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2},\d{3}', 'TIMESTAMP', content)
    # NOTE: Timing values and latencies are now deterministic, so we preserve them
    return content

"""
Test Coverage Plan:
- [x] allow_multiple_touches = True   (training mode)
- [x] allow_multiple_touches = False  (real experiment trial mode)
- [x] touch_task_timeout > touch_response_delay
- [x] touch_task_timeout < touch_response_delay (timeout occurs)
- [x] food_retrieval_probability = 1.0 (common case, eat food)
- [x] food_retrieval_probability < 1.0 (food is not retrieved)
- [x] correct_touch_probability = 1.0 (happy path)
- [x] correct_touch_probability < 1.0 (bad touches)
- [x] house light:
    - [x] on/off
    - [x] with duration
    - [x] punishment scenario
- [ ] edge cases:
    - 0 trials?
    - very short ITI?
"""


class GoldenLogTestBase(unittest.TestCase):
    """
    Base class for tests that use golden log file comparison.
    
    Provides common functionality for comparing test logs with golden files.
    """
    
    def compare_with_golden(self, actual_log_path: str, golden_log_path: str, test_name: str = None):
        """
        Compare actual log with golden file.
        
        Args:
            actual_log_path: Path to the actual log file
            golden_log_path: Path to the golden log file
            test_name: Optional name for error messages (defaults to basename of actual_log_path)
        """
        if test_name is None:
            test_name = os.path.basename(actual_log_path)
        
        self.assertTrue(os.path.exists(actual_log_path), 
                      f"Log file not created: {actual_log_path}")
        
        # Read and sanitize actual log
        with open(actual_log_path, 'r') as f:
            actual_content = sanitize_log_content(f.read())
        
        # Handle UPDATE_GOLDEN mode
        if os.environ.get('UPDATE_GOLDEN'):
            os.makedirs(os.path.dirname(golden_log_path), exist_ok=True)
            with open(golden_log_path, 'w') as f:
                f.write(actual_content)
            print(f"Updated golden file: {golden_log_path}")
            return actual_content, None
        
        # Compare with golden
        self.assertTrue(os.path.exists(golden_log_path),
                      f"Missing golden file: {golden_log_path}")
        
        with open(golden_log_path, 'r') as f:
            golden_content = f.read()
        
        if actual_content != golden_content:
            # Show diff
            actual_lines = actual_content.split('\n')
            golden_lines = golden_content.split('\n')
            diff_msg = f"\n{test_name} log differs from golden:\n"
            diff_msg += f"Expected {len(golden_lines)} lines, got {len(actual_lines)} lines\n"
            
            # Show first difference
            for i, (golden_line, actual_line) in enumerate(zip(golden_lines, actual_lines)):
                if golden_line != actual_line:
                    diff_msg += f"First diff at line {i+1}:\n"
                    diff_msg += f"  Golden: {golden_line}\n"
                    diff_msg += f"  Actual: {actual_line}\n"
                    break
            
            self.fail(diff_msg)
        
        return actual_content, golden_content


class TestWithGoldenLogs(GoldenLogTestBase):
    """
    Test using golden log file comparison.
    
    Each test creates its own log file in test_logs/ directory.
    Run with UPDATE_GOLDEN=1 to update the golden files.
    """
    
    @classmethod
    def setUpClass(cls):
        """Set up test directories."""
        test_dir = os.path.dirname(os.path.abspath(__file__))
        cls.test_logs_dir = os.path.join(test_dir, "test_logs")
        cls.golden_dir = os.path.join(test_dir, "golden_logs")
        
        # Create test logs directory
        os.makedirs(cls.test_logs_dir, exist_ok=True)
        
    def setUp(self):
        """Set up logging for this specific test."""
        # Get the current test name
        log_filename = f"{self._testMethodName}.log"
        self.log_path = os.path.join(self.test_logs_dir, log_filename)
        
        # Configure all relevant loggers to write to this test's log file
        self.test_handlers = GlobalLoggerConfig().for_testing(self.log_path)
        
    def tearDown(self):
        """Clean up logging handlers."""
        if hasattr(self, 'test_handlers'):
            for handler in self.test_handlers:
                handler.close()
    
    def compare_with_golden(self, test_name: str):
        """
        Compare actual log with golden file (convenience method for TestWithGoldenLogs).
        
        Args:
            test_name: Name of the test (typically self._testMethodName)
        """
        actual_log_path = os.path.join(self.test_logs_dir, f"{test_name}.log")
        golden_log_path = os.path.join(self.golden_dir, f"{test_name}.log")
        return super().compare_with_golden(actual_log_path, golden_log_path, test_name)

    @async_test
    async def test_perfect_performance(self):
        """Test with perfect performance (100% correct, deterministic)."""
        # Create fresh fake API for this test
        fake_api = FakeTaskScriptAPI(
            touch_response_delay=0.01,
            food_dispense_delay=0.01,
            correct_touch_probability=1.0,
            food_retrieval_probability=1.0,
            random_seed=12345,
        )
        
        script = _FiveChoiceInitialTouchTrainingScript(
            name="Perfect Test",
            allow_multiple_touches=True,
            touch_task_timeout=10.0,
            food_reward_amount=45.0,
            num_trials=3,
            inter_trial_interval=0.01,
            mouse_id="test_mouse_001"
        )
        
        script.initialize(fake_api)
        await script.run_script(touch_pad_i_list=[0, 2, 4])
        
        # Verify event ordering
        self.assertEqual(len(fake_api.events), 7)  # 4 food + 3 touch
        self.assertIsInstance(fake_api.events[0], FoodEvent)  # Initial food
        self.assertIsInstance(fake_api.events[1], TouchEvent)  # Trial 1 touch
        self.assertIsInstance(fake_api.events[2], FoodEvent)  # Trial 1 reward
        
        # Compare log with golden file
        self.compare_with_golden(self._testMethodName)

    @async_test
    async def test_mixed_performance(self):
        """Test with mixed correct/incorrect responses (deterministic)."""
        # Create fresh fake API for this test
        fake_api = FakeTaskScriptAPI(
            touch_response_delay=0.01,
            food_dispense_delay=0.01,
            correct_touch_probability=0.5,  # 50% correct
            food_retrieval_probability=1.0,
            random_seed=54321,  # Fixed seed
        )
        
        script = _FiveChoiceInitialTouchTrainingScript(
            name="Mixed Test",
            allow_multiple_touches=True,
            touch_task_timeout=10.0,
            food_reward_amount=45.0,
            num_trials=5,
            inter_trial_interval=0.01,
            mouse_id="test_mouse_002"
        )
        
        # Generate deterministic touch pad sequence
        import random
        rng = random.Random(100)
        touch_pads = [rng.randint(0, 4) for _ in range(5)]
        
        script.initialize(fake_api)
        await script.run_script(touch_pad_i_list=touch_pads)
        
        # Verify we have both correct and incorrect
        correct = fake_api.get_correct_touch_count()
        incorrect = fake_api.get_incorrect_touch_count()
        self.assertGreater(correct, 0)
        self.assertGreater(incorrect, 0)
        self.assertEqual(correct + incorrect, 5)
        
        # Compare log with golden file
        self.compare_with_golden(self._testMethodName)

    @async_test
    async def test_imperfect_performance(self):
        """Test scenario where animal makes many mistakes (longer run)."""
        # Create fresh fake API for this test
        import random
        rng = random.Random(200)
        test_script = _FiveChoiceInitialTouchTrainingScript(
            name="Imperfect Test",
            allow_multiple_touches=True,
            touch_task_timeout=10.0,
            food_reward_amount=45.0,
            num_trials=100,
            inter_trial_interval=0.01,
            mouse_id="test_mouse_003"
        )

        fake_api = FakeTaskScriptAPI(
            touch_response_delay=[rng.uniform(0.01, 0.02) for _ in range(test_script.num_trials)],
            food_dispense_delay=[rng.uniform(0.01, 0.02) for _ in range(test_script.num_trials)],
            correct_touch_probability=0.5,
            food_retrieval_probability=1.0,
            random_seed=54321,  # Fixed seed for deterministic results
        )
        
        
        # Generate deterministic touch pad sequence
        touch_pads = [rng.randint(0, 4) for _ in range(test_script.num_trials)]
        
        # Act: Run the script
        test_script.initialize(fake_api)
        await test_script.run_script(touch_pad_i_list=touch_pads)
        
        # Verify mixed results
        correct_count = fake_api.get_correct_touch_count()
        incorrect_count = fake_api.get_incorrect_touch_count()
        self.assertGreater(correct_count, 0)
        self.assertGreater(incorrect_count, 0)
        self.assertEqual(correct_count + incorrect_count, test_script.num_trials)
        
        # Compare log with golden file
        self.compare_with_golden(self._testMethodName)

    @async_test
    async def test_unified_event_ordering(self):
        """Test that events list maintains chronological order across event types."""
        # Create fresh fake API for this test
        fake_api = FakeTaskScriptAPI(
            touch_response_delay=0.01,
            food_dispense_delay=0.01,
            correct_touch_probability=1.0,
            food_retrieval_probability=1.0,
            random_seed=99999,
        )
        
        test_script = _FiveChoiceInitialTouchTrainingScript(
            name="Event Order Test",
            allow_multiple_touches=True,
            touch_task_timeout=10.0,
            food_reward_amount=45.0,
            num_trials=2,
            inter_trial_interval=0.01,
            mouse_id="test_mouse_004"
        )
        
        # Generate deterministic touch pad sequence
        touch_pads = [1, 3]  # Fixed sequence for this test
        
        # Act
        test_script.initialize(fake_api)
        await test_script.run_script(touch_pad_i_list=touch_pads)
        
        # Assert: Check that events are in chronological order
        # Should have pattern: Food, Touch, Food, Touch, Food
        # (initial food, trial1 touch, trial1 food, trial2 touch, trial2 food)
        self.assertEqual(len(fake_api.events), 5)
        
        self.assertIsInstance(fake_api.events[0], FoodEvent, "First event should be initial food")
        self.assertIsInstance(fake_api.events[1], TouchEvent, "Second event should be trial 1 touch")
        self.assertIsInstance(fake_api.events[2], FoodEvent, "Third event should be trial 1 food reward")
        self.assertIsInstance(fake_api.events[3], TouchEvent, "Fourth event should be trial 2 touch")
        self.assertIsInstance(fake_api.events[4], FoodEvent, "Fifth event should be trial 2 food reward")
        
        # Verify timestamps are in order
        for i in range(len(fake_api.events) - 1):
            self.assertLessEqual(
                fake_api.events[i].timestamp,
                fake_api.events[i + 1].timestamp,
                f"Event {i} timestamp should be <= event {i+1} timestamp"
            )
        
        # Compare log with golden file
        self.compare_with_golden(self._testMethodName)

    @async_test
    async def test_food_not_retrieved(self):
        """Test scenario where animal sometimes doesn't retrieve food."""
        fake_api = FakeTaskScriptAPI(
            touch_response_delay=0.01,
            food_dispense_delay=0.01,
            correct_touch_probability=1.0,
            food_retrieval_probability=0.6,  # Only retrieves 60% of food
            random_seed=77777,
        )
        
        script = _FiveChoiceInitialTouchTrainingScript(
            name="Food Not Retrieved Test",
            allow_multiple_touches=True,
            touch_task_timeout=10.0,
            food_reward_amount=45.0,
            num_trials=5,
            inter_trial_interval=0.01,
            mouse_id="test_mouse_005"
        )
        
        script.initialize(fake_api)
        await script.run_script(touch_pad_i_list=[0, 1, 2, 3, 4])
        
        # Verify some food was not retrieved
        total_food = len(fake_api.food_events)
        successful_food = fake_api.get_successful_food_count()
        self.assertGreater(total_food, 0)
        self.assertLess(successful_food, total_food)
        
        self.compare_with_golden(self._testMethodName)

    @async_test
    async def test_no_response_timeout(self):
        """Test scenario where animal sometimes doesn't respond (timeout)."""
        # Custom FakeTaskScriptAPI that can simulate no response
        fake_api = FakeTaskScriptAPI(
            touch_response_delay=1.0,  # Longer than timeout
            food_dispense_delay=0.01,
            correct_touch_probability=0.0,  # Never touches (simulates no response)
            food_retrieval_probability=1.0,
            random_seed=11111,
        )
        
        script = _FiveChoiceInitialTouchTrainingScript(
            name="Timeout Test",
            allow_multiple_touches=True,
            touch_task_timeout=0.5,  # Short timeout
            food_reward_amount=45.0,
            num_trials=3,
            inter_trial_interval=0.01,
            mouse_id="test_mouse_006"
        )
        
        script.initialize(fake_api)
        await script.run_script(touch_pad_i_list=[1, 2, 3])
        
        # Verify timeouts occurred
        touch_events = fake_api.touch_events
        self.assertEqual(len(touch_events), 3)
        # In training mode, timeouts result in None or incorrect touches
        
        self.compare_with_golden(self._testMethodName)

    @async_test
    async def test_single_touch_mode(self):
        """Test with allow_multiple_touches=False."""
        fake_api = FakeTaskScriptAPI(
            touch_response_delay=0.01,
            food_dispense_delay=0.01,
            correct_touch_probability=0.7,
            food_retrieval_probability=1.0,
            random_seed=22222,
        )
        
        script = _FiveChoiceInitialTouchTrainingScript(
            name="Single Touch Test",
            allow_multiple_touches=False,  # Key difference
            touch_task_timeout=10.0,
            food_reward_amount=45.0,
            num_trials=5,
            inter_trial_interval=0.01,
            mouse_id="test_mouse_007"
        )
        
        script.initialize(fake_api)
        await script.run_script(touch_pad_i_list=[0, 1, 2, 3, 4])
        
        # Verify all touch events have allow_multiple_touches=False
        for event in fake_api.touch_events:
            self.assertFalse(event.allow_multiple_touches)
        
        self.compare_with_golden(self._testMethodName)

    @async_test
    async def test_level1_script_instance(self):
        """Test the pre-configured Level 1 training script."""
        fake_api = FakeTaskScriptAPI(
            touch_response_delay=0.01,
            food_dispense_delay=0.01,
            correct_touch_probability=0.8,
            food_retrieval_probability=1.0,
            random_seed=33333,
        )
        
        # Use the actual exported script (has timeout=inf, inter_trial_interval=30)
        FiveChoiceLevel1TrainingScript.initialize(fake_api)
        
        # Override num_trials for faster testing
        original_trials = FiveChoiceLevel1TrainingScript.num_trials
        FiveChoiceLevel1TrainingScript.num_trials = 3
        
        # Generate deterministic sequence
        import random
        rng = random.Random(300)
        touch_pads = [rng.randint(0, 4) for _ in range(3)]
        
        # Also reduce ITI for test speed
        original_iti = FiveChoiceLevel1TrainingScript.inter_trial_interval
        FiveChoiceLevel1TrainingScript.inter_trial_interval = 0.01
        
        try:
            await FiveChoiceLevel1TrainingScript.run_script(touch_pad_i_list=touch_pads)
            
            # Verify script ran correctly
            self.assertGreater(len(fake_api.events), 0)
            self.assertEqual(len(fake_api.touch_events), 3)
            
            self.compare_with_golden(self._testMethodName)
        finally:
            # Restore original values
            FiveChoiceLevel1TrainingScript.num_trials = original_trials
            FiveChoiceLevel1TrainingScript.inter_trial_interval = original_iti

    @async_test
    async def test_error_conditions(self):
        """Test error handling for invalid inputs."""
        fake_api = FakeTaskScriptAPI(
            touch_response_delay=0.01,
            food_dispense_delay=0.01,
            correct_touch_probability=1.0,
            food_retrieval_probability=1.0,
            random_seed=44444,
        )
        
        # Test 1: Mismatched touch_pad_i_list length
        script = _FiveChoiceInitialTouchTrainingScript(
            name="Error Test",
            allow_multiple_touches=True,
            touch_task_timeout=10.0,
            food_reward_amount=45.0,
            num_trials=3,
            inter_trial_interval=0.01,
            mouse_id="test_mouse_008"
        )
        
        script.initialize(fake_api)
        
        # Should raise RuntimeError for length mismatch
        with self.assertRaises(RuntimeError) as ctx:
            await script.run_script(touch_pad_i_list=[0, 1])  # Only 2, expects 3
        
        self.assertIn("length does not match", str(ctx.exception))
        
        # Test 2: Invalid touch pad index
        with self.assertRaises(RuntimeError) as ctx:
            await script.run_script(touch_pad_i_list=[0, 5, 2])  # 5 is invalid
        
        self.assertIn("invalid values", str(ctx.exception))
        
        actual_content, _golden_content = self.compare_with_golden(self._testMethodName)
        error_logs = [line for line in actual_content.split('\n') if 'ERROR' in line]
        self.assertGreater(len(error_logs), 0)

    @async_test
    async def test_house_light_on_off(self):
        """Test basic house light on/off functionality."""
        fake_api = FakeTaskScriptAPI(
            touch_response_delay=0.01,
            food_dispense_delay=0.01,
            correct_touch_probability=1.0,
            food_retrieval_probability=1.0,
            random_seed=55555,
        )
        
        # Test turning light on
        self.assertFalse(fake_api.house_light_is_on)
        result = await fake_api.house_light_switch(on=True)
        self.assertTrue(result)
        self.assertTrue(fake_api.house_light_is_on)
        
        # Test turning light off
        result = await fake_api.house_light_switch(on=False)
        self.assertTrue(result)
        self.assertFalse(fake_api.house_light_is_on)
        
        # Verify events were recorded
        self.assertEqual(len(fake_api.house_light_events), 2)
        self.assertTrue(fake_api.house_light_events[0].turned_on)
        self.assertFalse(fake_api.house_light_events[1].turned_on)
        
        self.compare_with_golden(self._testMethodName)

    @async_test
    async def test_house_light_with_duration(self):
        """Test house light with timed duration (automatic off)."""
        fake_api = FakeTaskScriptAPI(
            touch_response_delay=0.01,
            food_dispense_delay=0.01,
            correct_touch_probability=1.0,
            food_retrieval_probability=1.0,
            random_seed=66666,
        )
        
        # Turn on light with 0.1 second duration
        self.assertFalse(fake_api.house_light_is_on)
        start_time = time.time()
        result = await fake_api.house_light_switch(on=True, duration=0.1)
        elapsed = time.time() - start_time
        
        self.assertTrue(result)
        # Light should be off after duration
        self.assertFalse(fake_api.house_light_is_on)
        # Should have taken approximately 0.1 seconds
        self.assertGreater(elapsed, 0.09)
        self.assertLess(elapsed, 0.15)
        
        # Should have 2 events: on, then automatic off
        self.assertEqual(len(fake_api.house_light_events), 2)
        self.assertTrue(fake_api.house_light_events[0].turned_on)
        self.assertEqual(fake_api.house_light_events[0].duration, 0.1)
        self.assertFalse(fake_api.house_light_events[1].turned_on)
        
        self.compare_with_golden(self._testMethodName)

    @async_test
    async def test_house_light_punishment_scenario(self):
        """Test house light in a punishment scenario (incorrect touch)."""
        fake_api = FakeTaskScriptAPI(
            touch_response_delay=0.01,
            food_dispense_delay=0.01,
            correct_touch_probability=0.0,  # Always incorrect
            food_retrieval_probability=1.0,
            random_seed=77777,
        )
        
        # Simulate a test trial with punishment
        # 1. Present touch task
        touch_result = await fake_api.send_touch_task(
            index=2,
            allow_multiple_touches=False,
            timeout_duration=5.0
        )
        
        # Should be incorrect
        self.assertNotEqual(touch_result, 2)
        
        # 2. Apply punishment: turn on house light for 5 seconds
        await fake_api.house_light_switch(on=True, duration=0.05)  # Short for test speed
        
        # 3. Verify no food was given (punishment)
        self.assertEqual(len(fake_api.food_events), 0)
        
        # 4. Verify house light was used
        self.assertEqual(len(fake_api.house_light_events), 2)  # on + auto off
        
        # 5. Check event ordering: touch, then house light
        self.assertEqual(len(fake_api.events), 3)  # TouchEvent, HouseLightEvent (on), HouseLightEvent (off)
        self.assertIsInstance(fake_api.events[0], TouchEvent)
        self.assertIsInstance(fake_api.events[1], HouseLightEvent)
        self.assertIsInstance(fake_api.events[2], HouseLightEvent)
        
        self.compare_with_golden(self._testMethodName)


class TestMultiSessionSimulation(GoldenLogTestBase):
    """
    Test class that simulates multiple sessions with separate log files.
    
    This demonstrates:
    - Multiple sessions with independent logs
    - Training vs test session types
    - Longer runs (100 trials each)
    - Subdirectory organization for session logs
    """
    
    @classmethod
    def setUpClass(cls):
        """Set up test directories."""
        test_dir = os.path.dirname(os.path.abspath(__file__))
        cls.test_logs_dir = os.path.join(test_dir, "test_logs")
        cls.golden_dir = os.path.join(test_dir, "golden_logs")
        cls.session_logs_dir = os.path.join(cls.test_logs_dir, "multi_session_logs")
        cls.golden_session_logs_dir = os.path.join(cls.golden_dir, "multi_session_logs")
        
        # Create directories
        os.makedirs(cls.test_logs_dir, exist_ok=True)
        os.makedirs(cls.session_logs_dir, exist_ok=True)
        os.makedirs(cls.golden_session_logs_dir, exist_ok=True)
        
    def _cleanup_logger(self, handlers: list):
        """Clean up logging handlers."""
        for handler in handlers:
            handler.close()
    
    def _compare_session_log_with_golden(self, session_name: str):
        """Compare a session log with its golden file."""
        actual_log_path = os.path.join(self.session_logs_dir, f"{session_name}.log")
        golden_log_path = os.path.join(self.golden_session_logs_dir, f"{session_name}.log")
        self.compare_with_golden(actual_log_path, golden_log_path, session_name)
    
    @async_test
    async def test_three_sessions_two_training_one_test(self):
        """
        Simulate 3 sessions with separate logs:
        - Session 1: Training (100 trials)
        - Session 2: Training (100 trials)
        - Session 3: Test (100 trials)
        
        Each session writes to its own log file in the multi_session_logs subdirectory.
        """
        sessions = [
            {
                'name': 'session_01_training',
                'session_type': 'training',
                'allow_multiple_touches': True,
                'correct_touch_probability': 0.7,
                'random_seed': 13579
            },
            {
                'name': 'session_02_training',
                'session_type': 'training',
                'allow_multiple_touches': True,
                'correct_touch_probability': 0.75,
                'random_seed': 24680
            },
            {
                'name': 'session_03_test',
                'session_type': 'test',
                'allow_multiple_touches': False,
                'correct_touch_probability': 0.8,
                'random_seed': 97531
            }
        ]
        
        num_trials = 100
        
        for session_config in sessions:
            session_name = session_config['name']
            session_type = session_config['session_type']
            log_path = os.path.join(self.session_logs_dir, f"{session_name}.log")
            
            # Configure logging for this session
            handlers = GlobalLoggerConfig().for_testing(log_path)
            
            try:
                # logger = get_logger(session_name)
                # logger.info(f"Starting {session_type} session: {session_name}")
                
                # Create fresh fake API for this session
                import random
                rng = random.Random(session_config['random_seed'])
                
                fake_api = FakeTaskScriptAPI(
                    touch_response_delay=[rng.uniform(0.01, 0.03) for _ in range(num_trials)],
                    food_dispense_delay=[rng.uniform(0.01, 0.02) for _ in range(num_trials)],
                    correct_touch_probability=session_config['correct_touch_probability'],
                    food_retrieval_probability=0.95,
                    random_seed=session_config['random_seed'],
                )
                
                # Create script with appropriate settings
                script = _FiveChoiceInitialTouchTrainingScript(
                    name=session_name,
                    allow_multiple_touches=session_config['allow_multiple_touches'],
                    touch_task_timeout=10.0,
                    food_reward_amount=45.0,
                    num_trials=num_trials,
                    inter_trial_interval=0.01,
                    mouse_id=f"test_mouse_{session_name}"
                )
                
                # Generate deterministic touch pad sequence for this session
                touch_pads = [rng.randint(0, 4) for _ in range(num_trials)]
                
                # Run the session
                script.initialize(fake_api)
                await script.run_script(touch_pad_i_list=touch_pads)
                
                # Log session summary
                correct_count = fake_api.get_correct_touch_count()
                incorrect_count = fake_api.get_incorrect_touch_count()
                successful_food = fake_api.get_successful_food_count()
                
                # logger.info(f"Session {session_name} completed:")
                # logger.info(f"  Total trials: {num_trials}")
                # logger.info(f"  Correct touches: {correct_count}")
                # logger.info(f"  Incorrect touches: {incorrect_count}")
                # logger.info(f"  Accuracy: {correct_count / num_trials * 100:.1f}%")
                # logger.info(f"  Food retrieved: {successful_food}")
                
                # Verify the session ran correctly
                self.assertEqual(correct_count + incorrect_count, num_trials,
                               f"Session {session_name}: touch count mismatch")
                self.assertGreater(correct_count, 0,
                                 f"Session {session_name}: no correct touches")
                
                # Verify log file was created and has content
                self.assertTrue(os.path.exists(log_path),
                              f"Log file not created: {log_path}")
                
                with open(log_path, 'r') as f:
                    log_content = f.read()
                    self.assertGreater(len(log_content), 0,
                                     f"Log file is empty: {log_path}")
                    self.assertIn(session_name, log_content,
                                f"Session name not found in log: {log_path}")
                
            finally:
                # Clean up logging for this session
                self._cleanup_logger(handlers)
            
            # Compare this session's log with golden file
            self._compare_session_log_with_golden(session_name)
        
        # Verify all three logs were created
        for session_config in sessions:
            log_path = os.path.join(self.session_logs_dir, f"{session_config['name']}.log")
            self.assertTrue(os.path.exists(log_path),
                          f"Missing session log: {log_path}")
            
            # Verify log has substantial content
            log_size = os.path.getsize(log_path)
            self.assertGreater(log_size, 1000,
                             f"Log file too small (only {log_size} bytes): {log_path}")
