import unittest
from unittest.mock import patch
import pytest
import asyncio
from dataclasses import dataclass, field
from typing import Optional, Dict, Any
from collections.abc import Iterable
import os
import time
import functools
import random
import sys # required for the mocks to work.

import control_task_user_scripts.test.mocks.my_RPi as my_RPi
import control_task_user_scripts.test.mocks.my_smbus as my_smbus


# # How to run the tests by cli.
# eval "$(C:/Users/toddy/miniconda3/Scripts/conda.exe 'shell.bash' 'hook')"          
# conda activate RATS                       
# PYTHONPATH=src UPDATE_GOLDEN=1 pytest -s src/control_task_user_scripts/test/test_five_choice_scripts.py

def async_test(f):
    """
    Decorator to run async tests in unittest

    I tried @pytest.mark.asyncio but that failed, with returning the test function but not running it.

    Tried a few other things, nothing worked and this is very basic and does the trick
    """
    @functools.wraps(f) # `wraps` updates the metadata of the wrapper function to match the wrapped function.
    def wrapper(*args, **kwargs):
        return asyncio.run(f(*args, **kwargs))
    return wrapper

def build_delay_action(delay: float):
    async def delay_action():
        await asyncio.sleep(delay)
    return delay_action

# def build_touch_the_bar_action(i: int):
#     async def touch_the_bar_action():
#         # TODO: How can I get the right pins or whatever to touch in the GPIO library.
#         await 
#     return touch_the_bar_action



from control_task_user_scripts.test.test_fixtures import FoodGivenEvent, FoodTakenEvent, TouchLightGivenEvent, TouchLightTakenEvent

class FakeMouse:
    def __init__(self, response_delay, fake_mouse_q, fake_hardware_q):
        if not isinstance(response_delay, Iterable):
            self.response_min, self.response_max = response_delay, response_delay
        else:
            self.response_min, self.response_max = response_delay
        self.q = fake_mouse_q
        self.other_q = fake_hardware_q

    async def start_fake_mouse(self):
        while True:
            event = await self.q.get()
            await asyncio.sleep(random.uniform(self.response_min, self.response_max))
            if isinstance(event, FoodGivenEvent):
                await self.other_q.put(FoodTakenEvent())
            elif isinstance(event, TouchLightGivenEvent):
                if random.randint(0, 1) == 0:
                    index = event.index
                else:
                    index = random.choice(set(range(5)) - set(event.index))
                await self.other_q.put(TouchLightTakenEvent(index))


with patch.dict('sys.modules', {'RPi': my_RPi, 'smbus2': my_smbus}):
    from hal.constants import Pin
    from hal.TouchBar import TouchBar

    class FakeHardware:
        def __init__(self, hw_q, mouse_q, smbus):
            self.q = hw_q
            self.mouse_q = mouse_q
            self.smbus = smbus
        
        async def start_fake_hw(self):
            event = await self.q.get()
            if isinstance(event, TouchLightTakenEvent):
                my_RPi.GPIO.PINS[Pin.CHANGE] = my_RPi.GPIO.LOW
                sensor_number = TouchBar.SENSOR_MAP[event.index]
                self.smbus.storage[TouchBar.AT42QT1070_ADDR][TouchBar.AT42QT1070_KEY_STATUS] = 1 << sensor_number
            elif isinstance(event, FoodTakenEvent):
                # when food is taken, the IR beam input pin goes low
                self.gpio[Pin.IR_OUT] = my_RPi.GPIO.LOW
                await asyncio.sleep(1) # TODO: make test go fast
                # mouse noms then removes head, IR beam goes higher than a hippy in a helicopter
                self.gpio[Pin.IR_OUT] = my_RPi.GPIO.HIGH


class TestFiveChoiceTrainingScript(unittest.TestCase):
    @pytest.skip("Async aspect of these tests does not work properly. May abandon this testing method?")
    @async_test
    async def test_run_script(self):
        try:
            with patch.dict('sys.modules', {'RPi': my_RPi, 'smbus2': my_smbus}):
                from control_task_script_api.api import RealTaskScriptAPI
                from control_task_user_scripts.five_choice_default_user_scripts import FiveChoiceLevel1TrainingScript

                from control_task_user_scripts.test.mocks.my_RPi.GPIO import initialize_asyncio_queues as GPIO_initialize_asyncio_queues
                from control_task_user_scripts.test.mocks.my_smbus import initialize_asyncio_queues as my_smbus_initialize_asnycio_queues

                # Initialize shared state
                # TODO: Audit the hardware state and match to whatever we need.
                
                # Create API with test fixture
                api = RealTaskScriptAPI()
                
                # Start fake mouse in background. Use create_task so this is executed concurrently???
                fake_mouse_q = asyncio.Queue()
                fake_hardware_q = asyncio.Queue()
                fake_mouse = FakeMouse(0.3, fake_mouse_q, fake_hardware_q)
                GPIO_initialize_asyncio_queues(fake_mouse_q)
                my_smbus_initialize_asnycio_queues(fake_mouse_q)
                
                try:
                    # Run the script
                    FiveChoiceLevel1TrainingScript.initialize(api)
                    num_trials = FiveChoiceLevel1TrainingScript.num_trials

                    random.seed(1337)

                    await asyncio.gather(
                        fake_mouse.start_fake_mouse(),
                        FiveChoiceLevel1TrainingScript.run_script(
                            touch_pad_i_list=[random.randint(0, 4) for _ in range(num_trials)]
                        )
                    )
                    # await FiveChoiceLevel1TrainingScript.run_script()
                finally:
                    pass
                    # # Cleanup
                    # mouse_task.cancel() # TODO: Why was I doing this???
                    # try:
                    #     await mouse_task
                    # except asyncio.CancelledError:
                    #     pass

                # golden_path = os.path.join(os.path.dirname(__file__), "data", "test.log.golden")
                os.makedirs(os.path.dirname(__file__) + "/data", exist_ok=True)
                golden_path = os.path.dirname(__file__) + "/data/test.log.golden"
                with open("test.log", "r") as f:
                    log_content = f.read()
                print(f'log_content: {log_content}')
                update_golden = os.environ.get("UPDATE_GOLDEN", None)
                if update_golden is not None:
                    # Update the golden file
                    with open(golden_path, "w") as golden_file:
                        golden_file.write(log_content)
                    print(f"Updated golden file at {golden_path}")
                else:
                    # Compare to golden file
                    with open(golden_path, "r") as golden_file:
                        golden_content = golden_file.read()
                    print(f'golden_content: {golden_content}')
                    self.assertEqual(log_content, golden_content)
        finally:
            # Cleanup log files if env var not set
            CLEANUP_LOG_FILES = os.environ.get("CLEANUP_LOG_FILES", None)
            if CLEANUP_LOG_FILES is not None:
                os.remove("test.log")
                os.remove("events.log")


