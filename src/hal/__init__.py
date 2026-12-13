import atexit
import RPi.GPIO as GPIO
import time

from .ThreadSafeBus import ThreadSafeBus
from .LEDBar import LEDBar
from .constants import I2C_BUS, Pin
from .HouseLED import HouseLED
from .TouchBar import TouchBar
from .FoodDispenser import FoodDispenser


# Init resources + devices
_bus = ThreadSafeBus(I2C_BUS)
# Setup GPIO to use RPI BCM numbers (vs BOARD)
GPIO.setmode(GPIO.BCM)

# > 100ms pause in case QTouch chip start up pulls CHANGE low
time.sleep(0.5)


# Devices
led_bar = LEDBar(_bus)
touch_bar = TouchBar(_bus)
house_led = HouseLED()
food_dispenser = FoodDispenser()



def set_queue(queue):
    # I think these are the only two componenets that emit events:
    touch_bar.set_queue(queue)
    food_dispenser.set_queue(queue)

def cleanup():
    house_led.cleanup()
    food_dispenser.cleanup()
    touch_bar.cleanup()
    led_bar.cleanup()
    _bus.close()
    GPIO.cleanup()

atexit.register(cleanup)