// Host backend of the measuring firmware (plan 07-10): the twin that `sil up` runs. The portable core
// (meter_core.h) is the one the board runs; only the four things behind core::Backend differ.
//
//   duty    sim_bus outputs (FloatOutput at k / max, the 11-bit quantisation stays in the core)
//   counts  sim_bus `mode: count` sensors, which integrate the pushed rpm into cumulative pulses
//   clock   CLOCK_MONOTONIC in microseconds
//   timers  none: the host has no esp_timer, so poll() runs from FanMeter::loop() and does what the board's
//           two timers do, the sampler on an absolute grid and the segment switch at the armed target
//
// There is one thread, so lock/unlock do nothing. The C6 timing claims (spike S6) are not made for the host:
// the grid jitters by up to one main-loop interval (the YAML sets loop_interval: 5ms). Every record carries
// the time it was actually taken, and the count is integrated up to that instant, so stamps and counts stay
// consistent whatever the jitter.
#include "fan_meter.h"

#ifdef USE_HOST

#include <ctime>

#include "esphome/components/sim_bus/sim_sensor.h"
#include "esphome/core/log.h"

namespace esphome::fan_meter {

static const char *const TAG = "fan_meter.sim";

static int64_t monotonic_us() {
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  return static_cast<int64_t>(ts.tv_sec) * 1000000 + ts.tv_nsec / 1000;
}

class SimBackend final : public MeterBackend {
 public:
  explicit SimBackend(const PortBinding *ports) {
    for (int i = 0; i < core::PORTS; i++) this->ports_[i] = ports[i];
  }

  // ---- core::Backend ----
  int64_t now_us() override { return monotonic_us(); }

  void set_level(int port, uint32_t k, uint32_t max) override {
    output::FloatOutput *out = this->ports_[port - 1].output;
    if (out == nullptr) return;
    out->set_level(static_cast<float>(k) / static_cast<float>(max));
  }

  void read_counts(int64_t out[core::PORTS]) override {
    for (int i = 0; i < core::PORTS; i++) {
      sim_bus::SimCountSensor *c = this->ports_[i].count;
      out[i] = c != nullptr ? static_cast<int64_t>(c->total()) : 0;
    }
  }

  void arm_switch_at(int64_t t_us) override {
    this->switch_at_ = t_us;
    this->switch_armed_ = true;
  }

  void cancel_switch() override { this->switch_armed_ = false; }

  void lock() override {}
  void unlock() override {}

  // The ledc register read-back (D command) is a board property: refused on the host.
  bool diag(int, uint32_t *, uint32_t *) override { return false; }

  // ---- MeterBackend ----
  bool start(core::MeterCore *core, int sample_ms) override {
    for (int i = 0; i < core::PORTS; i++) {
      if (this->ports_[i].count == nullptr) {
        ESP_LOGE(TAG, "Port %d has no count sensor", i + 1);
        return false;
      }
    }
    this->core_ = core;
    this->retime(sample_ms);
    return true;
  }

  void retime(int sample_ms) override {
    this->period_us_ = static_cast<int64_t>(sample_ms) * 1000;
    this->next_sample_us_ = monotonic_us() + this->period_us_;
  }

  void poll() override {
    if (this->core_ == nullptr) return;
    const int64_t now = monotonic_us();
    // Whatever is due, earliest first: a sample at or before the switch time is taken before the switch,
    // so its tag is the segment that was running.
    for (;;) {
      const bool sample_due = now >= this->next_sample_us_;
      const bool switch_due = this->switch_armed_ && now >= this->switch_at_;
      if (!sample_due && !switch_due) break;
      if (sample_due && (!switch_due || this->next_sample_us_ <= this->switch_at_)) {
        this->core_->sample_tick();
        this->next_sample_us_ += this->period_us_;
        // A loop that stalled for longer than a period takes one sample, not a burst of them with
        // near-identical stamps (the board's sampler timer does the same, skip_unhandled_events).
        if (this->next_sample_us_ <= now) this->next_sample_us_ = now + this->period_us_;
      } else {
        this->switch_armed_ = false;
        this->core_->switch_due();  // may arm the next switch
      }
    }
  }

  void dump_config() override {
    ESP_LOGCONFIG(TAG, "  Host backend: sim_bus outputs and count sensors, sampler polled from loop()");
    for (int i = 0; i < core::PORTS; i++) {
      ESP_LOGCONFIG(TAG, "  Port %d: %s", i + 1, this->ports_[i].count != nullptr ? "count sensor bound" : "no count sensor");
    }
  }

 private:
  PortBinding ports_[core::PORTS];
  core::MeterCore *core_{nullptr};
  int64_t period_us_{100000};
  int64_t next_sample_us_{0};
  int64_t switch_at_{0};
  bool switch_armed_{false};
};

MeterBackend *make_backend(const PortBinding *ports, int) { return new SimBackend(ports); }

}  // namespace esphome::fan_meter

#endif  // USE_HOST
