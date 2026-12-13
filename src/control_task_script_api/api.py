"""
Control Task Script API

This module contains all API implementations for controlling task scripts:
- TaskScriptAPI: Abstract base class defining the interface
- RealTaskScriptAPI: Real hardware implementation
- FakeTaskScriptAPI: Test implementation for use without hardware
"""

from abc import ABC, abstractmethod
from typing import Optional, List, Callable, Union
from dataclasses import dataclass
import asyncio
import time
import random

from common.logging_config import get_logger, get_event_logger

from control_task_script_api.api_base import TaskScriptAPI
from common.constants import (
    GIVE_FOOD_LOG_MESSAGE,
    SEND_TOUCH_TASK_LOG_MESSAGE,
    HOUSE_LIGHT_SWITCH_LOG_MESSAGE,
)

from hal import food_dispenser, house_led, led_bar, touch_bar

class RealTaskScriptAPI(TaskScriptAPI):
    """
    Real hardware implementation of the Task Script API.
    
    This implementation controls actual hardware peripherals (food dispenser,
    touch bar, LEDs, house light, etc.) via the HAL (Hardware Abstraction Layer).
    """

    def __init__(self):
        # Initialize loggers from base class
        super().__init__()
        
        # Import HAL components here to avoid import at module level
        # (allows tests to import this module without hardware dependencies)

    async def give_food(self, amount: float, timeout_duration: float) -> bool:
        """
        Communicate with the feeder.
        
        Args:
            amount: Number of turns/drops (units depend on hardware)
            timeout_duration: Maximum time to wait for food retrieval
            
        Returns:
            True if food was successfully retrieved
        """
        # Run both tasks concurrently using asyncio.gather() - this is cleaner than
        # manually creating and awaiting tasks. We want to run these concurrently because
        # we need to check for beam breaks while the food is being dispensed.
        start_time = time.time()
        beam_broken_result, _ = await asyncio.gather(
            food_dispenser.beam_broken(timeout_duration),
            food_dispenser.dispense(amount, 1, 2)
        )
        latency = time.time() - start_time
        self.log_event_message(GIVE_FOOD_LOG_MESSAGE.format(
            latency=latency, 
            amount_food=amount, 
            type_of_food="wet"
        ))
        return beam_broken_result

    async def send_touch_task(
        self, 
        index: int, 
        allow_multiple_touches: bool, 
        timeout_duration: float
    ) -> Optional[int]:
        """
        Send a touch task to the animal.
        
        Args:
            index: Which touch pad/LED to illuminate
            allow_multiple_touches: Whether to accept multiple touches
            timeout_duration: Maximum time to wait for response
            
        Returns:
            The index of the touched pad, or None on timeout
        """
        try:
            # Turn on LED for the specified index
            led_bar.led_on(index)
            start_time = time.time()
            
            # Wait for touch response
            result = await asyncio.to_thread(
                touch_bar.wait_for_key, 
                expected_key=index,
                allow_multiple_touches=allow_multiple_touches, 
                timeout=timeout_duration
            )
            
            latency = time.time() - start_time
            
            # Log appropriate message based on result
            if result is None:
                self.log_event_message(SEND_TOUCH_TASK_LOG_MESSAGE.format(
                    touch_status="omission", 
                    i=result, 
                    latency=timeout_duration,
                    expected_index=index
                ))
            elif result != index:
                self.log_event_message(SEND_TOUCH_TASK_LOG_MESSAGE.format(
                    touch_status="incorrect", 
                    i=result, 
                    latency=latency,
                    expected_index=index
                ))
            else:
                self.log_event_message(SEND_TOUCH_TASK_LOG_MESSAGE.format(
                    touch_status="correct", 
                    i=result, 
                    latency=latency,
                    expected_index=index
                ))
            
            return result
        finally:
            # Always turn off LED when done
            led_bar.led_off(index)

    async def house_light_switch(
        self, 
        on: bool = True, 
        duration: float = float('inf')
    ) -> bool:
        """
        Turn on/off the house light for a specified duration.
        
        If duration is infinite, the light will stay on until the next call to this function.
        Thus we can support "default on" and "default off" behavior.
        
        Args:
            on: True to turn light on, False to turn it off
            duration: How long to keep the light on (seconds)
            
        Returns:
            True if operation succeeded
        """
        if on:
            house_led.on()
            self.log_event_message(HOUSE_LIGHT_SWITCH_LOG_MESSAGE.format(light_status="on"))
            
            if duration != float('inf'):
                await asyncio.sleep(duration)
                house_led.off()
                self.log_event_message(HOUSE_LIGHT_SWITCH_LOG_MESSAGE.format(light_status="off"))
        else:
            house_led.off()
            self.log_event_message(HOUSE_LIGHT_SWITCH_LOG_MESSAGE.format(light_status="off"))
        
        return True

    async def start_touch_bad_touch_listener(self, callback: Callable[[], None]):
        """TODO: Do we need this? Where else might the thread be started?"""
        pass

