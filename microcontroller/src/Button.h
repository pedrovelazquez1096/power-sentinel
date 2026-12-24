#pragma once
#include <Arduino.h>

// External push button between GPIO0 and GND, active LOW, using the internal pull-up (INPUT_PULLUP).
// GPIO0 is not a strapping pin on the ESP32-C3, so holding the button at power-up cannot change
// the boot mode.
namespace button {

void begin();

// Polls the pin; call from the loop in every mode. A 10 s hold (LongHold) erases the stored Wi-Fi and
// backend URL and restarts into setup mode, and never returns (if the erase fails it logs that and
// restarts anyway). A short press does nothing.
void poll(uint32_t nowMs);

}  // namespace button
