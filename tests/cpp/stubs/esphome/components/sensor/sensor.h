#pragma once
// Test stub of the ESPHome 2026.10.1 esphome/components/sensor/sensor.h: what the classes of
// components/sim_bus/sim_sensor.h derive from and call. Never used by a firmware build.
namespace esphome::sensor {

class Sensor {
 public:
  virtual ~Sensor() = default;
  void publish_state(float s) {
    this->state = s;
    this->published++;
  }
  float state{0};
  int published{0};
};

}  // namespace esphome::sensor
