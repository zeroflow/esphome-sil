#pragma once
// ESPHome face of the measuring firmware: FanMeter binds the portable core (meter_core.h) to the stock
// float outputs, three text sensors and a platform backend. The ESP32-C6 backend is backend_pcnt.cpp
// (PCNT, esp_timer, ledc); the host twin of plan 07-10 is backend_sim.cpp (sim_bus outputs and count
// sensors, a clock-driven sampler polled from loop()). Exactly one of the two exists in a build.
#include <memory>
#include <string>

#include "esphome/core/component.h"
#include "esphome/core/defines.h"
#include "esphome/core/hal.h"
#include "esphome/components/output/float_output.h"
#include "esphome/components/text_sensor/text_sensor.h"

#include "meter_core.h"

#ifdef USE_FAN_METER_SIM
namespace esphome::sim_bus {
class SimCountSensor;  // components/sim_bus/sim_sensor.h; only backend_sim.cpp includes it
}  // namespace esphome::sim_bus
#endif

namespace esphome::fan_meter {

/// What one port needs from the YAML. tach_pin and ledc_channel exist on the ESP32 only, count on the
/// host only.
struct PortBinding {
  output::FloatOutput *output{nullptr};
  InternalGPIOPin *tach_pin{nullptr};
  int ledc_channel{-1};
#ifdef USE_FAN_METER_SIM
  sim_bus::SimCountSensor *count{nullptr};
#endif
};

/// A core::Backend that can be built before any hardware is touched. Everything the boot fail-safe
/// needs (now_us, set_level, lock, cancel_switch) works before start(); start() allocates the counters
/// and the timers and is called only after core.boot() has put every port at 0 %.
class MeterBackend : public core::Backend {
 public:
  /// Allocate counters, create and start the timers. Logs the failing step (naming the port) and
  /// returns false on the first failure; the ports are then already at 0 %.
  virtual bool start(core::MeterCore *core, int sample_ms) = 0;
  /// Restart the periodic sampler at a new period (the idle-only C command).
  virtual void retime(int sample_ms) = 0;
  /// Called from FanMeter::loop() on every pass of the main loop, before the core drains its queues. A
  /// backend without timer tasks (the host's) samples and switches here; the ESP32 backend has nothing to do.
  virtual void poll() {}
  virtual void dump_config() = 0;
};

/// Defined by the platform backend file. The returned object lives for the life of the firmware.
MeterBackend *make_backend(const PortBinding *ports, int filter_us);

class FanMeter : public Component, public core::Sink {
 public:
  void set_max_duty(uint32_t v) { this->max_duty_ = v; }
  void set_sample_ms(int v) { this->sample_ms_ = v; }
  void set_batch(int v) { this->batch_ = v; }
  void set_filter_us(int v) { this->filter_us_ = v; }
  void set_samples(text_sensor::TextSensor *s) { this->samples_ = s; }
  void set_events(text_sensor::TextSensor *s) { this->events_ = s; }
  void set_info(text_sensor::TextSensor *s) { this->info_ = s; }
  void set_output(int port, output::FloatOutput *o) { this->ports_[port].output = o; }
  void set_tach_pin(int port, InternalGPIOPin *p) { this->ports_[port].tach_pin = p; }
  void set_ledc_channel(int port, int ch) { this->ports_[port].ledc_channel = ch; }
#ifdef USE_FAN_METER_SIM
  void set_count(int port, sim_bus::SimCountSensor *c) { this->ports_[port].count = c; }
#endif

  /// The one boot fail-safe (MEAS-02, D-18): core.boot() runs first, then the counters and timers.
  void setup() override;
  void loop() override;
  void dump_config() override;
  /// After the ledc outputs (setup_priority::HARDWARE) this component drives.
  float get_setup_priority() const override { return setup_priority::HARDWARE - 1.0f; }

  /// Text entity 'Meter Command' (lambda target of the YAML).
  void command(const std::string &text);
  /// Fail-safe. Reasons "boot" and "disconnect" idle every port at 0 %; "abort" (the host's X) holds 100 %
  /// (lambda target of the YAML).
  void failsafe(const char *reason);

  // core::Sink
  void publish_samples(const char *line) override;
  void publish_event(const char *line) override;
  void publish_info(const char *line) override;

 protected:
  uint32_t max_duty_{2047};
  int sample_ms_{100};
  int batch_{5};
  int filter_us_{13};
  text_sensor::TextSensor *samples_{nullptr};
  text_sensor::TextSensor *events_{nullptr};
  text_sensor::TextSensor *info_{nullptr};
  PortBinding ports_[core::PORTS];
  MeterBackend *backend_{nullptr};
  std::unique_ptr<core::MeterCore> core_;
  int applied_sample_ms_{0};
  bool started_{false};
};

}  // namespace esphome::fan_meter
