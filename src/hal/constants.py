from enum import IntEnum, unique

# Pin mappings in terms of RPI BCM - ie GPIO numbering
# DO NOT CHANGE THESE unless you're Nick making a hardware change
@unique
class Pin(IntEnum):
    # i2C - practically unused as these are tickled with SMBus - here as documentation
    SDA = 2  # BOARD 3 -> BCM 2
    SCL = 3  # BOARD 5 -> BCM 3

    # TouchBar
    CHANGE = 4  # BOARD 7 -> BCM 4

    # Food dispenser - A4988 stepper driver
    DIR = 9   # BOARD 21 -> BCM 9
    STEP = 11 # BOARD 23 -> BCM 11
    STP_EN = 26 # BOARD 37 -> BCM 26   # Active low
    STP_SLP = 7  # BOARD 27 -> BCM 7   # Active low
    STP_RST = 5  # BOARD 29 -> BCM 5   # Active low
    MS1 = 19 # BOARD 35 -> BCM 19
    MS2 = 13 # BOARD 33 -> BCM 13
    MS3 = 6  # BOARD 31 -> BCM 6
    IR_OUT = 27 # BOARD 13 -> BCM 27

    # HouseLED
    STAGE = 21 # BOARD 40 -> BCM 21

    # # Next HW rev:
    FOOD_LED = 24 # BOARD 18 -> BCM 24


@unique
class MicrostepMode(IntEnum):
    """Microstepping modes for A4988 stepper driver"""
    FULL_STEP = 0      # MS1=0, MS2=0, MS3=0
    HALF_STEP = 1      # MS1=1, MS2=0, MS3=0
    QUARTER_STEP = 2   # MS1=0, MS2=1, MS3=0
    EIGHTH_STEP = 3    # MS1=1, MS2=1, MS3=0
    SIXTEENTH_STEP = 4 # MS1=1, MS2=1, MS3=1


TIMEOUT = 'timeout'


HW_VERSION = 1 # Increment if you make a copper change


I2C_BUS = 1  # rpi default per chatgpt
