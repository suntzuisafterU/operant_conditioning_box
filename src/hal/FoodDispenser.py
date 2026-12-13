import asyncio
from logging import getLogger
import threading
import time
import RPi.GPIO as GPIO
from hal.Device import Device, EmitterMixin
from hal.constants import Pin, TIMEOUT, MicrostepMode


from common.logging_config import get_logger
logger = get_logger(__name__)


class FoodDispenser(Device, EmitterMixin):
    DISPENSE_STEPS = 50
    DETECT_SLEEP_TIME = 0.1
    _IR_POLL_INTERVAL = 0.01   # 10ms polling for beam break
    _IR_DEBOUNCE_TIME = 0.1    # 100ms debounce after a falling edge

    def __init__(self):
        logger.trace("Initializing FoodDispenser: setting up GPIO pins and microstepping.")
        GPIO.setup([Pin.DIR, Pin.STEP], GPIO.OUT)
        GPIO.setup(Pin.IR_OUT, GPIO.IN, pull_up_down=GPIO.PUD_UP)
        GPIO.setup([Pin.STP_RST, Pin.STP_SLP, Pin.STP_EN, Pin.FOOD_LED], GPIO.OUT)
        GPIO.output(Pin.STP_RST, GPIO.HIGH)
        GPIO.output(Pin.STP_SLP, GPIO.HIGH)
        GPIO.output(Pin.STP_EN, GPIO.HIGH)
        
        GPIO.setup([Pin.MS1, Pin.MS2, Pin.MS3], GPIO.OUT)
        self._microstep_mode = MicrostepMode.FULL_STEP
        self._configure_microstepping(self._microstep_mode)
        
        self._food_event = threading.Event()
        self._stop_event = threading.Event()

        # Poll IR_OUT for falling edges instead of using GPIO.add_event_detect,
        # which relies on the legacy sysfs interface that is broken on kernels
        # 6.12+ (GPIO base remapped from 0 to 512).
        self._ir_thread = threading.Thread(target=self._poll_ir_beam, daemon=True)
        self._ir_thread.start()
        logger.trace("FoodDispenser initialized, IR beam polling thread started.")

    def _configure_microstepping(self, mode):
        """Configure microstepping mode for A4988 driver"""
        logger.trace(f"Configuring microstepping mode: {mode}")
        if mode == MicrostepMode.FULL_STEP:
            GPIO.output(Pin.MS1, GPIO.LOW)
            GPIO.output(Pin.MS2, GPIO.LOW)
            GPIO.output(Pin.MS3, GPIO.LOW)
        elif mode == MicrostepMode.HALF_STEP:
            GPIO.output(Pin.MS1, GPIO.HIGH)
            GPIO.output(Pin.MS2, GPIO.LOW)
            GPIO.output(Pin.MS3, GPIO.LOW)
        elif mode == MicrostepMode.QUARTER_STEP:
            GPIO.output(Pin.MS1, GPIO.LOW)
            GPIO.output(Pin.MS2, GPIO.HIGH)
            GPIO.output(Pin.MS3, GPIO.LOW)
        elif mode == MicrostepMode.EIGHTH_STEP:
            GPIO.output(Pin.MS1, GPIO.HIGH)
            GPIO.output(Pin.MS2, GPIO.HIGH)
            GPIO.output(Pin.MS3, GPIO.LOW)
        elif mode == MicrostepMode.SIXTEENTH_STEP:
            GPIO.output(Pin.MS1, GPIO.HIGH)
            GPIO.output(Pin.MS2, GPIO.HIGH)
            GPIO.output(Pin.MS3, GPIO.HIGH)
        self._microstep_mode = mode
        logger.trace(f"Microstepping mode set to {mode}")

    def set_microstep_mode(self, mode):
        """Set the microstepping mode (0=Full, 1=Half, 2=Quarter, 3=Eighth, 4=Sixteenth)"""
        if 0 <= mode <= 4:
            self._configure_microstepping(mode)
        else:
            raise ValueError("Microstep mode must be 0-4")

    def get_microstep_mode(self):
        """Get current microstepping mode"""
        logger.trace(f"Getting current microstepping mode: {self._microstep_mode}")
        return self._microstep_mode

    def _get_microstep_multiplier(self):
        """Get the multiplier for steps based on current microstepping mode"""
        multipliers = {
            MicrostepMode.FULL_STEP: 1,
            MicrostepMode.HALF_STEP: 2,
            MicrostepMode.QUARTER_STEP: 4,
            MicrostepMode.EIGHTH_STEP: 8,
            MicrostepMode.SIXTEENTH_STEP: 16
        }
        multiplier = multipliers[self._microstep_mode]
        logger.trace(f"Microstep multiplier for mode {self._microstep_mode}: {multiplier}")
        return multiplier

    async def dispense(self, num_steps, sleep_milis=50, microstep_mode=None):
        """
        No lock is aquired for this hardware because there is only ever one routine that will call this.
        It is async so that the single instance running the hardware can monitor the touch bar for spurious
        touches.
        """
        logger.trace(f"Starting dispense: num_steps={num_steps}, sleep_milis={sleep_milis}, microstep_mode={microstep_mode}")
        # TODO: is amount number of steps? Is it uL or something we can turn into steps accurately?
        self._food_event.clear()
        
        try:
            GPIO.output(Pin.FOOD_LED, GPIO.HIGH)
            GPIO.output(Pin.STP_EN, GPIO.LOW)
            logger.trace("Stepper motor enabled (STP_EN LOW).")
            # Set microstepping mode if specified
            if microstep_mode is not None:
                self.set_microstep_mode(microstep_mode)
            
            # Apply microstepping multiplier
            multiplier = self._get_microstep_multiplier()
            adjusted_steps = int(num_steps * multiplier)
            logger.trace(f"Adjusted steps for dispense: {adjusted_steps} (multiplier: {multiplier})")
        
            if adjusted_steps < 0:
                adjusted_steps = abs(adjusted_steps)
                GPIO.output(Pin.DIR, GPIO.HIGH)
                logger.trace("Dispense direction: REVERSE (DIR HIGH)")
            else:
                GPIO.output(Pin.DIR, GPIO.LOW)
                logger.trace("Dispense direction: FORWARD (DIR LOW)")

            for _ in range(adjusted_steps):
                GPIO.output(Pin.STEP, GPIO.HIGH)
                await asyncio.sleep(sleep_milis/1000.0)
                GPIO.output(Pin.STEP, GPIO.LOW)
                await asyncio.sleep(sleep_milis/1000.0)
        finally:
            GPIO.output(Pin.STP_EN, GPIO.HIGH)
            GPIO.output(Pin.FOOD_LED, GPIO.LOW)

    
    async def beam_broken(self, timeout):
        self._food_event.clear()
        start = time.time()
        while (time.time() - start) < timeout:
            if self._food_event.is_set():
                return True
            await asyncio.sleep(self.DETECT_SLEEP_TIME)
        return TIMEOUT
    
    def _poll_ir_beam(self):
        """Poll IR_OUT for falling edges (HIGH -> LOW transitions)."""
        last_state = GPIO.input(Pin.IR_OUT)
        while not self._stop_event.is_set():
            current_state = GPIO.input(Pin.IR_OUT)
            if last_state == GPIO.HIGH and current_state == GPIO.LOW:
                logger.trace("IR beam break detected (polling)")
                self._food_event.set()
                time.sleep(self._IR_DEBOUNCE_TIME)
            last_state = current_state
            time.sleep(self._IR_POLL_INTERVAL)

    def cleanup(self):
        self._stop_event.set()
        self._ir_thread.join(timeout=2)
    
    def set_queue(self, queue):
        pass