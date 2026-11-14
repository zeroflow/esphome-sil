// ESP32-C6 backend of the measuring firmware (plan 07-04, D-16, D-17): four PCNT units count the tach
// inputs (rising edge counted, falling held, 13 us glitch filter, 16-bit limits extended by the driver),
// a periodic esp_timer stamps the counts, a one-shot esp_timer switches the sequencer's segments, and
// the duty is written through the stock float output so the measured path is the product's ledc path.
//
// Threading: the esp_timer callbacks run on the esp_timer task and call MeterCore::sample_tick and
// switch_due; the main loop calls everything else. lock/unlock is one portMUX critical section.
#include "fan_meter.h"

#ifdef USE_ESP32

#include <algorithm>
#include <cinttypes>

#include <driver/gpio.h>
#include <driver/ledc.h>
#include <driver/pulse_cnt.h>
#include <esp_private/esp_clk.h>
#include <esp_timer.h>
#include <freertos/FreeRTOS.h>
#include <hal/pcnt_ll.h>

#include "esphome/core/log.h"

namespace esphome::fan_meter {

static const char *const TAG = "fan_meter.pcnt";

class PcntBackend final : public MeterBackend {
 public:
  PcntBackend(const PortBinding *ports, int filter_us) : filter_us_(filter_us) {
    for (int i = 0; i < core::PORTS; i++) this->ports_[i] = ports[i];
  }

  // ---- core::Backend ----
  int64_t now_us() override { return esp_timer_get_time(); }

  void set_level(int port, uint32_t k, uint32_t max) override {
    output::FloatOutput *out = this->ports_[port - 1].output;
    if (out == nullptr) return;
    out->set_level(static_cast<float>(k) / static_cast<float>(max));
  }

  void read_counts(int64_t out[core::PORTS]) override {
    for (int i = 0; i < core::PORTS; i++) {
      int count = 0;
      if (this->units_[i] != nullptr) pcnt_unit_get_count(this->units_[i], &count);
      out[i] = count;
    }
  }

  void arm_switch_at(int64_t t_us) override {
    if (this->switch_timer_ == nullptr) return;
    // A one-shot cannot be started while armed: stop first (ESP_ERR_INVALID_STATE when idle is fine).
    esp_timer_stop(this->switch_timer_);
    int64_t delay = t_us - esp_timer_get_time();
    if (delay < 0) delay = 0;
    esp_timer_start_once(this->switch_timer_, static_cast<uint64_t>(delay));
  }

  void cancel_switch() override {
    if (this->switch_timer_ == nullptr) return;
    esp_timer_stop(this->switch_timer_);
  }

  void lock() override { portENTER_CRITICAL(&this->mux_); }
  void unlock() override { portEXIT_CRITICAL(&this->mux_); }

  bool diag(int port, uint32_t *duty_reg, uint32_t *freq_hz) override {
    int ch = this->ports_[port - 1].ledc_channel;
    if (ch < 0) return false;
    // ESPHome's ledc output uses timer (channel % 8) / 2 in low speed mode (ledc_output.cpp).
    *duty_reg = ledc_get_duty(LEDC_LOW_SPEED_MODE, static_cast<ledc_channel_t>(ch % 8));
    *freq_hz = ledc_get_freq(LEDC_LOW_SPEED_MODE, static_cast<ledc_timer_t>((ch % 8) / 2));
    return true;
  }

  // ---- MeterBackend ----
  bool start(core::MeterCore *core, int sample_ms) override {
    this->core_ = core;
    for (int i = 0; i < core::PORTS; i++) {
      if (!this->setup_unit(i)) return false;
    }

    esp_timer_create_args_t sample_args = {};
    sample_args.callback = &PcntBackend::sample_cb;
    sample_args.arg = this;
    sample_args.dispatch_method = ESP_TIMER_TASK;
    sample_args.name = "fm_sample";
    // A late task must not replay missed ticks back to back with near-identical stamps.
    sample_args.skip_unhandled_events = true;
    esp_err_t err = esp_timer_create(&sample_args, &this->sample_timer_);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "Creating the sample timer failed: %s", esp_err_to_name(err));
      return false;
    }

