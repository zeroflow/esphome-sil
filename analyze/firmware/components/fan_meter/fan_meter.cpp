#include "fan_meter.h"

#include "esphome/core/log.h"
#include "esphome/core/version.h"

namespace esphome::fan_meter {

static const char *const TAG = "fan_meter";

// The firmware id of the info text: the board build and the host twin never read alike.
#ifdef USE_HOST
#define FAN_METER_FW "host-" ESPHOME_VERSION
#else
#define FAN_METER_FW "c6-" ESPHOME_VERSION
#endif

void FanMeter::setup() {
  // The backend object exists before anything touches hardware; set_level goes through the stock
  // outputs, which the setup priority has already set up.
  this->backend_ = make_backend(this->ports_, this->filter_us_);
  if (this->backend_ == nullptr || this->samples_ == nullptr || this->events_ == nullptr ||
      this->info_ == nullptr) {
    ESP_LOGE(TAG, "No backend or text sensor bound; the ports are left as the outputs set them");
    this->mark_failed();
    return;
  }
  this->core_ = std::make_unique<core::MeterCore>(*this->backend_, *this, FAN_METER_FW, this->max_duty_,
                                                  this->sample_ms_, this->batch_);

  // MEAS-02: all four ports to 0 % first. Nothing below may run before this line, so a failed
  // allocation still leaves every port in the defined idle state.
  this->core_->boot();

  if (!this->backend_->start(this->core_.get(), this->core_->sample_ms())) {
    ESP_LOGE(TAG, "Backend start failed; ports stay at 0 %% and no samples are taken");
    this->mark_failed();
    return;
  }
  this->applied_sample_ms_ = this->core_->sample_ms();
  this->started_ = true;
}

void FanMeter::loop() {
  if (!this->started_) return;
  this->backend_->poll();
  this->core_->loop();
  // The idle-only C command changes the period; the sampler follows here, in the main loop.
  int ms = this->core_->sample_ms();
  if (ms != this->applied_sample_ms_) {
    this->backend_->retime(ms);
    this->applied_sample_ms_ = ms;
  }
}

void FanMeter::dump_config() {
  ESP_LOGCONFIG(TAG,
                "Fan meter:\n"
                "  max_duty: %u\n"
                "  sample_ms: %d\n"
                "  batch: %d\n"
                "  filter_us: %d",
                (unsigned) this->max_duty_, this->sample_ms_, this->batch_, this->filter_us_);
  if (this->backend_ != nullptr) this->backend_->dump_config();
}

void FanMeter::command(const std::string &text) {
  if (this->core_ == nullptr) return;
  if (!this->started_) {
    // No sequencer without timers: refuse by putting every port at 100 % again.
    ESP_LOGW(TAG, "Command refused, the backend is not running");
    this->core_->failsafe("abort");
    return;
  }
  this->core_->command(text.c_str());
}

void FanMeter::failsafe(const char *reason) {
  if (this->core_ == nullptr) return;
  this->core_->failsafe(reason);
}

void FanMeter::publish_samples(const char *line) { this->samples_->publish_state(line); }
void FanMeter::publish_event(const char *line) { this->events_->publish_state(line); }
void FanMeter::publish_info(const char *line) { this->info_->publish_state(line); }

}  // namespace esphome::fan_meter
