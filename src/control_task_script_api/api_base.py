from abc import ABC, abstractmethod
from common.logging_config import get_logger, get_event_logger
from typing import Optional

# TODO: Why does this have to be in it's own module? Are there some import problems otherwise?

class TaskScriptAPI(ABC):
    """
    Abstract base class defining the interface for task script APIs.
    
    Both real hardware implementations and fake test implementations
    should inherit from this class to ensure they provide the same interface.
    
    The loggers are initialized in this base class so that all implementations
    (real and fake) use the exact same logger instances.
    """

    def __init__(self):
        """
        Initialize the logging system.
        
        Subclasses must call super().__init__() to initialize the loggers.
        """
        self.logger = get_logger(self.__class__.__name__)
        self.event_logger = get_event_logger()

    def log_event_message(self, message: str) -> None:
        """ 
        Log event messages to the event logger and debug logger.

        Event messages should be tied directly to hardware events.
        The GUI will parse out and interpret the events.
        """
        self.event_logger.info(message)

    def debug_log(self, message: str) -> None:
        """Log debug level messages."""
        self.logger.debug(message)
    
    def trace_log(self, message: str) -> None:
        """Log trace level messages for detailed debugging."""
        self.logger.trace(message)

    def log_error_message(self, message: str) -> None:
        """Log error messages."""
        self.logger.error(message)

    @abstractmethod
    async def give_food(self, amount: float, timeout_duration: float) -> bool:
        """
        Dispense food and wait for the animal to retrieve it.
        
        This is a synchronous operation that:
        1. Dispenses the specified amount of food
        2. Monitors the IR beam to detect when food is retrieved
        3. Logs the event with timing information
        
        Args:
            amount: Amount of food to dispense (units depend on hardware)
            timeout_duration: Maximum time to wait for food retrieval (seconds)
            
        Returns:
            True if food was successfully retrieved, False if timeout occurred
        """
        pass

    @abstractmethod
    async def send_touch_task(
        self, 
        index: int, 
        allow_multiple_touches: bool, 
        timeout_duration: float
    ) -> Optional[int]:
        """
        Present a touch task to the animal and wait for response.
        
        This method:
        1. Illuminates the LED at the specified index
        2. Waits for the animal to touch a pad
        3. Returns which pad was touched (or None on timeout)
        4. Turns off the LED when done
        
        Args:
            index: Which touch pad/LED to illuminate (0-4 for five-choice)
            allow_multiple_touches: If True, accept multiple touches before timeout
            timeout_duration: Maximum time to wait for response (seconds)
            
        Returns:
            The index of the touched pad, or None if timeout occurred
        """
        pass

    @abstractmethod
    async def house_light_switch(
        self, 
        on: bool = True, 
        duration: float = float('inf')
    ) -> bool:
        """
        Control the house light (punishment light).
        
        Args:
            on: True to turn light on, False to turn it off
            duration: How long to keep the light on (seconds). 
                     Use float('inf') to keep on indefinitely.
                     
        Returns:
            True if operation succeeded
        """
        pass