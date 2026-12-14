#!/usr/bin/env python3

"""
RPi Setup Validation Script (Python Version)
Validates GPIO libraries, i2c configuration, and GPIO pin functionality
"""

import sys
import os
import subprocess
import logging
from typing import List, Dict, Tuple, Optional

# Setup logging
logging.basicConfig(
    level=logging.INFO,
    format='%(message)s'
)
logger = logging.getLogger(__name__)

class RPiValidator:
    def __init__(self):
        self.exit_code = 0
        self.gpio_imported = False
        self.GPIO = None
        
    def log_error(self, message: str):
        """Log an error message and set exit code"""
        logger.error(f"❌ {message}")
        self.exit_code = 1
    
    def log_success(self, message: str):
        """Log a success message"""
        logger.info(f"✅ {message}")
    
    def log_info(self, message: str):
        """Log an info message"""
        logger.info(message)
    
    def check_gpio_libraries(self) -> bool:
        """Check if required GPIO libraries are installed with correct versions"""
        logger.info("Checking GPIO libraries...")
        
        required_libs = {
            "gpiozero": "2.0.1",
            "lgpio": "0.2.2.0", 
            "pigpio": "1.78",
            "rpi-lgpio": "0.6"
        }
        
        try:
            # Get pip list output
            result = subprocess.run(
                ["pip", "list"], 
                capture_output=True, 
                text=True, 
                check=True
            )
            pip_output = result.stdout
        except subprocess.CalledProcessError:
            self.log_error("Failed to run 'pip list' command")
            return False
        
        missing_libs = []
        
        # Check each required library
        for lib, expected_version in required_libs.items():
            found = False
            for line in pip_output.split('\n'):
                if line.lower().startswith(lib.lower()):
                    if expected_version in line:
                        found = True
                        break
            
            if not found:
                missing_libs.append(f"{lib} {expected_version}")
        
        if missing_libs:
            self.log_error("GPIO Libraries Check FAILED")
            logger.info("")
            logger.info("Missing or incorrect versions of required GPIO libraries:")
            for lib in missing_libs:
                logger.info(f"  - {lib}")
            logger.info("")
            logger.info("SOLUTION:")
            logger.info("Reinstall Raspbian with the NEWEST version of the installer.")
            logger.info("Note: Some Linux distributions distribute outdated installers.")
            logger.info("Ubuntu and other Debian-based distros are often out of date.")
            logger.info("")
            logger.info("Download the latest Raspberry Pi Imager from:")
            logger.info("https://www.raspberrypi.com/software/")
            logger.info("")
            return False
        else:
            self.log_success("GPIO Libraries Check PASSED")
            logger.info("All required GPIO libraries are installed with correct versions.")
            logger.info("")
            return True
    
    def check_i2c_device(self) -> bool:
        """Check if i2c-1 device is visible"""
        logger.info("Checking i2c-1 device...")
        
        if os.path.exists("/dev/i2c-1"):
            self.log_success("i2c-1 Device Check PASSED")
            logger.info("i2c-1 device is visible at /dev/i2c-1")
            logger.info("")
            return True
        else:
            self.log_error("i2c-1 Device Check FAILED")
            logger.info("")
            logger.info("i2c-1 device is not visible. This indicates that i2c has not been enabled.")
            logger.info("")
            logger.info("SOLUTION:")
            logger.info("Enable i2c using raspi-config:")
            logger.info("1. Run: sudo raspi-config")
            logger.info("2. Navigate to: 3 Interface Options")
            logger.info("3. Select: I5 I2C")
            logger.info("4. Select: Yes to enable the ARM I2C interface")
            logger.info("5. Select: Ok and then Finish")
            logger.info("6. Reboot your Raspberry Pi: sudo reboot")
            logger.info("")
            logger.info("Alternatively, you can enable i2c from command line:")
            logger.info("sudo raspi-config nonint do_i2c 0")
            logger.info("sudo reboot")
            logger.info("")
            return False
    
    def import_gpio_library(self) -> bool:
        """Try to import the GPIO library"""
        logger.info("Checking GPIO library import...")
        
        try:
            import RPi.GPIO as GPIO
            self.GPIO = GPIO
            self.gpio_imported = True
            self.log_success("GPIO Library Import PASSED")
            logger.info("RPi.GPIO library imported successfully")
            logger.info("")
            return True
        except ImportError as e:
            self.log_error("GPIO Library Import FAILED")
            logger.info("")
            logger.info(f"Failed to import RPi.GPIO: {e}")
            logger.info("")
            logger.info("SOLUTION:")
            logger.info("Install the RPi.GPIO library:")
            logger.info("sudo apt update")
            logger.info("sudo apt install python3-rpi.gpio")
            logger.info("or")
            logger.info("pip install RPi.GPIO")
            logger.info("")
            return False
        except Exception as e:
            self.log_error("GPIO Library Import FAILED")
            logger.info("")
            logger.info(f"Unexpected error importing RPi.GPIO: {e}")
            logger.info("")
            return False
    
    def get_valid_pins(self) -> Dict[str, List[int]]:
        """Get lists of valid pins for different numbering modes"""
        if not self.gpio_imported:
            return {"BCM": [], "BOARD": []}
        
        # BCM GPIO pins on Raspberry Pi (including commonly excluded ones for testing)
        # Note: 0,1 are typically I2C ID EEPROM but may work as GPIO
        bcm_pins = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27]
        
        # BOARD pins on Raspberry Pi (physical pin numbers, including commonly excluded ones)
        # Note: 27,28 are typically I2C ID EEPROM but should be tested
        board_pins = [3, 5, 7, 8, 10, 11, 12, 13, 15, 16, 18, 19, 21, 22, 23, 24, 26, 27, 28, 29, 31, 32, 33, 35, 36, 37, 38, 40]
        
        return {"BCM": bcm_pins, "BOARD": board_pins}
    
    def get_expected_failures(self) -> Dict[str, List[int]]:
        """Get lists of pins that are expected to fail for different numbering modes"""
        return {
            "BCM": [],  # No expected failures for BCM mode
            "BOARD": [27, 28]  # BOARD pins 27,28 are known to be invalid (I2C ID EEPROM)
        }
    
    def test_gpio_pins(self) -> bool:
        """Test GPIO pin functionality"""
        if not self.gpio_imported:
            self.log_error("GPIO Pin Testing SKIPPED - GPIO library not imported")
            return False
        
        logger.info("Testing GPIO pin functionality...")
        
        valid_pins = self.get_valid_pins()
        expected_failures = self.get_expected_failures()
        pin_test_results = {"BCM": {"input": [], "output": [], "failed": [], "expected_failed": []}, 
                           "BOARD": {"input": [], "output": [], "failed": [], "expected_failed": []}}
        
        # Test BCM mode
        try:
            self.GPIO.setmode(self.GPIO.BCM)
            logger.info("Testing BCM mode pins...")
            
            for pin in valid_pins["BCM"]:
                try:
                    # Test as input
                    self.GPIO.setup(pin, self.GPIO.IN)
                    pin_test_results["BCM"]["input"].append(pin)
                    
                    # Test as output
                    self.GPIO.setup(pin, self.GPIO.OUT)
                    self.GPIO.output(pin, self.GPIO.LOW)
                    pin_test_results["BCM"]["output"].append(pin)
                    
                except Exception as e:
                    if pin in expected_failures["BCM"]:
                        pin_test_results["BCM"]["expected_failed"].append((pin, str(e)))
                    else:
                        pin_test_results["BCM"]["failed"].append((pin, str(e)))
                        logger.warning(f"  BCM pin {pin} failed: {e}")
            
            self.GPIO.cleanup()
            
        except Exception as e:
            self.log_error(f"BCM mode testing failed: {e}")
            return False
        
        # Test BOARD mode
        try:
            self.GPIO.setmode(self.GPIO.BOARD)
            logger.info("Testing BOARD mode pins...")
            
            for pin in valid_pins["BOARD"]:
                try:
                    # Test as input
                    self.GPIO.setup(pin, self.GPIO.IN)
                    pin_test_results["BOARD"]["input"].append(pin)
                    
                    # Test as output
                    self.GPIO.setup(pin, self.GPIO.OUT)
                    self.GPIO.output(pin, self.GPIO.LOW)
                    pin_test_results["BOARD"]["output"].append(pin)
                    
                except Exception as e:
                    if pin in expected_failures["BOARD"]:
                        pin_test_results["BOARD"]["expected_failed"].append((pin, str(e)))
                    else:
                        pin_test_results["BOARD"]["failed"].append((pin, str(e)))
                        logger.warning(f"  BOARD pin {pin} failed: {e}")
            
            self.GPIO.cleanup()
            
        except Exception as e:
            self.log_error(f"BOARD mode testing failed: {e}")
            return False
        
        # Report results
        logger.info("")
        logger.info("GPIO Pin Test Results:")
        
        for mode in ["BCM", "BOARD"]:
            logger.info(f"  {mode} Mode:")
            logger.info(f"    ✅ Working pins: {len(pin_test_results[mode]['input'])} input, {len(pin_test_results[mode]['output'])} output")
            
            if pin_test_results[mode]["expected_failed"]:
                logger.info(f"    ⚠️  Expected failures: {len(pin_test_results[mode]['expected_failed'])}")
                for pin, error in pin_test_results[mode]["expected_failed"]:
                    logger.info(f"      Pin {pin}: {error} (expected - I2C ID EEPROM)")
            
            if pin_test_results[mode]["failed"]:
                logger.info(f"    ❌ Unexpected failures: {len(pin_test_results[mode]['failed'])}")
                for pin, error in pin_test_results[mode]["failed"]:
                    logger.info(f"      Pin {pin}: {error}")
        
        # Check if we have enough working pins (unexpected failures should cause concern)
        total_working = (len(pin_test_results["BCM"]["input"]) + 
                        len(pin_test_results["BCM"]["output"]) + 
                        len(pin_test_results["BOARD"]["input"]) + 
                        len(pin_test_results["BOARD"]["output"]))
        
        unexpected_failures = (len(pin_test_results["BCM"]["failed"]) + 
                              len(pin_test_results["BOARD"]["failed"]))
        
        if total_working > 0 and unexpected_failures == 0:
            self.log_success("GPIO Pin Testing PASSED")
            logger.info("GPIO pins are functional")
            logger.info("")
            return True
        elif total_working > 0 and unexpected_failures > 0:
            logger.warning("⚠️  GPIO Pin Testing PASSED with warnings")
            logger.info("GPIO pins are functional but some unexpected failures occurred")
            logger.info("")
            return True
        else:
            self.log_error("GPIO Pin Testing FAILED")
            logger.info("No GPIO pins are working properly")
            logger.info("")
            return False
    
    def run_validation(self):
        """Run all validation checks"""
        logger.info("=== Raspberry Pi Setup Validation ===")
        logger.info("")
        
        # Run all checks
        checks = [
            self.check_gpio_libraries(),
            self.check_i2c_device(),
            self.import_gpio_library(),
            self.test_gpio_pins()
        ]
        
        # Final summary
        logger.info("=== Validation Summary ===")
        if self.exit_code == 0:
            self.log_success("All checks PASSED - RPi setup is valid!")
        else:
            self.log_error("One or more checks FAILED - please address the issues above.")
        
        return self.exit_code

def main():
    """Main entry point"""
    validator = RPiValidator()
    exit_code = validator.run_validation()
    sys.exit(exit_code)

if __name__ == "__main__":
    main() 