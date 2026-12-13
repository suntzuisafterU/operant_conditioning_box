import threading
from smbus2 import SMBus

class ThreadSafeBus:
    """
    Wrapper around SMBus that provides thread-safe access to the bus.
    You can still do unsafe hardware access - on you to make sure you do reads/writes in sane order.
    But this will at least keep reads/writes atomic.
    """
    def __init__(self, channel: int):
        self.bus = SMBus(channel)
        self.lock = threading.Lock()

    def read_byte_data(self, address, register):
        with self.lock:
            return self.bus.read_byte_data(address, register)

    def write_byte_data(self, address, register, value):
        with self.lock:
            return self.bus.write_byte_data(address, register, value)
    
    def close(self):
        with self.lock:
            self.bus.close()