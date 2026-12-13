import time
from hal import led_bar
from hal.I2cScanner import I2cScanner
from hal import touch_bar
from hal import food_dispenser
from common.config import ConfigManager
from common.logging_config import GlobalLoggerConfig, get_logger
from common.constants import DEFAULT_LOG_PATH

# Initialize configuration and logging
# Look for config.ini in the parent directory (project root)
import os
config = ConfigManager()
logging_config = config.get_logging_config()
config = GlobalLoggerConfig()
config.configure(
    log_level=logging_config.get("log_level", "INFO"),
    log_file_path=logging_config.get("log_file_path", DEFAULT_LOG_PATH),
)

# Create logger for this module
logger = get_logger(__name__)

# Log the current configuration for debugging
logger.info(f"Hardware sanity script starting with log level: {logging_config.get('log_level', 'INFO')}")
logger.trace("TRACE logging is working! This message will only appear at TRACE level.")

def led_test():
    logger.info("Starting LED test")
    logger.trace("Beginning LED test loop with 10 iterations")
    for i in range(10):
        logger.debug("All on")
        for i in range(5):
            logger.trace(f"Turning on LED {i}")
            led_bar.led_on(i)
        time.sleep(1)
        logger.debug("All off")
        for i in range(4):
            logger.trace(f"Turning off LED {i}")
            led_bar.led_off(i)
        time.sleep(1)
    logger.info("LED test complete")

def touch_test():
    pass

def i2c_scan():
    scanner = I2cScanner()
    scanner.print_scan_results()

def run_five_choice_training_script():
    import asyncio
    from control_task_script_api.api import RealTaskScriptAPI
    from control_task_user_scripts.five_choice_default_user_scripts import _FiveChoiceInitialTouchTrainingScript

    api = RealTaskScriptAPI()
    script = _FiveChoiceInitialTouchTrainingScript(
        name="Five Choice Level 1 Training",
        allow_multiple_touches=True,
        touch_task_timeout=float('inf'),
        food_reward_amount=45,
        num_trials=10,
        inter_trial_interval=10,
    )
    script.initialize(api)
    def onBadTouch(key):
        print(f"Bad touch: {key}")
    touch_bar.set_callback(onBadTouch)
    touch_bar.set_sensitivity(40, None)

    asyncio.run(script.run_script())

def run_touchbar_proof_of_life():
    on = set()
    while True:
        key = touch_bar.wait_for_key(3)
        if key is None:
            print("Timeout")
            continue

        if key in on:
            print(f"Key: {key} OFF")
            led_bar.led_off(key)
            on.remove(key)
        else:
            print(f"Key: {key} ON")
            led_bar.led_on(key)
            on.add(key)
        time.sleep(0.1)

def dispense(steps, sleep_milis=50, microstep_mode=None):
    raise RuntimeError('AARONT: Does this run?')
    import asyncio
    asyncio.run(food_dispenser.dispense(steps, sleep_milis, microstep_mode))

def beam_break_test():
    import asyncio
    print("Beam break test")
    ret = asyncio.run(food_dispenser.beam_broken(5))
    print(f"Beam break test result: {ret}")
    food_dispenser._food_event.clear()

if __name__ == "__main__":
    run_five_choice_training_script()
