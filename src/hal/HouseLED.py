import RPi.GPIO as GPIO

from hal.constants import Pin
from hal.Device import Device

class HouseLED(Device):
    def __init__(self):
        GPIO.setup(Pin.STAGE, GPIO.OUT)

    def cleanup(self):
        self.off()
        GPIO.cleanup(Pin.STAGE)

    def on(self):
        GPIO.output(Pin.STAGE, GPIO.HIGH)
    
    def off(self):
        GPIO.output(Pin.STAGE, GPIO.LOW)