from dataclasses import dataclass
from typing import Optional, List, Union, Iterable
import asyncio
import time
import random

from common.constants import (
    GIVE_FOOD_LOG_MESSAGE,
    SEND_TOUCH_TASK_LOG_MESSAGE,
    HOUSE_LIGHT_SWITCH_LOG_MESSAGE,
)

from control_task_script_api.api_base import TaskScriptAPI


@dataclass
class FoodEvent:
    """Record of a food dispensing event."""
    timestamp: float
    amount: float
    timeout_duration: float
    success: bool
    latency: float


@dataclass
class TouchEvent:
    """Record of a touch task event."""
    timestamp: float
    requested_index: int
    allow_multiple_touches: bool
    timeout_duration: float
    actual_touch_index: Optional[int]
    latency: float


@dataclass
class HouseLightEvent:
    """Record of a house light event."""
    timestamp: float
    turned_on: bool
    duration: float


class FakeTaskScriptAPI(TaskScriptAPI):
    """
    Fake implementation of TaskScriptAPI for testing.
    
    This implementation:
    - Records all API calls for later verification
    - Simulates hardware delays
    - Allows configuring responses for different test scenarios
    - Does not require actual hardware
    - Uses the same message templates as RealTaskScriptAPI
    
    Example usage:
        fake_api = FakeTaskScriptAPI()
        
        # Configure response behavior
        fake_api.configure_touch_response(correct_probability=0.8, response_delay=0.5)
        fake_api.configure_food_response(success_probability=1.0, dispense_delay=1.0)
        
        # Use in script
        script = MyScript()
        script.initialize(fake_api)
        await script.run_script()
        
        # Verify behavior - check all events in chronological order
        assert len(fake_api.events) == 20  # All events
        assert len(fake_api.food_events) == 10  # Just food events
        assert len(fake_api.touch_events) == 10  # Just touch events
        
        # Check event sequence
        assert isinstance(fake_api.events[0], FoodEvent)  # First event was food
        assert isinstance(fake_api.events[1], TouchEvent)  # Then touch task
    """

    def __init__(
        self,
        touch_response_delay: Union[float, Iterable[float]] = 0.1,
        food_dispense_delay: Union[float, Iterable[float]] = 0.5,
        correct_touch_probability: float = 1.0,
        food_retrieval_probability: float = 1.0,
        random_seed: Optional[int] = None,
    ):
        """
        Initialize the fake API with configurable behavior.
        
        Args:
            touch_response_delay: Simulated delay for touch responses (seconds)
            food_dispense_delay: Simulated delay for food dispensing (seconds)
            correct_touch_probability: Probability (0-1) that animal touches correct pad
            food_retrieval_probability: Probability (0-1) that animal retrieves food
            random_seed: Random seed for reproducible test behavior
            verbose: If True, print all log messages to stdout
        """
        # Initialize loggers from base class (same loggers as RealTaskScriptAPI)
        super().__init__()
        
        # Configuration
        self.touch_response_delay = touch_response_delay
        self.food_dispense_delay = food_dispense_delay
        self.correct_touch_probability = correct_touch_probability
        self.food_retrieval_probability = food_retrieval_probability
        # Event recording (in-memory for test assertions)
        # Single unified list to track all events in chronological order
        self.events: List[Union[FoodEvent, TouchEvent, HouseLightEvent]] = []
        
        # State tracking
        self.house_light_is_on = False
        self.random_generator = random.Random(random_seed)

    async def give_food(self, amount: float, timeout_duration: float) -> bool:
        """
        Simulate food dispensing.
        
        Simulates the delay of dispensing and checks if food is retrieved
        based on configured probability. Uses the same message template as RealTaskScriptAPI.
        """
        start_time = time.time()
        
        # Simulate dispensing delay
        if isinstance(self.food_dispense_delay, Iterable):
            food_dispense_delay = self.food_dispense_delay.pop(0)
        else:
            food_dispense_delay = self.food_dispense_delay
        await asyncio.sleep(food_dispense_delay)
        
        # Determine success based on probability
        success = self.random_generator.random() < self.food_retrieval_probability
        
        # LIES: Use deterministic latency equal to the configured delay
        latency = food_dispense_delay
        
        # Record the event in unified chronological list
        event = FoodEvent(
            timestamp=start_time,
            amount=amount,
            timeout_duration=timeout_duration,
            success=success,
            latency=latency
        )
        self.events.append(event)
        
        # Log using the same template as RealTaskScriptAPI
        self.log_event_message(GIVE_FOOD_LOG_MESSAGE.format(
            latency=latency, 
            amount_food=amount, 
            type_of_food="wet"
        ))
        
        return success

    async def send_touch_task(
        self, 
        index: int, 
        allow_multiple_touches: bool, 
        timeout_duration: float
    ) -> Optional[int]:
        """
        Simulate presenting a touch task.
        
        Simulates the delay of the animal responding and determines
        which pad is touched based on configured probability.
        Uses the same message template as RealTaskScriptAPI.
        """
        start_time = time.time()
        
        # Simulate animal response delay
        if isinstance(self.touch_response_delay, Iterable):
            touch_response_delay = self.touch_response_delay.pop(0)
        else:
            touch_response_delay = self.touch_response_delay
        await asyncio.sleep(touch_response_delay)
        
        # Determine which pad is touched
        if self.random_generator.random() < self.correct_touch_probability:
            touched_index = index  # Correct response
        else:
            # Wrong response - pick a different random pad
            wrong_indices = [i for i in range(5) if i != index]
            touched_index = self.random_generator.choice(wrong_indices) if wrong_indices else None
        
        # LIES: Use deterministic latency equal to the configured delay
        latency = touch_response_delay
        
        # Record the event in unified chronological list
        event = TouchEvent(
            timestamp=start_time,
            requested_index=index,
            allow_multiple_touches=allow_multiple_touches,
            timeout_duration=timeout_duration,
            actual_touch_index=touched_index,
            latency=latency
        )
        self.events.append(event)
        
        # Log using the same template as RealTaskScriptAPI
        if touched_index is None:
            self.log_event_message(SEND_TOUCH_TASK_LOG_MESSAGE.format(
                touch_status="omission", 
                i=touched_index, 
                latency=timeout_duration,
                expected_index=index
            ))
        elif touched_index != index:
            self.log_event_message(SEND_TOUCH_TASK_LOG_MESSAGE.format(
                touch_status="incorrect", 
                i=touched_index, 
                latency=latency,
                expected_index=index
            ))
        else:
            self.log_event_message(SEND_TOUCH_TASK_LOG_MESSAGE.format(
                touch_status="correct", 
                i=touched_index, 
                latency=latency,
                expected_index=index
            ))
        
        return touched_index

    async def house_light_switch(
        self, 
        on: bool = True, 
        duration: float = float('inf')
    ) -> bool:
        """
        Simulate controlling the house light.
        
        Records state changes and simulates timed durations.
        Uses the same message template as RealTaskScriptAPI.
        """
        timestamp = time.time()
        
        # Record the event in unified chronological list
        event = HouseLightEvent(
            timestamp=timestamp,
            turned_on=on,
            duration=duration
        )
        self.events.append(event)
        
        if on:
            self.house_light_is_on = True
            # Use same template as RealTaskScriptAPI
            self.log_event_message(HOUSE_LIGHT_SWITCH_LOG_MESSAGE.format(light_status="on"))
            
            if duration != float('inf'):
                await asyncio.sleep(duration)
                self.house_light_is_on = False
                self.log_event_message(HOUSE_LIGHT_SWITCH_LOG_MESSAGE.format(light_status="off"))
                
                # Record the off event too in unified chronological list
                off_event = HouseLightEvent(
                    timestamp=time.time(),
                    turned_on=False,
                    duration=0
                )
                self.events.append(off_event)
        else:
            self.house_light_is_on = False
            self.log_event_message(HOUSE_LIGHT_SWITCH_LOG_MESSAGE.format(light_status="off"))
        
        return True

    # Helper methods for test assertions
    
    @property
    def food_events(self) -> List[FoodEvent]:
        """Get all food events in chronological order."""
        return [event for event in self.events if isinstance(event, FoodEvent)]
    
    @property
    def touch_events(self) -> List[TouchEvent]:
        """Get all touch events in chronological order."""
        return [event for event in self.events if isinstance(event, TouchEvent)]
    
    @property
    def house_light_events(self) -> List[HouseLightEvent]:
        """Get all house light events in chronological order."""
        return [event for event in self.events if isinstance(event, HouseLightEvent)]
    
    def get_correct_touch_count(self) -> int:
        """Count how many touches were correct."""
        return sum(
            1 for event in self.touch_events 
            if event.actual_touch_index == event.requested_index
        )
    
    def get_incorrect_touch_count(self) -> int:
        """Count how many touches were incorrect."""
        return sum(
            1 for event in self.touch_events 
            if event.actual_touch_index is not None 
            and event.actual_touch_index != event.requested_index
        )
    
    def get_successful_food_count(self) -> int:
        """Count how many food events were successful."""
        return sum(1 for event in self.food_events if event.success)
    
    def reset(self) -> None:
        """Clear all recorded events (useful for running multiple test scenarios)."""
        self.events.clear()
        self.logs.clear()
        self.house_light_is_on = False