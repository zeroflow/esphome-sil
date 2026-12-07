#pragma once
// Portable core of the measuring firmware, header-only (MEAS-02, MEAS-03). It owns the segment
// sequencer, the sample batcher, the line formatter and the fail-safe, and talks to the world only
// through Backend (clock, outputs, counters, one-shot switch timer, lock) and Sink (three text
// lines). The ESP32-C6 backend (plan 07-04: esp_timer, ledc, PCNT) and the host backend (plan 07-10:
// sim_bus) bind the same core, so the sequencer that runs on the board is the one the ANLZ-07 host
// leg runs.
//
// The wire grammar is specified by analyze/firmware/vectors/meter_lines.tsv. The Go parser
// internal/analyze/meterline and tests/cpp/test_meter_core.cpp both run that file.
//
// Standard library only: no ESPHome and no ESP-IDF include (the components/sim_bus/sim_protocol.h
// precedent), no exceptions, no heap allocation, no wall clock and no sleeping (time comes from
// Backend::now_us only). Numbers are parsed with strtof, which follows the C locale.
//
// Threading rule: sample_tick() and switch_due() may run on another task than command(), loop() and
// failsafe(). Shared state (current segment, FIFO, event queue) is touched only between
// Backend::lock() and Backend::unlock(); the sample ring is a single-producer single-consumer queue
// over std::atomic indices. Events and sample lines are only ever published from loop(), which
// runs in the main loop.
#include <atomic>
#include <cinttypes>
#include <cmath>
#include <cstdarg>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>

