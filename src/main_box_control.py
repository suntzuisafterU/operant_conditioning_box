#!/usr/bin/env python3
"""Entry point for touch box control system — runs Five Choice """
# Run this script with the system python on the rpi to run the system.
# Takes command line arguments to specify which script to run and its parameters.

import asyncio
import faulthandler
import sys
import os
import signal
import argparse
from datetime import datetime

from common.config import ConfigManager
from common.logging_config import configure_global_logging, get_logger
from common.constants import DEFAULT_LOG_PATH, DEFAULT_LOG_LEVEL
from event_log_parsing.event_log_parsing import EventLogParser, format_report

try:
    from control_task_user_scripts.five_choice_default_user_scripts import (
        _FiveChoiceInitialTouchTrainingScript,
        _FiveChoiceStandardTouchTrainingScript,
        _FiveChoiceTestScript,
    )
    from control_task_script_api.api import RealTaskScriptAPI
    SCRIPT_CLASSES = {
        'level1_training': _FiveChoiceInitialTouchTrainingScript,
        'level2_training': _FiveChoiceStandardTouchTrainingScript,
        'level1_test': _FiveChoiceTestScript,
    }
except ImportError:
    RealTaskScriptAPI = None
    SCRIPT_CLASSES = {
        'level1_training': None,
        'level2_training': None,
        'level1_test': None,
    }

# Initialize logger for this module
logger = get_logger(__name__)

def generate_summary_report(log_file_path: str):
    """Generate and print the session summary report."""
    print("\n" * 2)
    print("=" * 80)
    print("SESSION SUMMARY")
    print("=" * 80)
    print()
    
    parser = EventLogParser()
    stats = parser.parse_file(log_file_path)
    print(format_report(stats))


def create_arg_parser():
    """Create and configure the argument parser with subcommands."""
    main_epilog = """
Examples:
  # Run Five Choice task with defaults
  ./main_box_control.py five_choice
  
  # Run Five Choice task with custom mouse ID
  ./main_box_control.py five_choice --mouse-id Mouse_042
  
  # View help for a specific task
  ./main_box_control.py five_choice --help
  ./main_box_control.py pd --help
  ./main_box_control.py tunl --help
"""
    
    parser = argparse.ArgumentParser(
        description='RATS - Rodent Automated Touch Screen System',
        formatter_class=argparse.ArgumentDefaultsHelpFormatter,
        epilog=main_epilog
    )
    
    # Create subparsers for different task types
    subparsers = parser.add_subparsers(
        dest='task_type',
        required=True,
        help='Type of behavioral task to run'
    )
    
    # Five Choice subcommand
    five_choice_example = """
Example with defaults:
  ./main_box_control.py five_choice \\
    --script-type level1_training \\
    --name "Five Choice Task" \\
    --allow-multiple-touches \\
    --touch-task-timeout 10.0 \\
    --food-reward-amount 45.0 \\
    --num-trials 30 \\
    --inter-trial-interval 2.0 \\
    --mouse-id unknown
"""
    
    five_choice_parser = subparsers.add_parser(
        'five_choice',
        help='Run a Five Choice Serial Reaction Time task',
        formatter_class=argparse.ArgumentDefaultsHelpFormatter,
        epilog=five_choice_example
    )
    
    # Script selection for Five Choice
    five_choice_parser.add_argument(
        '--script-type',
        type=str,
        choices=list(SCRIPT_CLASSES.keys()),
        default='level1_training',
        help='Which Five Choice script to run'
    )
    
    # Script parameters for Five Choice
    five_choice_parser.add_argument(
        '--name',
        type=str,
        default='Five Choice Task',
        help='Descriptive name for the script/session'
    )
    
    five_choice_parser.add_argument(
        '--allow-multiple-touches',
        action='store_true',
        default=True,
        help='Allow multiple touches before timeout'
    )
    
    five_choice_parser.add_argument(
        '--no-multiple-touches',
        action='store_false',
        dest='allow_multiple_touches',
        help='Disallow multiple touches (only first touch counts)'
    )
    
    five_choice_parser.add_argument(
        '--touch-task-timeout',
        type=float,
        default=10.0,
        help='Timeout duration for touch tasks (seconds)'
    )
    
    five_choice_parser.add_argument(
        '--food-reward-amount',
        type=float,
        default=45.0,
        help='Amount of food to dispense per reward (hardware-specific units)'
    )
    
    five_choice_parser.add_argument(
        '--num-trials',
        type=int,
        default=30,
        help='Number of trials to run'
    )
    
    five_choice_parser.add_argument(
        '--inter-trial-interval',
        type=float,
        default=2.0,
        help='Time between trials (seconds)'
    )
    
    five_choice_parser.add_argument(
        '--mouse-id',
        type=str,
        default='unknown',
        help='Subject/mouse identifier'
    )
    
    # PD (Paired Discrimination) subcommand
    pd_example = """
Example with defaults:
  ./main_box_control.py pd --mouse-id unknown

Note: This task is not yet implemented.
"""
    
    pd_parser = subparsers.add_parser(
        'pd',
        help='Run a Paired Discrimination task (not yet implemented)',
        formatter_class=argparse.ArgumentDefaultsHelpFormatter,
        epilog=pd_example
    )
    
    pd_parser.add_argument(
        '--mouse-id',
        type=str,
        default='unknown',
        help='Subject/mouse identifier'
    )
    
    # TUNL (Trial-Unique Nonmatching-to-Location) subcommand
    tunl_example = """
Example with defaults:
  ./main_box_control.py tunl --mouse-id unknown

Note: This task is not yet implemented.
"""
    
    tunl_parser = subparsers.add_parser(
        'tunl',
        help='Run a TUNL task (not yet implemented)',
        formatter_class=argparse.ArgumentDefaultsHelpFormatter,
        epilog=tunl_example
    )
    
    tunl_parser.add_argument(
        '--mouse-id',
        type=str,
        default='unknown',
        help='Subject/mouse identifier'
    )
    
    return parser


