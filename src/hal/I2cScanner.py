import smbus2 as smbus

from hal.constants import I2C_BUS

class I2cScanner:
    def __init__(self, bus_num=I2C_BUS):
        """Initialize with SMBus number (usually 1 for newer Raspberry Pis)"""
        self.bus = smbus.SMBus(bus_num)

    def scan(self):
        """Scan for I2C devices and return list of addresses found"""
        found_devices = []
        
        # The valid 7-bit I2C address range is 0x03 to 0x77
        for addr in range(0x03, 0x78):
            try:
                # Try to read a byte from the device
                # If it responds, it's present
                self.bus.read_byte(addr)
                found_devices.append(addr)
            except:
                pass

        return found_devices

    def print_scan_results(self):
        """Scan and print results in a readable format"""
        devices = self.scan()
        if not devices:
            print("No I2C devices found")
        else:
            print("Found the following I2C devices:")
            for addr in devices:
                print(f"  - 0x{addr:02X}")