namespace esphome::fan_meter::core {

constexpr int PROTO = 1;
constexpr int PORTS = 4;
constexpr int FIFO_DEPTH = 4;           // queued segments behind the running one
constexpr size_t MAX_COMMAND = 64;      // bytes of a host command
constexpr size_t MAX_SAMPLES_LINE = 1024;
constexpr size_t MAX_EVENT_LINE = 128;
constexpr size_t MAX_INFO = 255;
constexpr int RING = 64;                // sample handoff queue between timer task and main loop
constexpr int EVENTS = 16;              // event lines waiting for loop()
constexpr int MAX_BATCH = 10;           // records per S line
constexpr int MAX_SEG = 1999;           // host plan segment index
constexpr uint32_t MAX_LEVEL = 65535;   // wire cap on max_duty and on every k

// Applied duty (D-17): k = round-half-away-from-zero of float32(duty) * float32(max), clamped to
// 0..max. roundf is half away from zero; NaN and negatives give 0.
inline uint32_t quantise(float duty, uint32_t max) {
  float p = duty * static_cast<float>(max);
  if (!(p > 0.0f)) return 0;
  float r = std::roundf(p);
  if (r >= static_cast<float>(max)) return max;
  return static_cast<uint32_t>(r);
}

struct Backend {
  virtual ~Backend() = default;
  virtual int64_t now_us() = 0;                               // device time, microseconds since boot
  virtual void set_level(int port, uint32_t k, uint32_t max) = 0;  // port 1..4, output at k/max
  virtual void read_counts(int64_t out[PORTS]) = 0;           // cumulative tach counts, int64
  virtual void arm_switch_at(int64_t t_us) = 0;               // call switch_due() at device time t_us
  virtual void cancel_switch() = 0;
  virtual void lock() = 0;
  virtual void unlock() = 0;
  virtual bool diag(int port, uint32_t *duty_reg, uint32_t *freq_hz) = 0;  // false: unsupported
};

struct Sink {
  virtual ~Sink() = default;
  virtual void publish_samples(const char *line) = 0;
  virtual void publish_event(const char *line) = 0;
  virtual void publish_info(const char *line) = 0;
};

namespace detail {

// Canonical unsigned decimal: digits only, no sign, no leading zero (except "0"), at most 9 digits.
inline bool parse_uint(const char *s, uint32_t *out) {
  size_t n = std::strlen(s);
  if (n == 0 || n > 9) return false;
  if (n > 1 && s[0] == '0') return false;
  uint32_t v = 0;
  for (size_t i = 0; i < n; i++) {
    if (s[i] < '0' || s[i] > '9') return false;
    v = v * 10 + static_cast<uint32_t>(s[i] - '0');
  }
  *out = v;
  return true;
}

// Plain decimal: [0-9]+ with an optional .[0-9]+, integer part canonical, within the command cap.
inline bool parse_decimal(const char *s, float *out) {
  size_t n = std::strlen(s);
  if (n == 0 || n >= MAX_COMMAND) return false;
  size_t i = 0;
  while (i < n && s[i] >= '0' && s[i] <= '9') i++;
  if (i == 0) return false;
  if (i > 1 && s[0] == '0') return false;
  if (i < n) {
    if (s[i] != '.') return false;
    size_t frac = ++i;
    while (i < n && s[i] >= '0' && s[i] <= '9') i++;
    if (i == frac || i != n) return false;
  }
  *out = std::strtof(s, nullptr);
  return true;
}

}  // namespace detail

class MeterCore {
 public:
  MeterCore(Backend &backend, Sink &sink, const char *fw, uint32_t max_duty, int sample_ms, int batch)
      : b_(backend), s_(sink) {
    size_t n = 0;
    for (const char *p = fw; p != nullptr && *p != '\0' && n < sizeof(this->fw_) - 1; p++) {
      char c = *p;
      bool ok = (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '.' ||
                c == '_' || c == '-' || c == '+';
      this->fw_[n++] = ok ? c : '_';
    }
    if (n == 0) {
      std::strcpy(this->fw_, "unknown");
    } else {
      this->fw_[n] = '\0';
    }
    this->max_ = max_duty < 1 ? 1 : (max_duty > MAX_LEVEL ? MAX_LEVEL : max_duty);
    if (cfg_valid(sample_ms, batch)) {
      this->sample_ms_ = sample_ms;
      this->batch_n_ = batch;
    }
    for (int i = 0; i < PORTS; i++) this->levels_[i] = 0;
  }

  // Startup fail-safe (MEAS-02): all four ports to 0 %, `E|fs,boot,<t>` queued, info text published.
  void boot() {
    this->failsafe("boot");
    this->s_.publish_info(this->info());
  }

  // One host command (text entity 'Meter Command'). Every refusal is an `E|err,<code>,<t>` event and
  // changes no duty.
  void command(const char *text) {
    size_t n = 0;
    while (text != nullptr && text[n] != '\0' && n <= MAX_COMMAND) n++;
    if (n == 0 || n > MAX_COMMAND) {
      this->refuse("bad_command");
      return;
    }
    char buf[MAX_COMMAND + 1];
    std::memcpy(buf, text, n);
    buf[n] = '\0';
    char *f[6];
    int nf = 0;
    for (char *p = buf;;) {
      if (nf == 6) {
        this->refuse("bad_command");
        return;
      }
      f[nf++] = p;
      char *c = std::strchr(p, ',');
      if (c == nullptr) break;
      *c = '\0';
      p = c + 1;
    }
    if (std::strlen(f[0]) != 1) {
      this->refuse("bad_command");
      return;
    }
    switch (f[0][0]) {
      case 'Q':
        this->cmd_q(f, nf);
        break;
      case 'X':
        if (nf != 1) {
          this->refuse("bad_command");
        } else {
          this->failsafe("abort");
        }
        break;
      case 'C':
        this->cmd_c(f, nf);
        break;
      case 'I':
        if (nf != 1) {
          this->refuse("bad_command");
        } else {
          this->s_.publish_info(this->info());
        }
        break;
      case 'D':
        this->cmd_d(f, nf);
        break;
      default:
        this->refuse("bad_command");
        break;
    }
  }

  // Sample tick, from the timer task: stamp device time and the four cumulative counts into one record.
  void sample_tick() {
    Guard g(this->b_);
    Rec r;
    r.t = this->b_.now_us();
    this->b_.read_counts(r.n);
    r.seq = this->seq_++;
    r.seg = this->running_ ? this->cur_seg_ : -1;
    r.k = this->running_ ? this->cur_k_ : this->idle_k_;
    uint32_t w = this->ring_w_.load(std::memory_order_relaxed);
    uint32_t rd = this->ring_r_.load(std::memory_order_acquire);
    if (w - rd >= static_cast<uint32_t>(RING)) {
      this->drops_.fetch_add(1, std::memory_order_relaxed);
      return;
    }
    this->ring_[w % RING] = r;
    this->ring_w_.store(w + 1, std::memory_order_release);
  }

  // Dwell end, from the timer task. The next segment takes effect at the planned time effect_previous +
  // dwell_previous, whenever this runs; an empty queue is the end-of-queue fail-safe (0 % on every
  // port, `E|end`). On an idle core (a fail-safe ran first) it does nothing at all.
  void switch_due() {
    Guard g(this->b_);
    if (!this->running_) return;
    if (this->b_.now_us() < this->next_switch_us_) {
      // Fired early or stale: arm the planned time again rather than lose the switch.
      this->b_.arm_switch_at(this->next_switch_us_);
      return;
    }
    if (this->fifo_n_ == 0) {
      this->idle_k_ = 0;
      for (int p = 1; p <= PORTS; p++) this->write_level(p, 0);
      int64_t t = this->b_.now_us();
      this->emit(t, "end,%d,%" PRId64, this->cur_seg_, t);
      this->running_ = false;
      this->cur_seg_ = -1;
      return;
    }
    const Seg next = this->fifo_[this->fifo_head_];
    this->fifo_head_ = (this->fifo_head_ + 1) % FIFO_DEPTH;
    this->fifo_n_--;
    this->start_segment(next.seg, next.port, next.k, next.dwell_us, this->next_switch_us_);
  }

  // Main loop: drain the sample ring into batches and the event queue, publish both in device-time order.
  void loop() {
    for (;;) {
      int64_t ev_t = 0;
      bool have_ev = this->peek_event(&ev_t);
      Rec rec;
      bool have_rec = this->peek_record(&rec);
      if (!have_ev && !have_rec) break;
      if (have_ev && (!have_rec || ev_t <= rec.t)) {
        char line[MAX_EVENT_LINE + 1];
        this->pop_event(line);
        this->flush_batch();
        this->s_.publish_event(line);
      } else {
        this->ring_r_.store(this->ring_r_.load(std::memory_order_relaxed) + 1, std::memory_order_release);
        this->batch_buf_[this->nbatch_++] = rec;
        if (this->nbatch_ >= this->batch_n_) this->flush_batch();
      }
    }
  }

  // Fail-safe: cancel the switch, all four ports to the idle level in order 1..4, then stamp the event.
  // The level follows who asked: the board's own fail-safes (boot, disconnect) idle at 0 %; the host's
  // stop `X` (reason abort, also used when the backend never started) holds 100 %, so the preflight
  // hold carries on into segment 0 (measure.EntryDuty).
  void failsafe(const char *reason) {
    const char *r = "abort";
    if (reason != nullptr && std::strcmp(reason, "boot") == 0) r = "boot";
    if (reason != nullptr && std::strcmp(reason, "disconnect") == 0) r = "disconnect";
    Guard g(this->b_);
    this->b_.cancel_switch();
    this->fifo_n_ = 0;
    this->fifo_head_ = 0;
    this->running_ = false;
    this->cur_seg_ = -1;
    this->idle_k_ = std::strcmp(r, "abort") == 0 ? this->max_ : 0;
    for (int p = 1; p <= PORTS; p++) this->write_level(p, this->idle_k_);
    int64_t t = this->b_.now_us();
    this->fs_reason_ = r;
    this->fs_t_ = t;
    this->emit(t, "fs,%s,%" PRId64, r, t);
  }

  const char *info() const {
    std::snprintf(this->info_, sizeof(this->info_),
                  "proto=%d;fw=%s;sample_ms=%d;batch=%d;ports=%d;max_duty=%" PRIu32 ";fs=%s@%" PRId64
                  ";drops=%" PRIu32,
                  PROTO, this->fw_, this->sample_ms_, this->batch_n_, PORTS, this->max_, this->fs_reason_,
                  this->fs_t_, this->drops_.load(std::memory_order_relaxed));
    return this->info_;
  }

  int sample_ms() const { return this->sample_ms_; }
  int batch() const { return this->batch_n_; }
  uint32_t drops() const { return this->drops_.load(std::memory_order_relaxed); }

 private:
  struct Guard {
    Backend &b;
    explicit Guard(Backend &backend) : b(backend) { b.lock(); }
    ~Guard() { b.unlock(); }
    Guard(const Guard &) = delete;
    Guard &operator=(const Guard &) = delete;
  };
  struct Rec {
    uint32_t seq = 0;
    int64_t t = 0;
    int seg = -1;
    uint32_t k = 0;
    int64_t n[PORTS] = {0, 0, 0, 0};
  };
  struct Seg {
    int seg = 0;
    int port = 1;
    uint32_t k = 0;
    int64_t dwell_us = 0;
  };
  struct EventSlot {
    int64_t t = 0;
    char text[MAX_EVENT_LINE + 1] = {0};
  };

  static bool cfg_valid(int sample_ms, int batch) {
    return sample_ms >= 10 && sample_ms <= 1000 && sample_ms % 10 == 0 && batch >= 1 && batch <= MAX_BATCH &&
           sample_ms * batch <= 2000;
  }

  // Lock held. Queue "E|" + the formatted body; a full queue drops the newest event.
#if defined(__GNUC__)
  __attribute__((format(printf, 3, 4)))
#endif
  void emit(int64_t t, const char *fmt, ...) {
    if (this->ev_count_ >= EVENTS) return;
    EventSlot &e = this->events_[(this->ev_head_ + this->ev_count_) % EVENTS];
    e.t = t;
    e.text[0] = 'E';
    e.text[1] = '|';
    va_list ap;
    va_start(ap, fmt);
    std::vsnprintf(e.text + 2, sizeof(e.text) - 2, fmt, ap);
    va_end(ap);
    this->ev_count_++;
  }

  void refuse(const char *code) {
    Guard g(this->b_);
    int64_t t = this->b_.now_us();
    this->emit(t, "err,%s,%" PRId64, code, t);
  }

  // Lock held.
  void write_level(int port, uint32_t k) {
    this->b_.set_level(port, k, this->max_);
    this->levels_[port - 1] = k;
  }

  // Q,<seg>,<port>,<duty>,<dwell_ms>
  void cmd_q(char **f, int nf) {
    uint32_t seg = 0, port = 0, dwell = 0;
    float duty = 0.0f;
    if (nf != 5 || !detail::parse_uint(f[1], &seg) || !detail::parse_uint(f[2], &port) ||
        !detail::parse_decimal(f[3], &duty) || !detail::parse_uint(f[4], &dwell)) {
      this->refuse("bad_command");
      return;
    }
    if (seg > static_cast<uint32_t>(MAX_SEG)) {
      this->refuse("out_of_range");
      return;
    }
    if (port < 1 || port > static_cast<uint32_t>(PORTS)) {
      this->refuse("bad_port");
      return;
    }
    if (duty > 1.0f || dwell < 10 || dwell > 600000) {
      this->refuse("out_of_range");
      return;
    }
    uint32_t k = quantise(duty, this->max_);
    int64_t dwell_us = static_cast<int64_t>(dwell) * 1000;
    Guard g(this->b_);
    if (!this->running_) {
      this->start_segment(static_cast<int>(seg), static_cast<int>(port), k, dwell_us, 0);
      return;
    }
    if (this->fifo_n_ >= FIFO_DEPTH) {
      int64_t t = this->b_.now_us();
      this->emit(t, "err,queue_full,%" PRId64, t);
      return;
    }
    this->fifo_[(this->fifo_head_ + this->fifo_n_) % FIFO_DEPTH] = {static_cast<int>(seg), static_cast<int>(port), k,
                                                                      dwell_us};
    this->fifo_n_++;
  }

  // C,<sample_ms>,<batch>: only while idle. The backend follows sample_ms() to retime its sampler.
  void cmd_c(char **f, int nf) {
    uint32_t ms = 0, batch = 0;
    if (nf != 3 || !detail::parse_uint(f[1], &ms) || !detail::parse_uint(f[2], &batch)) {
      this->refuse("bad_command");
      return;
    }
    if (ms > 1000 || batch > static_cast<uint32_t>(MAX_BATCH) ||
        !cfg_valid(static_cast<int>(ms), static_cast<int>(batch))) {
      this->refuse("out_of_range");
      return;
    }
    {
      Guard g(this->b_);
      if (this->running_) {
        int64_t t = this->b_.now_us();
        this->emit(t, "err,busy,%" PRId64, t);
        return;
      }
      this->sample_ms_ = static_cast<int>(ms);
      this->batch_n_ = static_cast<int>(batch);
      int64_t t = this->b_.now_us();
      this->emit(t, "cfg,%d,%d,%" PRId64, this->sample_ms_, this->batch_n_, t);
    }
    this->s_.publish_info(this->info());
  }

  // D,<port>: read-back of the output register (C6 backend only).
  void cmd_d(char **f, int nf) {
    uint32_t port = 0;
    if (nf != 2 || !detail::parse_uint(f[1], &port)) {
      this->refuse("bad_command");
      return;
    }
    if (port < 1 || port > static_cast<uint32_t>(PORTS)) {
      this->refuse("bad_port");
      return;
    }
    uint32_t reg = 0, freq = 0;
    if (!this->b_.diag(static_cast<int>(port), &reg, &freq)) {
      this->refuse("bad_command");
      return;
    }
    Guard g(this->b_);
    int64_t t = this->b_.now_us();
    this->emit(t, "ledc,%d,%" PRIu32 ",%" PRIu32 ",%" PRId64, static_cast<int>(port), reg, freq, t);
  }

  // Lock held. Writes the segment's port at k and every other port at max, stamps the effect time
  // after the writes, publishes the go event and arms the next switch for planned_effect + dwell.
  // planned_effect_us is the time this switch was armed for (so a late callback never accumulates);
  // an idle start passes 0 and the stamp is the effect time.
  void start_segment(int seg, int port, uint32_t k, int64_t dwell_us, int64_t planned_effect_us) {
    for (int p = 1; p <= PORTS; p++) {
      uint32_t want = p == port ? k : this->max_;
      if (this->levels_[p - 1] != want) this->write_level(p, want);
    }
    int64_t t = this->b_.now_us();
    this->running_ = true;
    this->cur_seg_ = seg;
    this->cur_port_ = port;
    this->cur_k_ = k;
    this->next_switch_us_ = (planned_effect_us > 0 ? planned_effect_us : t) + dwell_us;
    this->emit(t, "go,%d,%" PRId64 ",%d,%" PRIu32 ",%" PRIu32, seg, t, port, k, this->max_);
    this->b_.arm_switch_at(this->next_switch_us_);
  }

  bool peek_event(int64_t *t) {
    Guard g(this->b_);
    if (this->ev_count_ == 0) return false;
    *t = this->events_[this->ev_head_].t;
    return true;
  }

  void pop_event(char *line) {
    Guard g(this->b_);
    std::memcpy(line, this->events_[this->ev_head_].text, MAX_EVENT_LINE + 1);
    this->ev_head_ = (this->ev_head_ + 1) % EVENTS;
    this->ev_count_--;
  }

  bool peek_record(Rec *r) {
    uint32_t rd = this->ring_r_.load(std::memory_order_relaxed);
    if (rd == this->ring_w_.load(std::memory_order_acquire)) return false;
    *r = this->ring_[rd % RING];
    return true;
  }

  // Publishes the batch buffer as S lines; a line never exceeds MAX_SAMPLES_LINE.
  void flush_batch() {
    int i = 0;
    while (i < this->nbatch_) {
      char line[MAX_SAMPLES_LINE + 1];
      size_t len = 0;
      line[len++] = 'S';
      int first = i;
      while (i < this->nbatch_) {
        const Rec &r = this->batch_buf_[i];
        char rec[160];
        int n = std::snprintf(rec, sizeof(rec),
                              "|%" PRIu32 ",%" PRId64 ",%d,%" PRIu32 ",%" PRId64 ",%" PRId64 ",%" PRId64
                              ",%" PRId64,
                              r.seq, r.t, r.seg, r.k, r.n[0], r.n[1], r.n[2], r.n[3]);
        if (n < 0 || static_cast<size_t>(n) >= sizeof(rec)) {
          i++;
          continue;
        }
        if (len + static_cast<size_t>(n) > MAX_SAMPLES_LINE) {
          if (i == first) i++;  // cannot happen: one record is far below the cap
          break;
        }
        std::memcpy(line + len, rec, static_cast<size_t>(n));
        len += static_cast<size_t>(n);
        i++;
      }
      line[len] = '\0';
      if (len > 1) this->s_.publish_samples(line);
    }
    this->nbatch_ = 0;
  }

  Backend &b_;
  Sink &s_;
  char fw_[33] = {0};
  uint32_t max_ = 1;
  uint32_t idle_k_ = 0;  // level of every port while no segment runs (k of seg -1 records); lock held
  int sample_ms_ = 100;
  int batch_n_ = 5;

  // Guarded by the backend lock.
  bool running_ = false;
  int cur_seg_ = -1;
  int cur_port_ = 0;
  uint32_t cur_k_ = 0;
  int64_t next_switch_us_ = 0;  // planned effect time of the next segment
  Seg fifo_[FIFO_DEPTH];
  int fifo_head_ = 0;
  int fifo_n_ = 0;
  uint32_t levels_[PORTS] = {0, 0, 0, 0};
  uint32_t seq_ = 1;
  EventSlot events_[EVENTS];
  int ev_head_ = 0;
  int ev_count_ = 0;
  const char *fs_reason_ = "none";
  int64_t fs_t_ = 0;

  // Sample ring: producer sample_tick(), consumer loop().
  Rec ring_[RING];
  std::atomic<uint32_t> ring_w_{0};
  std::atomic<uint32_t> ring_r_{0};
  std::atomic<uint32_t> drops_{0};

  // Main loop only.
  Rec batch_buf_[MAX_BATCH];
  int nbatch_ = 0;
  mutable char info_[MAX_INFO + 1] = {0};
};

}  // namespace esphome::fan_meter::core