def main_five_choice(
    script_type: str,
    name: str,
    allow_multiple_touches: bool,
    touch_task_timeout: float,
    food_reward_amount: float,
    num_trials: int,
    inter_trial_interval: float,
    mouse_id: str
):
    """
    Main execution function for Five Choice tasks.
    
    Args:
        script_type: Which script class to instantiate
        name: Descriptive name for the script/session
        allow_multiple_touches: Whether to allow multiple touches before timeout
        touch_task_timeout: Timeout duration for touch tasks (seconds)
        food_reward_amount: Amount of food to dispense per reward
        num_trials: Number of trials to run
        inter_trial_interval: Time between trials (seconds)
        mouse_id: Subject/mouse identifier
    """
    if RealTaskScriptAPI is None:
        raise RuntimeError(
            "Hardware dependencies (RPi.GPIO, smbus2) are not available on this machine."
        )

    # Load configuration
    config = ConfigManager()

    # Configure global logging based on config file with timestamp
    logging_config = config.get_logging_config()

    # When launched by the Go runner, RATS_LOG_PATH is the canonical log
    # file the runner is capturing this process's stdout/stderr into.
    # logging_config.get_logger detects the same env var and skips its
    # FileHandler, so the StreamHandler -> stdout -> Go's fd is the only
    # writer to this file. The summary parser at the end reads it back.
    runner_log_path = os.environ.get("RATS_LOG_PATH")
    if runner_log_path:
        log_file_path = runner_log_path
    else:
        log_file_base = logging_config.get("log_file_path", DEFAULT_LOG_PATH)
        timestamp = datetime.now().strftime("%Y%m%d_%H%M%S")
        if log_file_base.endswith('.log'):
            log_file_path = log_file_base.replace('.log', f'_{timestamp}.log')
        else:
            log_file_path = f"{log_file_base}_{timestamp}"
    
    configure_global_logging(
        log_level=logging_config.get("log_level", DEFAULT_LOG_LEVEL),
        log_file_path=log_file_path,
    )

    faulthandler.enable()

    logger.info("RATS system starting up...")
    logger.info(f"Configuration loaded from: {config.config_file_path}")
    logger.info(f"Log level set to: {logging_config.get('log_level', 'INFO')}")
    logger.info(f"Task type: five_choice")
    logger.info(f"Script type: {script_type}")
    logger.info(f"Mouse ID: {mouse_id}")
    
    # Dynamically instantiate the script based on CLI arguments
    ScriptClass = SCRIPT_CLASSES[script_type]
    script = ScriptClass(
        name=name,
        allow_multiple_touches=allow_multiple_touches,
        touch_task_timeout=touch_task_timeout,
        food_reward_amount=food_reward_amount,
        num_trials=num_trials,
        inter_trial_interval=inter_trial_interval,
        mouse_id=mouse_id,
    )
    
    # Initialize the script with the API
    api = RealTaskScriptAPI()
    script.initialize(api)
    
    def _handle_sigterm(signum, frame):
        logger.info("Received SIGTERM, shutting down...")
        logger.info("RATS system shutting down.")
        try:
            generate_summary_report(log_file_path)
        except KeyboardInterrupt:
            print("\n\nSecond interrupt received, exiting immediately.")
            sys.exit(130)
        sys.exit(143)  # Standard exit code for SIGTERM (128 + 15)

    signal.signal(signal.SIGTERM, _handle_sigterm)

    exit_code = 0

    try:
        logger.info("Starting task script execution...")
        asyncio.run(script.run_script())
        logger.info("Task script completed successfully.")
    except KeyboardInterrupt:
        logger.info("Received keyboard interrupt, shutting down...")
        exit_code = 130  # Standard exit code for Ctrl-C
    except Exception as e:
        logger.error(f"Unexpected error during script execution: {e}")
        exit_code = 1
        raise
    finally:
        logger.info("RATS system shutting down.")

        # Always generate session summary report, even on interrupt
        try:
            generate_summary_report(log_file_path)
        except KeyboardInterrupt:
            # If user hits Ctrl-C again during summary generation, exit immediately
            print("\n\nSecond interrupt received, exiting immediately.")
            sys.exit(130)

        sys.exit(exit_code)


