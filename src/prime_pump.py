#!/usr/bin/env python3
"""
Prime the pump script - runs the food dispenser pump continuously until stopped.
"""

import argparse
import asyncio
import json
import os
import signal
import sys
import threading
import time
from datetime import datetime, timedelta
from pathlib import Path
from tqdm import tqdm
from hal import food_dispenser
from common.logging_config import get_logger

logger = get_logger(__name__)

# Global flag to control the priming loop
running = True
paused_event = threading.Event()
paused_event.set()
event_log_path = None
current_iteration = 0
pump_state = None  # Will be set to PumpState instance


class PumpState:
    """Manages persistent state for pump lifetime tracking."""
    
    def __init__(self, pump_id="main", state_dir="pump_state"):
        self.pump_id = pump_id
        self.state_dir = Path(state_dir)
        self.state_dir.mkdir(exist_ok=True)
        self.state_file = self.state_dir / f"pump_state_{pump_id}.json"
        self.state = self._load_state()
        self.session_start_iterations = self.state["total_lifetime_iterations"]
        
    def _load_state(self):
        """Load state from file or create new state."""
        if self.state_file.exists():
            try:
                with open(self.state_file, "r", encoding="utf-8") as f:
                    return json.load(f)
            except Exception as e:
                logger.warning(f"Failed to load state file: {e}. Creating new state.")
        
        return {
            "pump_id": self.pump_id,
            "total_lifetime_iterations": 0,
            "last_updated": None,
            "session_history": []
        }
    
    def save_state(self):
        """Save current state to file."""
        self.state["last_updated"] = datetime.now().isoformat()
        try:
            with open(self.state_file, "w", encoding="utf-8") as f:
                json.dump(self.state, f, indent=2)
        except Exception as e:
            logger.error(f"Failed to save state file: {e}")
    
    def add_iterations(self, count):
        """Add iterations to lifetime total."""
        self.state["total_lifetime_iterations"] += count
        self.save_state()
    
    def start_session(self, session_type, target_iterations=None):
        """Record the start of a new session."""
        session = {
            "type": session_type,
            "start_time": datetime.now().isoformat(),
            "start_lifetime_iterations": self.state["total_lifetime_iterations"],
            "target_iterations": target_iterations,
        }
        self.state["session_history"].append(session)
        self.save_state()
        return len(self.state["session_history"]) - 1
    
    def end_session(self, session_index, completed_iterations=None):
        """Record the end of a session.
        
        Args:
            session_index: Index of the session to end
            completed_iterations: Optional - if not provided, will calculate from lifetime totals
        """
        if session_index < len(self.state["session_history"]):
            session = self.state["session_history"][session_index]
            session["end_time"] = datetime.now().isoformat()
            session["end_lifetime_iterations"] = self.state["total_lifetime_iterations"]
            
            # Calculate session iterations from lifetime totals if not explicitly provided
            if completed_iterations is None:
                completed_iterations = (
                    session["end_lifetime_iterations"] - session["start_lifetime_iterations"]
                )
            
            session["session_iterations"] = completed_iterations
            self.save_state()
    
    def get_lifetime_total(self):
        """Get total lifetime iterations."""
        return self.state["total_lifetime_iterations"]
    
    def get_session_iterations(self):
        """Get iterations completed in current session."""
        return self.state["total_lifetime_iterations"] - self.session_start_iterations
    
    def reset(self):
        """Reset all state (use with caution)."""
        self.state = {
            "pump_id": self.pump_id,
            "total_lifetime_iterations": 0,
            "last_updated": None,
            "session_history": []
        }
        self.save_state()
        self.session_start_iterations = 0

def signal_handler(sig, frame):
    """Handle Ctrl+C gracefully"""
    global running, pump_state
    logger.info("Ctrl+C caught at iteration %s. Stopping pump.", current_iteration)
    _write_event_log("ctrl_c_caught")
    
    # Save state before exit
    if pump_state:
        pump_state.save_state()
        logger.info("State saved. Lifetime total: %s iterations", pump_state.get_lifetime_total())
    
    running = False
    sys.exit(0)

def _write_event_log(message):
    """Write a timestamped event to the long running test log if configured."""
    if not event_log_path:
        return
    line = f"{datetime.now().isoformat()} event={message} iterations={current_iteration}\n"
    with open(event_log_path, "a", encoding="utf-8") as log_file:
        log_file.write(line)

