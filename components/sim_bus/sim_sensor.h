#pragma once
#include "esphome/core/defines.h"
#ifdef USE_SENSOR
#include "esphome/components/sensor/sensor.h"
#include "sim_bus.h"

namespace esphome::sim_bus {

/// RPM of one fan port. The simulator pushes values; update() (default every 1 s) publishes the
/// time-weighted mean of the values received since the last publish, like a tach counted per second.
class SimSensor : public sensor::Sensor, public PollingComponent, public SimChild {
 public:
  const char *direction() const override { return "in"; }
  void dump_config() override;
  void on_value(float v) override;
  void on_connected() override { this->reset_window_(); }
  void on_disconnected() override { this->reset_window_(); }
  void update() override;

 protected:
  void reset_window_() {
    this->have_ = false;
    this->area_ = 0;
  }
  bool have_{false};
  float last_{0};
  uint32_t last_t_{0};     // ms of the last value
  uint32_t win_start_{0};  // ms the current window started
  double area_{0};         // value * ms accumulated in the window up to last_t_
};

/// Temperature or humidity (`mode: latest`). Push-only: every value the simulator sends is published
/// as it is (never averaged), so a value the user sets reaches Home Assistant exactly. The simulator
/// re-sends unchanged values every 10 s, like an HDC1080 polled at that interval. The last state
/// stays when the simulator goes away.
class SimValueSensor : public sensor::Sensor, public Component, public SimChild {
 public:
  const char *direction() const override { return "in"; }
  void dump_config() override;
  void on_value(float v) override { this->publish_state(v); }
};

/// Cumulative tach pulses of one fan port (`mode: count`), for a firmware that counts pulses itself (the
/// host twin of the measuring firmware). The simulator pushes the pulse-quantised rate in rpm; this
/// sensor integrates it over time: pulses = sum(rpm * ppr / 60 * dt). A rate holds from the frame that
/// carries it until the next one, so total() between two frames includes the elapsed part of the
/// current rate. It publishes nothing by itself (read it through total()), restarts at 0 when the bus
/// connects and when it disconnects (no rate is known while the simulator is away), and counts nothing
/// before the first rate.
class SimCountSensor : public sensor::Sensor, public Component, public SimChild {
 public:
  const char *direction() const override { return "in"; }
  void dump_config() override;
  void set_ppr(int ppr) { this->ppr_ = ppr; }
  void on_value(float rpm) override;
  void on_connected() override { this->reset_(); }
  void on_disconnected() override { this->reset_(); }
  /// Whole pulses counted so far, integrated up to now: floor, never round.
  uint64_t total();

 protected:
  /// Monotonic microseconds (CLOCK_MONOTONIC, the clock of the measuring firmware's host backend). A
  /// test overrides it.
  virtual int64_t now_us_() const;
  void reset_() {
    this->have_ = false;
    this->acc_ = 0;
  }
  /// Adds the pulses of the current rate since the last accounting and moves the accounting to now.
  void advance_();
  int ppr_{2};
  bool have_{false};
  // The integral is kept as sum(rpm * ppr * dt_us), pulses = that / 6e7, so that a whole number of pulses
  // is exact (1200 rpm for 1 s at ppr 2 is 2.4e9 / 6e7 = 40, not 39.999...) and floor() never loses one.
  double rate_{0};      // rpm * ppr of the current rate
  int64_t last_us_{0};  // time up to which acc_ is integrated
  double acc_{0};
};

}  // namespace esphome::sim_bus
#endif  // USE_SENSOR