def main_pd(mouse_id: str):
    """
    Main execution function for Probabilistic Discounting tasks.
    
    Args:
        mouse_id: Subject/mouse identifier
    """
    logger.error("PD task is not yet implemented")
    raise NotImplementedError("Probabilistic Discounting task not yet implemented")


def main_tunl(mouse_id: str):
    """
    Main execution function for TUNL tasks.
    
    Args:
        mouse_id: Subject/mouse identifier
    """
    logger.error("TUNL task is not yet implemented")
    raise NotImplementedError("TUNL (Trial-Unique Nonmatching-to-Location) task not yet implemented")


if __name__ == "__main__":
    # Check for RATS_RUN_DIR environment variable to set working directory
    run_dir = os.environ.get('RATS_RUN_DIR')
    if run_dir:
        # Create the directory if it doesn't exist
        os.makedirs(run_dir, exist_ok=True)
        # Change to the specified directory
        os.chdir(run_dir)
        print(f"Working directory set to: {os.getcwd()}")
    
    parser = create_arg_parser()
    args = parser.parse_args()
    
    # Route to appropriate main function based on task type
    if args.task_type == 'five_choice':
        main_five_choice(
            script_type=args.script_type,
            name=args.name,
            allow_multiple_touches=args.allow_multiple_touches,
            touch_task_timeout=args.touch_task_timeout,
            food_reward_amount=args.food_reward_amount,
            num_trials=args.num_trials,
            inter_trial_interval=args.inter_trial_interval,
            mouse_id=args.mouse_id,
        )
    elif args.task_type == 'pd':
        main_pd(mouse_id=args.mouse_id)
    elif args.task_type == 'tunl':
        main_tunl(mouse_id=args.mouse_id)
    else:
        logger.error(f"Unknown task type: {args.task_type}")
        sys.exit(1)