def _pause_listener():
    """Toggle pause/resume when the user presses Enter."""
    while running:
        try:
            input()
        except EOFError:
            break
        if not running:
            break
        if paused_event.is_set():
            paused_event.clear()
            logger.info("Paused by user at iteration %s.", current_iteration)
            _write_event_log("paused")
        else:
            paused_event.set()
            logger.info("Resumed by user at iteration %s.", current_iteration)
            _write_event_log("resumed")

def _should_log_iteration(iteration):
    if iteration <= 0:
        return True
    digits = len(str(iteration))
    interval = 10 ** (digits - 1)
    return iteration % interval == 0

async def prime_pump_loop(steps_per_cycle=100, sleep_milis=1, microstep_mode=2, cycle_sleep_secs=0.1):
    """
    Continuously run the pump to prime it.
    
    Args:
        steps_per_cycle: Number of steps to run per cycle
        sleep_milis: Sleep time between steps in milliseconds
        microstep_mode: Optional microstep mode (None uses current mode)
    """
    global pump_state, current_iteration
    
    # Start session tracking
    session_index = pump_state.start_session("prime")
    lifetime_start = pump_state.get_lifetime_total()
    logger.info(f"Starting priming session. Current lifetime total: {lifetime_start} iterations")
    
    cycle_count = 0
    checkpoint_interval = 100
    
    # Create progress bar (infinite mode since we don't know when it will stop)
    pbar = tqdm(
        desc="Priming",
        unit="cycle",
        bar_format="{desc}: {n_fmt} cycles [{elapsed}, Lifetime: {postfix}]"
    )
    pbar.set_postfix_str(f"{pump_state.get_lifetime_total()}")
    
    try:
        while running:
            try:
                cycle_count += 1
                current_iteration = cycle_count
                await food_dispenser.dispense(steps_per_cycle, sleep_milis, microstep_mode)
                
                # Update lifetime counter
                pump_state.add_iterations(1)
                
                # Update progress bar
                pbar.update(1)
                pbar.set_postfix_str(f"{pump_state.get_lifetime_total()}")
                
                # Checkpoint state periodically
                if cycle_count % checkpoint_interval == 0:
                    pump_state.save_state()
                    logger.debug(f"Checkpoint saved at cycle {cycle_count}")
                
                # Small delay between cycles to allow for any cleanup
                await asyncio.sleep(cycle_sleep_secs)
            except Exception as e:
                logger.error(f"Error during priming cycle {cycle_count}: {e}")
                break
    finally:
        pbar.close()
    
    # Finalize session (session iterations automatically calculated from lifetime totals)
    pump_state.end_session(session_index)
    pump_state.save_state()
    
    lifetime_total = pump_state.get_lifetime_total()
    session_iterations = lifetime_total - lifetime_start
    logger.info(
        f"Priming session complete. Session: {session_iterations} cycles. "
        f"Lifetime total: {lifetime_total} iterations."
    )

