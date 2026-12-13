"""
Five Choice Task Documentation:

The five choice task is used to evaluate a rodent's attention span.
The rodent is presented with 5 touch pads, each with an associated LED.
When an LED is illuminated, the rodent is expected to touch the associated pad.
If the rodent touches the correct pad before the timeout, the light is extinguished and the rodent is rewarded with food.
If the rodent either fails to touch the correct pad, or touches an incorrect pad, the result depends on the trial type.
For a training trial, there is no punishment.
For a test trial, the LED is extinguished, the house light is turned on, and the rodent is not rewarded.
The house light is used to punish the rodent.


TODO: Should we reference any external documentation or papers?
        Should this live in the README, or in this file?
"""

# The above docstring is picked up as __doc__, and will be displayed in the GUI.

from abc import ABC, abstractmethod
import asyncio
import random
import time

from control_task_script_api.api_base import TaskScriptAPI
from common.logging_config import get_logger
from common.constants import SCRIPT_PARAMETERS_LOG_MESSAGE, SESSION_START_LOG_MESSAGE

# Initialize logger for this module
logger = get_logger(__name__)



class FiveChoiceUserScript(ABC):

    def __init__(
            self,
            name: str,
            allow_multiple_touches: bool,
            touch_task_timeout: float,
            food_reward_amount: float,
            num_trials: int,
            inter_trial_interval: float,
            mouse_id: str = "unknown",
        ):
        """
        Factory method to create a script with basic parameters.
        The API will be set later during runtime.
        """
        self.name = name
        self.allow_multiple_touches = bool(allow_multiple_touches)
        self.touch_task_timeout = float(touch_task_timeout)
        self.food_reward_amount = float(food_reward_amount)
        self.num_trials = int(num_trials)
        self.inter_trial_interval = float(inter_trial_interval)
        self.mouse_id = str(mouse_id)
        self._api = None

    @property
    def api(self) -> TaskScriptAPI:
        if self._api is None:
            raise ValueError("API not set")
        return self._api

    def initialize(self, api: TaskScriptAPI):
        """
        Second phase of initialization that hooks up the API.
        This should be called at runtime.
        """
        self._api = api

    @abstractmethod
    async def run_script(self):
        """
        Has to be async because it runs concurrently with the downstream hardware.
        """
        pass


class _FiveChoiceInitialTouchTrainingScript(FiveChoiceUserScript):
    async def run_script(self, touch_pad_i_list=None):
        self.api.log_event_message(f"{self.name} started")
        self.api.log_event_message(SESSION_START_LOG_MESSAGE.format(mouse_id=self.mouse_id))
        self.api.log_event_message(SCRIPT_PARAMETERS_LOG_MESSAGE.format(
            allow_multiple_touches=self.allow_multiple_touches,
            touch_task_timeout=self.touch_task_timeout,
            food_reward_amount=self.food_reward_amount,
            num_trials=self.num_trials,
            inter_trial_interval=self.inter_trial_interval
        ))

        if touch_pad_i_list:
            self.api.trace_log(f"Custom touch pad list provided: {touch_pad_i_list}")
            if not len(touch_pad_i_list) == self.num_trials:
                err_msg = f'touch_pad_i_list provided but length does not match self.num_trials: {len(touch_pad_i_list)=} {self.num_trials=}'
                self.api.log_error_message(err_msg)
                raise RuntimeError(err_msg)
            if any(x < 0 or x > 4 for x in touch_pad_i_list):
                err_msg = f'touch_pad_i_list has invalid values. All values should be integers [0, 4]. {touch_pad_i_list=}'
                self.api.log_error_message(err_msg)
                raise RuntimeError(err_msg)
        else:
            self.api.trace_log("No custom touch pad list provided, will use random selection")

        # Send the initial food reward so the rodent knows where the food dispenser is.
        # Synchornous call, this starts the first trial.
        self.api.trace_log("Giving initial food reward to establish food dispenser location")
        await self.api.give_food(self.food_reward_amount, self.touch_task_timeout)
        self.api.trace_log("Initial food reward completed, starting trial loop")

        for trial_i in range(1, self.num_trials + 1):
            self.api.log_event_message(f"Started trial {trial_i} of {self.num_trials}")
            touch_pad_i = touch_pad_i_list.pop(0) if touch_pad_i_list else random.randint(0, 4)
            self.api.trace_log(f"Trial {trial_i}: Selected touch pad {touch_pad_i}")
            
            self.api.trace_log(f"Trial {trial_i}: Sending touch task to pad {touch_pad_i}")
            touch_result = await self.api.send_touch_task(
                touch_pad_i, self.allow_multiple_touches, self.touch_task_timeout)
            self.api.trace_log(f"Trial {trial_i}: Touch task completed, result={touch_result}")

            if touch_result == touch_pad_i:
                self.api.trace_log(f"Trial {trial_i}: Correct touch detected, giving food reward")
                # Giving foor can fail if the rodent doesn't retrieve the food reward.
                await self.api.give_food(self.food_reward_amount, self.touch_task_timeout)
                self.api.trace_log(f"Trial {trial_i}: Food reward completed")
            else:
                self.api.trace_log(f"Trial {trial_i}: Incorrect or no touch (expected {touch_pad_i}, got {touch_result}), no punishment in training mode")
            
            # This is a training trial, so there is no punishment.
            self.api.trace_log(f"Trial {trial_i}: Starting inter-trial interval of {self.inter_trial_interval} seconds")
            start_time = time.time()
            await asyncio.sleep(self.inter_trial_interval)
            end_time = time.time()
            actual_wait = end_time - start_time
            self.api.debug_log(f'inter trial interval {self.inter_trial_interval:.02f} (actual wait {actual_wait:.02f})')
            self.api.trace_log(f"Trial {trial_i}: Inter-trial interval completed")

        self.api.trace_log("All trials completed, script finishing")
        self.api.log_event_message(f"{self.name} finished")

class _FiveChoiceStandardTouchTrainingScript(FiveChoiceUserScript):
    async def run_script(self):
        raise NotImplementedError("Implement after training script is working. Change is the light can go out now. You only get juice if you touch the correct pad in time.")

class _FiveChoiceTestScript(FiveChoiceUserScript):
    async def run_script(self):
        raise NotImplementedError("Implement after training script is working. Only change is house light is on for test trials.")


## TODO: All these settings have to be configurable somehow. Design a UI.
# Training levels.
FiveChoiceLevel1TrainingScript = _FiveChoiceInitialTouchTrainingScript(
    name="Five Choice Level 1 Training",
    allow_multiple_touches=True,
    # touch_task_timeout=float('inf'),
    touch_task_timeout=10,
    food_reward_amount=45,
    num_trials=30,
    inter_trial_interval=2,
    mouse_id='ToDoRouteMouseIdsHere', # TODO: AARONT: The mouse ids have to be added by the user, and tracked.
)

FiveChoiceLevel2TrainingScript = _FiveChoiceStandardTouchTrainingScript(
    name="Five Choice Level 2 Training",
    allow_multiple_touches=True,
    touch_task_timeout=5,
    food_reward_amount=45,
    num_trials=30,
    inter_trial_interval=3,
    mouse_id='ToDoRouteMouseIdsHere',
)

# Testing levels.
FiveChoiceLevel1TestScript = _FiveChoiceTestScript(
    name="Five Choice Level 1 Test",
    allow_multiple_touches=False,
    touch_task_timeout=3,
    food_reward_amount=45,
    num_trials=30,
    inter_trial_interval=5,
    mouse_id='ToDoRouteMouseIdsHere',
)
