// Motor Test Fixture — ESP32-C3 + DRV8825
// See motor_test_plan.md for full spec.

// --- Pin Definitions ---
#define PIN_POT     2
#define PIN_M2      1
#define PIN_M1      3
#define PIN_M0      4
#define PIN_ENABLE  5
#define PIN_DIR     6
#define PIN_STEP    7
#define PIN_SWITCH  21
#define PIN_LED     8   // active-low

// --- Microstepping Mode ---
// Set M0/M1/M2 HIGH/LOW to select mode.
// DRV8825 truth table (same as A4988 for these modes):
//   Full:    L L L
//   Half:    H L L
//   Quarter: L H L
//   Eighth:  H H L
// Default: quarter step to match production.
#define MICROSTEP_M0  LOW
#define MICROSTEP_M1  HIGH
#define MICROSTEP_M2  LOW

// --- Speed Constants (in full-steps/sec) ---
// Pot maps linearly from MIN_SPEED to MAX_SPEED over the upper 80% of its range.
// Production equivalent: ~125 full-steps/sec.
#define MIN_SPEED_STEPS_PER_SEC  50
#define MAX_SPEED_STEPS_PER_SEC  250

// --- Thresholds ---
#define POT_MAX          4095       // 12-bit ADC on ESP32-C3
#define TUNING_THRESHOLD (POT_MAX / 5)   // bottom 20%
#define BLINK_INTERVAL_MS 100

// --- State ---
enum State { STATE_DISABLED, STATE_TUNING, STATE_RUNNING };

void setup() {
  pinMode(PIN_M0,     OUTPUT);
  pinMode(PIN_M1,     OUTPUT);
  pinMode(PIN_M2,     OUTPUT);
  pinMode(PIN_ENABLE, OUTPUT);
  pinMode(PIN_DIR,    OUTPUT);
  pinMode(PIN_STEP,   OUTPUT);
  pinMode(PIN_LED,    OUTPUT);
  pinMode(PIN_SWITCH, INPUT_PULLUP);  // floats when open → pull up; closed → GND

  digitalWrite(PIN_ENABLE, HIGH);  // disabled (active-low)
  digitalWrite(PIN_LED,    HIGH);  // off (active-low)
  digitalWrite(PIN_DIR,    LOW);

  digitalWrite(PIN_M0, MICROSTEP_M0);
  digitalWrite(PIN_M1, MICROSTEP_M1);
  digitalWrite(PIN_M2, MICROSTEP_M2);
}

// Returns the current state based on switch + pot position.
State readState(int pot) {
  bool switchClosed = (digitalRead(PIN_SWITCH) == LOW);
  if (!switchClosed) return STATE_DISABLED;
  if (pot <= TUNING_THRESHOLD) return STATE_TUNING;
  return STATE_RUNNING;
}

// Maps pot value (above threshold) linearly to step period in microseconds.
unsigned long stepPeriodUs(int pot) {
  // Remap pot from [TUNING_THRESHOLD+1 .. POT_MAX] → [MAX_SPEED .. MIN_SPEED]
  float t = (float)(pot - TUNING_THRESHOLD) / (float)(POT_MAX - TUNING_THRESHOLD);
  float stepsPerSec = MIN_SPEED_STEPS_PER_SEC + t * (MAX_SPEED_STEPS_PER_SEC - MIN_SPEED_STEPS_PER_SEC);
  return (unsigned long)(1000000.0f / stepsPerSec);
}

void loop() {
  int pot = analogRead(PIN_POT);
  State state = readState(pot);

  static unsigned long lastBlink = 0;
  static bool blinkOn = false;
  static unsigned long lastStepTime = 0;

  switch (state) {
    case STATE_DISABLED:
      digitalWrite(PIN_ENABLE, HIGH);  // disable driver
      digitalWrite(PIN_LED,    HIGH);  // LED off
      break;

    case STATE_TUNING:
      digitalWrite(PIN_ENABLE, LOW);   // enable driver for resistance tuning
      // Blink LED rapidly
      if (millis() - lastBlink >= BLINK_INTERVAL_MS) {
        lastBlink = millis();
        blinkOn = !blinkOn;
        digitalWrite(PIN_LED, blinkOn ? LOW : HIGH);
      }
      break;

    case STATE_RUNNING: {
      digitalWrite(PIN_ENABLE, LOW);   // enable driver
      digitalWrite(PIN_LED,    LOW);   // LED solid on

      unsigned long period = stepPeriodUs(pot);
      unsigned long now = micros();
      if (now - lastStepTime >= period) {
        lastStepTime = now;
        digitalWrite(PIN_STEP, HIGH);
        delayMicroseconds(2);           // DRV8825 requires ≥1.9µs pulse
        digitalWrite(PIN_STEP, LOW);
      }
      break;
    }
  }
}