async def long_running_test_loop(
    total_target_iterations,
    steps_per_cycle=100,
    sleep_milis=1,
    microstep_mode=2,
    cycle_sleep_secs=0.1,
    siphon_check_interval=1000,
    siphon_check_duration=5,
):
    """
    Run the pump for a fixed number of iterations, with pause/resume support.

    Args:
        total_target_iterations: Total number of iterations to run
        steps_per_cycle: Number of steps to run per cycle
        sleep_milis: Sleep time between steps in milliseconds
        microstep_mode: Optional microstep mode (None uses current mode)
        cycle_sleep_secs: Sleep time between cycles in seconds
        siphon_check_interval: Pause every N iterations for siphon check
        siphon_check_duration: Duration in seconds for each siphon check pause
    """
    if total_target_iterations <= 0:
        raise ValueError("total_target_iterations must be positive")

    global event_log_path, current_iteration, pump_state
    timestamp = datetime.now().strftime("%Y%m%d_%H%M%S")
    event_log_path = f"pump_long_running_test_{timestamp}.log"
    logger.info(f"Logging long running test progress to {event_log_path}")
    
    # Start session tracking
    session_index = pump_state.start_session("long_running_test", total_target_iterations)
    lifetime_start = pump_state.get_lifetime_total()
    logger.info(f"Starting session. Current lifetime total: {lifetime_start} iterations")

    # Determine siphon check points
    if total_target_iterations < 1000:
        # For small runs, check once at midpoint
        siphon_check_points = {total_target_iterations // 2}
        logger.info(f"Siphon check scheduled at midpoint: iteration {total_target_iterations // 2}")
    else:
        # For larger runs, check at regular intervals
        siphon_check_points = set(range(siphon_check_interval, total_target_iterations, siphon_check_interval))
        logger.info(f"Siphon check scheduled every {siphon_check_interval} iterations")
    
    logger.info(f"Siphon check duration: {siphon_check_duration} seconds")

    start_time = time.time()
    checkpoint_interval = 100  # Save state every 100 iterations

    def log_to_file(iteration):
        """Log progress to file (separate from status bar display)."""
        if not _should_log_iteration(iteration) and iteration != 0 and iteration != total_target_iterations:
            return
        
        elapsed = time.time() - start_time
        percent = (iteration / total_target_iterations) * 100.0
        lifetime_total = pump_state.get_lifetime_total()
        
        if iteration > 0:
            avg_time_per_iter = elapsed / iteration
            remaining_iters = total_target_iterations - iteration
            estimated_remaining = avg_time_per_iter * remaining_iters
            eta = datetime.now() + timedelta(seconds=estimated_remaining)
            
            elapsed_str = str(timedelta(seconds=int(elapsed)))
            remaining_str = str(timedelta(seconds=int(estimated_remaining)))
            eta_str = eta.strftime("%Y-%m-%d %H:%M:%S")
            
            line = (
                f"{datetime.now().isoformat()} session_iterations={iteration} "
                f"lifetime_total={lifetime_total} target={total_target_iterations} "
                f"progress={percent:.2f}% elapsed={elapsed_str} remaining={remaining_str} eta={eta_str}\n"
            )
        else:
            line = (
                f"{datetime.now().isoformat()} session_iterations={iteration} "
                f"lifetime_total={lifetime_total} target={total_target_iterations} progress={percent:.2f}%\n"
            )
        
        with open(event_log_path, "a", encoding="utf-8") as log_file:
            log_file.write(line)

    iteration = 0
    current_iteration = iteration
    log_to_file(iteration)
    
    # Create progress bar
    pbar = tqdm(
        total=total_target_iterations,
        desc="Running",
        unit="iter",
        bar_format="{desc}: {percentage:3.0f}%|{bar}| {n_fmt}/{total_fmt} [{elapsed}<{remaining}, Lifetime: {postfix}]"
    )
    pbar.set_postfix_str(f"{pump_state.get_lifetime_total()}")

    try:
        while running and iteration < total_target_iterations:
            if not paused_event.is_set():
                pbar.set_description("Paused")
                await asyncio.sleep(0.1)
                continue
            
            pbar.set_description("Running")
            
            try:
                iteration += 1
                current_iteration = iteration
                await food_dispenser.dispense(steps_per_cycle, sleep_milis, microstep_mode)
                
                # Update lifetime counter
                pump_state.add_iterations(1)
                
                # Update progress bar
                pbar.update(1)
                pbar.set_postfix_str(f"{pump_state.get_lifetime_total()}")
                
                # Checkpoint state periodically
                if iteration % checkpoint_interval == 0:
                    pump_state.save_state()
                    logger.debug(f"Checkpoint saved at iteration {iteration}")
                
                log_to_file(iteration)
                
                # Check if siphon check is needed
                if iteration in siphon_check_points:
                    pbar.set_description(f"Siphon Check")
                    logger.info(f"Siphon check at iteration {iteration} - pausing for {siphon_check_duration} seconds")
                    _write_event_log(f"siphon_check_start")
                    await asyncio.sleep(siphon_check_duration)
                    logger.info(f"Siphon check complete at iteration {iteration}")
                    _write_event_log(f"siphon_check_complete")
                    pbar.set_description("Running")
                
                await asyncio.sleep(cycle_sleep_secs)
            except Exception as e:
                logger.error(f"Error during long running test iteration {iteration}: {e}")
                break
    finally:
        pbar.close()

    # Finalize session (session iterations automatically calculated from lifetime totals)
    pump_state.end_session(session_index)
    pump_state.save_state()
    
    total_elapsed = time.time() - start_time
    elapsed_str = str(timedelta(seconds=int(total_elapsed)))
    lifetime_total = pump_state.get_lifetime_total()
    session_iterations = lifetime_total - lifetime_start
    
    logger.info(
        f"Long running test complete. Session: {session_iterations} iterations in {elapsed_str}. "
        f"Lifetime total: {lifetime_total} iterations."
    )
    
    # Write final summary to log file
    line = (
        f"{datetime.now().isoformat()} test_complete session_iterations={session_iterations} "
        f"lifetime_total={lifetime_total} total_elapsed={elapsed_str}\n"
    )
    with open(event_log_path, "a", encoding="utf-8") as log_file:
        log_file.write(line)

def show_stats(pump_id):
    """Show lifetime statistics for a pump."""
    state = PumpState(pump_id)
    
    print("=" * 60)
    print(f"Pump Statistics: {pump_id}")
    print("=" * 60)
    print(f"\nLifetime Total Iterations: {state.get_lifetime_total()}")
    print(f"Last Updated: {state.state.get('last_updated', 'Never')}")
    print(f"\nSession History ({len(state.state['session_history'])} sessions):")
    print("-" * 60)
    
    for i, session in enumerate(state.state["session_history"], 1):
        print(f"\nSession {i}:")
        print(f"  Type: {session['type']}")
        print(f"  Start: {session['start_time']}")
        
        # Calculate session iterations
        if "end_lifetime_iterations" in session:
            session_iters = session["end_lifetime_iterations"] - session["start_lifetime_iterations"]
        else:
            # For incomplete sessions, show how many were completed before interruption
            session_iters = state.get_lifetime_total() - session["start_lifetime_iterations"]
        
        # Use stored value if available, otherwise use calculated
        session_iters = session.get("session_iterations", session_iters)
        
        if "end_time" in session:
            print(f"  End: {session['end_time']}")
            print(f"  Session Iterations: {session_iters}")
        else:
            print(f"  Status: Incomplete/Interrupted")
            print(f"  Session Iterations (so far): {session_iters}")
        
        if session.get('target_iterations'):
            completion_pct = (session_iters / session['target_iterations']) * 100
            print(f"  Target: {session['target_iterations']} iterations ({completion_pct:.1f}% complete)")
        
        print(f"  Lifetime at start: {session['start_lifetime_iterations']}")
        if "end_lifetime_iterations" in session:
            print(f"  Lifetime at end: {session['end_lifetime_iterations']}")
    
    print("\n" + "=" * 60)


def reset_stats(pump_id):
    """Reset lifetime statistics for a pump."""
    state = PumpState(pump_id)
    
    print("=" * 60)
    print(f"Reset Pump Statistics: {pump_id}")
    print("=" * 60)
    print(f"\nCurrent lifetime total: {state.get_lifetime_total()} iterations")
    print(f"WARNING: This will permanently reset all statistics!")
    
    confirmation = input("\nType 'RESET' to confirm: ")
    if confirmation == "RESET":
        state.reset()
        print(f"\nStatistics for pump '{pump_id}' have been reset.")
        logger.info(f"Reset statistics for pump '{pump_id}'")
    else:
        print("\nReset cancelled.")


def main(command, pump_id, total_target_iterations, steps_per_cycle, sleep_milis, microstep_mode, cycle_sleep_secs,
         siphon_check_interval, siphon_check_duration, no_confirm=False):
    """Main function to run pump priming or long running testing."""
    global pump_state
    
    # Handle stats and reset commands
    if command == "stats":
        show_stats(pump_id)
        return
    
    if command == "reset":
        reset_stats(pump_id)
        return
    
    # Initialize pump state for operational commands
    pump_state = PumpState(pump_id)
    
    signal.signal(signal.SIGINT, signal_handler)

    listener = None

    print("=" * 60)
    print(f"Pump Control Script - Pump ID: {pump_id}")
    print("=" * 60)
    print(f"Lifetime Total: {pump_state.get_lifetime_total()} iterations")
    print("=" * 60)

    if command == "prime":
        print("\nThis script will run the pump continuously to prime it.")
        print("Press Ctrl+C to stop.\n")
        if not no_confirm:
            input("Press Enter to start priming the pump...")
        print()  # Blank line before status bar
        runner = prime_pump_loop(
            steps_per_cycle=steps_per_cycle,
            sleep_milis=sleep_milis,
            microstep_mode=microstep_mode,
            cycle_sleep_secs=cycle_sleep_secs,
        )
        stop_message = "Pump priming stopped."
    else:
        print("\nThis script will run a long running pump test.")
        print("Press Enter to pause/resume. Press Ctrl+C to stop.\n")
        input("Press Enter to start the long running test...")
        print()  # Blank line before status bar
        listener = threading.Thread(target=_pause_listener, daemon=True)
        listener.start()
        runner = long_running_test_loop(
            total_target_iterations=total_target_iterations,
            steps_per_cycle=steps_per_cycle,
            sleep_milis=sleep_milis,
            microstep_mode=microstep_mode,
            cycle_sleep_secs=cycle_sleep_secs,
            siphon_check_interval=siphon_check_interval,
            siphon_check_duration=siphon_check_duration,
        )
        stop_message = "Long running test stopped."

    try:
        asyncio.run(runner)
    except KeyboardInterrupt:
        signal_handler(None, None)
    except Exception as e:
        logger.error(f"Unexpected error: {e}")
        sys.exit(1)
    finally:
        print(f"\n{stop_message}")
        if pump_state:
            print(f"Lifetime total: {pump_state.get_lifetime_total()} iterations")

if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="Pump priming and long running test tool with lifetime tracking.")
    subparsers = parser.add_subparsers(dest="command")

    # Prime command
    prime_parser = subparsers.add_parser("prime", help="Run the pump continuously to prime it.")
    prime_parser.add_argument("--pump-id", type=str, default="main",
                             help="Identifier for this pump (default: main)")
    prime_parser.add_argument("--steps-per-cycle", type=int, default=100)
    prime_parser.add_argument("--sleep-milis", type=int, default=1)
    prime_parser.add_argument("--microstep-mode", type=int, default=2)
    prime_parser.add_argument("--cycle-sleep-secs", type=float, default=0.1)
    prime_parser.add_argument("--no-confirm", action="store_true", default=False,
                             help="Skip the interactive confirmation prompt (for remote/automated use)")

    # Long running test command
    long_parser = subparsers.add_parser("long_running_test", help="Run a long running pump test.")
    long_parser.add_argument("--pump-id", type=str, default="main",
                            help="Identifier for this pump (default: main)")
    long_parser.add_argument("--total-target-iterations", type=int, required=True)
    long_parser.add_argument("--steps-per-cycle", type=int, default=100)
    long_parser.add_argument("--sleep-milis", type=int, default=1)
    long_parser.add_argument("--microstep-mode", type=int, default=2)
    long_parser.add_argument("--cycle-sleep-secs", type=float, default=0.1)
    long_parser.add_argument("--siphon-check-interval", type=int, default=1000,
                            help="Pause every N iterations for siphon check (default: 1000)")
    long_parser.add_argument("--siphon-check-duration", type=float, default=5.0,
                            help="Duration in seconds for each siphon check pause (default: 5.0)")

    # Stats command
    stats_parser = subparsers.add_parser("stats", help="Show lifetime statistics for a pump.")
    stats_parser.add_argument("--pump-id", type=str, default="main",
                             help="Identifier for this pump (default: main)")

    # Reset command
    reset_parser = subparsers.add_parser("reset", help="Reset lifetime statistics for a pump.")
    reset_parser.add_argument("--pump-id", type=str, default="main",
                             help="Identifier for this pump (default: main)")

    args = parser.parse_args()
    if not args.command:
        parser.print_help()
        sys.exit(0)
    
    main(
        command=args.command,
        pump_id=getattr(args, "pump_id", "main"),
        total_target_iterations=getattr(args, "total_target_iterations", None),
        steps_per_cycle=getattr(args, "steps_per_cycle", 100),
        sleep_milis=getattr(args, "sleep_milis", 1),
        microstep_mode=getattr(args, "microstep_mode", 2),
        cycle_sleep_secs=getattr(args, "cycle_sleep_secs", 0.1),
        siphon_check_interval=getattr(args, "siphon_check_interval", 1000),
        siphon_check_duration=getattr(args, "siphon_check_duration", 5.0),
        no_confirm=getattr(args, "no_confirm", False),
    )

