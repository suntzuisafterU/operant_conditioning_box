import asyncio
from signal import default_int_handler
from typing import DefaultDict, Dict
from collections import defaultdict

from control_task_user_scripts.test.mocks import my_RPi
# from src.control_task_user_scripts.test.test_five_choice_scripts import TouchLightGivenEvent
from control_task_user_scripts.test.test_fixtures import TouchLightGivenEvent


mouse_q = None

def initialize_asyncio_queues(mouse_q_arg):
    global mouse_q
    mouse_q = mouse_q_arg

# Mock out the smbus library

class SMBus(object):
    def __init__(self, bus_num) -> None:
        self.bus_name = bus_num
        self.storage : DefaultDict[DefaultDict[int]] = defaultdict(lambda: defaultdict(lambda: 0x7777))

    def write_byte_data(self, addr, reg, value):
        """ 
        addr is device 'address', 7bit. reg is the register 'address' on that device. ? bits. 
        Modelled as dicts so doesn't matter.
        """
        from hal import LEDBar
        if addr == LEDBar.TLC59116_ADDR and value == LEDBar.LEDOUT_ON:
            # This is turning on a LED:
            led = reg - LEDBar.BASE_PWM_REGISTER  # physical led
            for i, pin_num in LEDBar.LED_MAP.items():
                if pin_num == led:
                    break
            else:
                raise RuntimeError(f"Didn't find valid LED value for pin {led}")
            event = TouchLightGivenEvent(i)
            loop = asyncio.get_event_loop()
            loop.run_until_complete(mouse_q.put(event))



        self.storage[addr][reg] = value

    def read_byte_data(self, addr, reg):
        """ See write_byte_data """
        from hal.constants import Pin
        from hal.TouchBar import TouchBar
        if (addr, reg) == (TouchBar.AT42QT1070_ADDR, TouchBar.AT42QT1070_KEY_STATUS):
            my_RPi.GPIO.PINS[Pin.CHANGE] == my_RPi.GPIO.HIGH

        value = self.storage[addr][reg]
        return value

    def close(self):
        # TODO: Could del ourselves to model this but that seems risky.
        return

    # TODO: Nick is finishing a wrapper or something.

