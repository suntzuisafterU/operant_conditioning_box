


# Mock the RPi.GPIO module


## All the GPIO stuff that needs to be mocked.
# GPIO.setup(Pin.STAGE, GPIO.OUT)
# GPIO.cleanup(Pin.STAGE)
# GPIO.output(Pin.STAGE, GPIO.HIGH)
# GPIO.add_event_detect(Pin.IR_OUT, GPIO.FALLING, callback=self.beam_broken, bouncetime=100)
# if GPIO.input(Pin.CHANGE) == GPIO.LOW:
## OKAY: Need a module with some globals that get modified by this stuff?
##       

# GPIO.OUT
import asyncio
from collections import defaultdict
from typing import Any, List, Union

from control_task_user_scripts.test.test_fixtures import FoodGivenEvent


HIGH = 1111
LOW = 2222
# No reason for these numbers, like an enum, but numbers nobody would ever use so they are clear when they show up in debugging.
OUT = 3333
IN = 4444
# edge directions
FALLING = 78
RISING = 90
# pull up/down
PUD_OFF=9999
PUD_UP = 5555
PUD_DOWN = 6666

UNKNOWN = -1

# Dictionary to hold pin states.
PINS = dict()
EVENTS_TO_DETECT = dict()

## Doesn't matter
BCM = 7777
BOARD = 8888

mouse_q = None

def initialize_asyncio_queues(mouse_q_arg):
    global mouse_q
    mouse_q = mouse_q_arg

class Pin(object):
    def __init__(self, stage, direction, pull_up_down=PUD_OFF, initial=UNKNOWN) -> None:
        self.stage = stage
        assert direction in (IN, OUT), f'Unexpected {direction=}'
        self.direction = direction # direction of pin, IN or OUT
        self.pull_up_down = pull_up_down
        self.state = initial # Undetermined state


class EventDetect(object):
    def __init__(self, stage, edge_direction, callback, bouncetime):
        self.stage = stage
        self.edge_direction = edge_direction
        self.callback = callback
        self.bouncetime = bouncetime

    def __call__(self, timeout) -> Any:
        return self.callback(timeout)


def setup(stage: Union[int, List[int]], direction: int, pull_up_down=None):
    if isinstance(stage, int):
        stage = [stage]
    for s in stage:
        PINS[s] = Pin(s, direction)


def setmode(mode):
    """ 
    We will only use one of broadcom or board mode. For the purposes of mocking, it doesn't matter.

    We can ignore this.
    """
    pass


def cleanup(stage: Union[int, List[int]] = None):
    if stage is None:
        stage = []
    if isinstance(stage, int):
        stage = [stage]
    for s in stage:
        del PINS[s]


def output(stage: Union[int, List[int]], state):
    assert state == HIGH or state == LOW
    if isinstance(stage, int):
        stage = [stage]
    for s in stage:
        from hal.constants import Pin as hal_Pin
        if s == hal_Pin.FOOD_LED and state == HIGH:
            event = FoodGivenEvent()
            loop = asyncio.get_event_loop()
            loop.run_until_complete(mouse_q.put(event))



last_read_state = defaultdict(lambda: UNKNOWN)

def input(stage):
    """ 
    Judging by Nick's use of 'input', it just returns the current value of state. It just reads an input pin. 

    The input pins to the hardware will be set by the FakeMouse. To the mouse they are output pins.
    """
    pin = PINS[stage]
    assert pin.direction == IN

    new_state = pin.state
    old_state = last_read_state[stage]
    if old_state != UNKNOWN:
        assert old_state == HIGH or old_state == LOW, f'Unexpected {old_state=} ({HIGH=}; {LOW=})'
        assert new_state == HIGH or new_state == LOW, f'Unexpected {new_state=} ({HIGH=}; {LOW=})'
        if old_state != new_state:
            # An edge occurred. If this is the edge we are looking for, call the registered callback.
            edge_direction = FALLING if old_state == HIGH and new_state == LOW else RISING
            if (detect_callback := EVENTS_TO_DETECT.get(stage)):
                if edge_direction == detect_callback.edge_direction:
                    detect_callback(channel=stage)
        
    last_read_state[stage] = new_state
    return new_state


def add_event_detect(stage, edge_direction, callback, bouncetime):
    EVENTS_TO_DETECT[stage] = EventDetect(stage, edge_direction, callback, bouncetime)