    esp_timer_create_args_t switch_args = {};
    switch_args.callback = &PcntBackend::switch_cb;
    switch_args.arg = this;
    switch_args.dispatch_method = ESP_TIMER_TASK;
    switch_args.name = "fm_switch";
    err = esp_timer_create(&switch_args, &this->switch_timer_);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "Creating the switch timer failed: %s", esp_err_to_name(err));
      return false;
    }

    err = esp_timer_start_periodic(this->sample_timer_, static_cast<uint64_t>(sample_ms) * 1000u);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "Starting the sample timer failed: %s", esp_err_to_name(err));
      return false;
    }
    return true;
  }

  void retime(int sample_ms) override {
    if (this->sample_timer_ == nullptr) return;
    esp_timer_stop(this->sample_timer_);
    esp_err_t err = esp_timer_start_periodic(this->sample_timer_, static_cast<uint64_t>(sample_ms) * 1000u);
    if (err != ESP_OK) ESP_LOGE(TAG, "Restarting the sample timer failed: %s", esp_err_to_name(err));
  }

  void dump_config() override {
    int units = 0;
    for (int i = 0; i < core::PORTS; i++) {
      if (this->units_[i] != nullptr) units++;
    }
    ESP_LOGCONFIG(TAG, "  PCNT units allocated: %d of %d", units, core::PORTS);
    for (int i = 0; i < core::PORTS; i++) {
      ESP_LOGCONFIG(TAG, "  Port %d: ledc channel %d", i + 1, this->ports_[i].ledc_channel);
      LOG_PIN("    Tach pin: ", this->ports_[i].tach_pin);
    }
  }

 private:
  static void sample_cb(void *arg) {
    auto *self = static_cast<PcntBackend *>(arg);
    if (self->core_ != nullptr) self->core_->sample_tick();
  }

  static void switch_cb(void *arg) {
    auto *self = static_cast<PcntBackend *>(arg);
    if (self->core_ != nullptr) self->core_->switch_due();
  }

  bool setup_unit(int i) {
    const int port = i + 1;
    InternalGPIOPin *pin = this->ports_[i].tach_pin;
    if (pin == nullptr) {
      ESP_LOGE(TAG, "Port %d has no tach pin", port);
      return false;
    }
    pin->setup();

    pcnt_unit_config_t unit_config = {};
    unit_config.low_limit = INT16_MIN;
    unit_config.high_limit = INT16_MAX;
    unit_config.flags.accum_count = 1;
    esp_err_t err = pcnt_new_unit(&unit_config, &this->units_[i]);
    if (err != ESP_OK) {
      this->units_[i] = nullptr;
      ESP_LOGE(TAG, "Port %d: creating the PCNT unit failed: %s", port, esp_err_to_name(err));
      return false;
    }

    pcnt_chan_config_t chan_config = {};
    chan_config.edge_gpio_num = static_cast<int>(pin->get_pin());
    chan_config.level_gpio_num = -1;
    pcnt_channel_handle_t channel = nullptr;
    err = pcnt_new_channel(this->units_[i], &chan_config, &channel);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "Port %d: creating the PCNT channel failed: %s", port, esp_err_to_name(err));
      return false;
    }
    err = pcnt_channel_set_edge_action(channel, PCNT_CHANNEL_EDGE_ACTION_INCREASE, PCNT_CHANNEL_EDGE_ACTION_HOLD);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "Port %d: setting the PCNT edge action failed: %s", port, esp_err_to_name(err));
      return false;
    }

    if (this->filter_us_ != 0) {
      uint32_t max_glitch_ns = PCNT_LL_MAX_GLITCH_WIDTH * 1000u / ((uint32_t) esp_clk_apb_freq() / 1000000u);
      pcnt_glitch_filter_config_t filter_config = {};
      filter_config.max_glitch_ns = std::min<uint32_t>(static_cast<uint32_t>(this->filter_us_) * 1000u, max_glitch_ns);
      err = pcnt_unit_set_glitch_filter(this->units_[i], &filter_config);
      if (err != ESP_OK) {
        ESP_LOGE(TAG, "Port %d: setting the PCNT glitch filter failed: %s", port, esp_err_to_name(err));
        return false;
      }
    }

    // accum_count extends the 16-bit hardware counter inside the driver, but only through watch
    // points at both limits.
    err = pcnt_unit_add_watch_point(this->units_[i], INT16_MIN);
    if (err == ESP_OK) err = pcnt_unit_add_watch_point(this->units_[i], INT16_MAX);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "Port %d: adding a PCNT watch point failed: %s", port, esp_err_to_name(err));
      return false;
    }
    err = pcnt_unit_enable(this->units_[i]);
    if (err == ESP_OK) err = pcnt_unit_clear_count(this->units_[i]);
    if (err == ESP_OK) err = pcnt_unit_start(this->units_[i]);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "Port %d: starting the PCNT unit failed: %s", port, esp_err_to_name(err));
      return false;
    }
    return true;
  }

  PortBinding ports_[core::PORTS];
  int filter_us_;
  core::MeterCore *core_{nullptr};
  pcnt_unit_handle_t units_[core::PORTS] = {nullptr, nullptr, nullptr, nullptr};
  esp_timer_handle_t sample_timer_{nullptr};
  esp_timer_handle_t switch_timer_{nullptr};
  portMUX_TYPE mux_ = portMUX_INITIALIZER_UNLOCKED;
};

MeterBackend *make_backend(const PortBinding *ports, int filter_us) { return new PcntBackend(ports, filter_us); }

}  // namespace esphome::fan_meter

#endif  // USE_ESP32
