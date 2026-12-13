import RPi.GPIO as GPIO
import threading
import time

from hal.ThreadSafeBus import ThreadSafeBus
from hal.constants import Pin
from hal.Device import Device, EmitterMixin

class TouchBar(Device, EmitterMixin):
    """
    ATMEL AT42QT1070 - using first 5 pads
    
    This class provides touch sensor functionality with configurable sensitivity.
    Each of the 5 touch sensors can have its sensitivity adjusted individually
    or all sensors can be adjusted together.
    
    Sensitivity Control:
    - Use set_sensitivity(level, key_index) to adjust sensitivity
    - Level range: 1-255 (higher values = less sensitive)
    - Recommended ranges:
      * 1-50: High sensitivity (very responsive)
      * 50-150: Medium sensitivity (default)
      * 150-255: Low sensitivity (requires firmer touch)

    Hardware note:
    Reading KEY_STATUS clears CHANGE pin. It seems required to do an uncondtional read after bringing chip up to clear the pin state when we're about to actually
    start using device or we could already be stuck with pin high
    """
    AT42QT1070_ADDR = 0x1B
    AT42QT1070_KEY_STATUS = 0x03
    
    # Individual key threshold registers (0x1A-0x1E for keys 1-5)
    AT42QT1070_KEY1_THRESHOLD = 0x20
    AT42QT1070_KEY2_THRESHOLD = 0x21
    AT42QT1070_KEY3_THRESHOLD = 0x22
    AT42QT1070_KEY4_THRESHOLD = 0x23
    AT42QT1070_KEY5_THRESHOLD = 0x24
    
    # Threshold register mapping (AT42QT1070 sensor number -> register)
    THRESHOLD_REGISTER_MAP = {
        0: AT42QT1070_KEY1_THRESHOLD,  # AT42QT1070 sensor 0 -> KEY1_THRESHOLD
        1: AT42QT1070_KEY2_THRESHOLD,  # AT42QT1070 sensor 1 -> KEY2_THRESHOLD  
        2: AT42QT1070_KEY5_THRESHOLD,  # AT42QT1070 sensor 2 -> KEY5_THRESHOLD
        3: AT42QT1070_KEY4_THRESHOLD,  # AT42QT1070 sensor 3 -> KEY4_THRESHOLD
        4: AT42QT1070_KEY3_THRESHOLD,  # AT42QT1070 sensor 4 -> KEY3_THRESHOLD
    }

    # Map physical touch sensors on device to their actual AT42QT1070 sensor number, from left to right
    SENSOR_MAP = {
        0: 1,
        1: 0,
        2: 4,
        3: 3,
        4: 2,
    }

    def __init__(self, bus: ThreadSafeBus):
        self.bus = bus
        GPIO.setup(Pin.CHANGE, GPIO.IN)
        self._debug_dump_registers()
        self._cond = threading.Condition()
        self._last_key = None
        self._stop_event = threading.Event()
        # Start the worker thread
        self._read_keys()  # clear CHANGE pin just in case
        self._worker_thread = threading.Thread(target=self._poll_worker)
        self._worker_thread.start()

        # Callback 
        # TODO: should take expected_key (None if not active task), actual_key - then can do different things in callback
        self._callback = None
        self._is_touch_task_active = False
    
    def set_callback(self, callback):
        self._callback = callback

    def set_sensitivity(self, sensitivity_level: int, key_index: int = None):
        """
        Set touch sensitivity for the AT42QT1070 chip.
        
        Args:
            sensitivity_level (int): Sensitivity level (1-255, higher = less sensitive)
                Recommended range: 1-50 for high sensitivity, 50-150 for medium, 150-255 for low
            key_index (int, optional): Specific key to adjust (0-4). If None, adjusts all keys.
        
        Raises:
            ValueError: If sensitivity_level or key_index is out of valid range
            RuntimeError: If I2C communication fails
        """
        # Validate sensitivity level
        if not 1 <= sensitivity_level <= 255:
            raise ValueError(f"Sensitivity level must be between 1 and 255, got {sensitivity_level}")
        
        # Validate key index if provided
        if key_index is not None and not 0 <= key_index <= 4:
            raise ValueError(f"Key index must be between 0 and 4, got {key_index}")
        
        try:
            if key_index is not None:
                # Set sensitivity for specific key
                self._set_key_sensitivity(key_index, sensitivity_level)
                print(f"Set sensitivity for key {key_index} to {sensitivity_level}")
            else:
                # Set sensitivity for all keys
                for touch_sensor in range(5):
                    self._set_key_sensitivity(touch_sensor, sensitivity_level)
                print(f"Set sensitivity for all keys to {sensitivity_level}")
        except Exception as e:
            raise RuntimeError(f"Failed to set sensitivity: {e}")
    
    def _set_key_sensitivity(self, key_index: int, threshold_value: int):
        """
        Set sensitivity for a specific key by writing to its threshold register.
        
        Args:
            key_index (int): Physical key index (0-4)
            threshold_value (int): Threshold value (1-255)
        """
        # Get the AT42QT1070 sensor number for this physical key
        at42qt_sensor_num = self.SENSOR_MAP[key_index]
        
        # Get the threshold register for this AT42QT1070 sensor
        threshold_reg = self.THRESHOLD_REGISTER_MAP[at42qt_sensor_num]
        
        # Write the threshold value to the register
        self.bus.write_byte_data(self.AT42QT1070_ADDR, threshold_reg, threshold_value)
    
    def get_sensitivity(self, key_index: int = None):
        """
        Get current sensitivity threshold for the AT42QT1070 chip.
        
        Args:
            key_index (int, optional): Specific key to read (0-4). If None, reads all keys.
        
        Returns:
            int or dict: Single threshold value or dict of {key_index: threshold_value}
        """
        if key_index is not None:
            if not 0 <= key_index <= 4:
                raise ValueError(f"Key index must be between 0 and 4, got {key_index}")
            return self._get_key_sensitivity(key_index)
        else:
            # Return all key sensitivities
            sensitivities = {}
            for touch_sensor in range(5):
                sensitivities[touch_sensor] = self._get_key_sensitivity(touch_sensor)
            return sensitivities
    
    def _get_key_sensitivity(self, key_index: int):
        """
        Get sensitivity threshold for a specific key.
        
        Args:
            key_index (int): Physical key index (0-4)
        
        Returns:
            int: Current threshold value for the key
        """
        # Get the AT42QT1070 sensor number for this physical key
        at42qt_sensor_num = self.SENSOR_MAP[key_index]
        
        # Get the threshold register for this AT42QT1070 sensor
        threshold_reg = self.THRESHOLD_REGISTER_MAP[at42qt_sensor_num]
        
        # Read the threshold value from the register
        return self.bus.read_byte_data(self.AT42QT1070_ADDR, threshold_reg)

    def _debug_dump_registers(self):
        print("DEBUG: touch register dump")
        for reg in range(0x1A, 0x22):
            val = self.bus.read_byte_data(self.AT42QT1070_ADDR, reg)
            print(f"Reg 0x{reg:02X} = 0x{val:02X}")
        
        # Show current sensitivity settings
        print("DEBUG: Current sensitivity thresholds:")
        sensitivities = self.get_sensitivity()
        for sensor_idx, threshold in sensitivities.items():
            print(f"  Sensor {sensor_idx}: threshold = {threshold}")
    
    def _poll_worker(self):
        while not self._stop_event.is_set():
            key = None
            if GPIO.input(Pin.CHANGE) == GPIO.LOW:
                with self._cond:
                    key = self._get_touched_key()
                    if key is not None:
                        if not self._is_touch_task_active and self._callback is not None:
                            self._callback(key)
                        self._last_key = key
                        self._cond.notify_all()
                if key is not None:
                    # extra debounce time to avoid multiple touches
                    time.sleep(0.2)
            time.sleep(0.1)
    
    def _read_keys(self):
        """
        NOTE: Reading Status register is what resets the change pin!
        """
        try:
            keys = self.bus.read_byte_data(self.AT42QT1070_ADDR, self.AT42QT1070_KEY_STATUS)
            return keys
        except Exception as e:
            print(f"error reading keys: {e}")
            return None
    
    def wait_for_key(self, expected_key:int, timeout=None, allow_multiple_touches : bool = False):
        if timeout == float('inf'):
            timeout = None
        with self._cond:
            if self._is_touch_task_active:
                raise ValueError("Touch task already active")
            self._is_touch_task_active = True
            try:
                if not allow_multiple_touches:
                    return self._get_next_touch(timeout)
                else:
                    return self._get_key_until_timeout(expected_key, timeout)
            finally:
                self._is_touch_task_active = False
    
    def _get_next_touch(self, timeout):
        if self._last_key is not None:
            key, self._last_key = self._last_key, None
            return key
        deadline = None if timeout is None else time.time() + timeout
        while True:
            remaining = None if deadline is None else max(0.0, deadline - time.time())
            if not self._cond.wait(remaining):
                return None  # genuine timeout
            if self._last_key is not None:
                key, self._last_key = self._last_key, None
                return key
            # spurious wakeup — loop and recompute remaining time
    
    def _get_key_until_timeout(self, key, timeout):
        """
        Try to get a touch matching the expected key until the timeout is reached.
        :param key: The key to wait for.
        :param timeout: The timeout in seconds.
        :return: The key that was touched, or None if the timeout was reached.
        """
        start_time = time.time()
        while True:
            remaining_time = None if timeout is None else timeout - (time.time() - start_time)
            if remaining_time is not None and remaining_time <= 0:
                return None
            touch = self._get_next_touch(remaining_time)
            if touch == key:
                return touch
            elif touch is not None and self._callback is not None:
                self._callback(touch)
    
    def _get_touched_key(self):
        keys = self._read_keys()
        if keys is None:
            print("got exception while reading data")
            return None
        for key, sensor_num in self.SENSOR_MAP.items():
            if keys & (1 << sensor_num):
                print(f"Touch detected: {keys:08b}: KEY {key}")
                return key
        return None
            
    def cleanup(self):
        self._stop_event.set()
        self._worker_thread.join()

    def set_queue(self, queue):
        pass