from abc import ABC, abstractmethod

class Device(ABC):
    @abstractmethod
    def cleanup(self):
        pass

class EmitterMixin(ABC):
    """
    Some devices need to push events to a queue
    """
    @abstractmethod
    def set_queue(self, queue):
        pass

    # maybe some emit() method?

