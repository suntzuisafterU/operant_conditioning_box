# Motor Test Fixture

This is an ESP32-C3 + DRV8825 based test fixture for evaluating stepper motors.

# ESP32-C3

The board is a HW-466AB ESP32-C3 SuperMini 

## Pin Assignment

| Pin | Connected To   |
|-----|----------------|
| 2   | Trimpot Wiper  |
| 1   | M2             | 
| 3   | M1             |
| 4   | M0             |
| 5   | Enable         |
| 6   | Direction      |
| 7   | Step           |
| 21  | Switch 1       |
| 8   | Onboard LED    |

- The pot is a 10k pot
- SW1 connects to GND when it's closed and floats when open
- Onboard LED is active-low

# Hardware Notes
- DRV8825 RESET and SLEEP pins must be tied HIGH to operate (confirm on hardware side)
- DRV8825 requires minimum 1.9µs step pulse HIGH time; code should use `delayMicroseconds(2)` explicitly for the step pulse rather than relying on implicit GPIO timing

# Software Stack
Arduino platform


# Requirements:
- Switch open always disables the driver and turns off the LED, regardless of pot position
- When switch is closed and trimpot is above ~20%, enable the driver, begin stepping, and turn on the LED solid
- When switch is closed and trimpot is in the bottom ~20%, enable the driver (for resistance tuning) but do not step; LED blinks rapidly in this state
- Code should expose microstepping mode as a constant at the top of the file; default is quarter step (M0 HIGH, M1 LOW, M2 LOW) to match production
- Trimpot should increase step speed linearly (in steps/sec) from the ~20% threshold up to full range; min and max speeds are constants at the top of the file, defaulting to 50 and 250 full-steps/sec respectively (~18–94 RPM for a 200-step/rev motor). Production equivalent is ~125 full-steps/sec.


