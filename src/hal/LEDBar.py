from enum import IntEnum
import time
from typing import TYPE_CHECKING
from hal.Device import Device
from hal.ThreadSafeBus import ThreadSafeBus


class LEDBar(Device):
    # Constants matching the C++ implementation
    TLC59116_ADDR = 0x68
    TLC59116_MODE1 = 0x00
    TLC59116_MODE2 = 0x01
    TLC59116_LEDOUT0 = 0x14
    TLC59116_LEDOUT1 = 0x15
    TLC59116_LEDOUT2 = 0x16
    TLC59116_LEDOUT3 = 0x17
    BASE_PWM_REGISTER = 0x2

    USED_OUTPUT_DRIVERS = [
        TLC59116_LEDOUT0,
        TLC59116_LEDOUT1,
        TLC59116_LEDOUT2,
        TLC59116_LEDOUT3,
    ]

    LEDOUT_ON = 0x55
    LEDOUT_OFF = 0x00
    LEDOUT_PWM = 0xFF

    # physical leds left-right : pin numbers
    LED_MAP = {
        0: 4,
        1: 3,
        2: 2,
        3: 1,
        4: 0,
    }


    def __init__(self, bus: ThreadSafeBus):
        self.bus = bus
        """Initialize the LED driver."""
        print("Initializing LEDs")
        self._write_register(self.TLC59116_MODE1, 0x01)
        time.sleep(0.5)
        print("Turn driver on")
        self._write_register(self.TLC59116_MODE2, 0x00)
        
        # Turn on output drivers
        for driver in self.USED_OUTPUT_DRIVERS:
            self._write_register(driver, self.LEDOUT_PWM)
        print("LEDs ready")

    def _write_register(self, reg, value):
        """Write to a register on the TLC59116."""
        try:
            self.bus.write_byte_data(self.TLC59116_ADDR, reg, value)
        except IOError as e:
            print(f"Error writing to register: {e}")

    def led_on(self, led: int):
        """Turn on a specific LED."""
        self._write_register(self.BASE_PWM_REGISTER + self.LED_MAP[led], self.LEDOUT_ON)

    def led_off(self, led: int):
        """Turn off a specific LED."""
        self._write_register(self.BASE_PWM_REGISTER + self.LED_MAP[led], self.LEDOUT_OFF)
    
    def cleanup(self):
        """
        Turn off all drivers
        """
        for led in self.LED_MAP:
            self.led_off(led)
        for driver in self.USED_OUTPUT_DRIVERS:
            self._write_register(driver, self.LEDOUT_OFF)

