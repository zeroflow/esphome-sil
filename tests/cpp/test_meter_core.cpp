// Host test of the measuring firmware's portable core (MEAS-02, MEAS-03): sequencer, sample batcher,
// line formatter and fail-safe of analyze/firmware/components/fan_meter/meter_core.h, driven through
// a stub Backend with a manual clock and a recording Sink. Time is the stub clock; the test never
// sleeps, and alarm(20) kills the process if the core ever blocks.
//
// Reads analyze/firmware/vectors/meter_lines.tsv (path in argv[1]), the same file the Go test
// internal/analyze/meterline/meterline_test.go reads. This file must never live under
// analyze/firmware/components: ESPHome compiles every .cpp it finds there.
//
// Build and run: make test-cpp (host g++), make test-cpp-image (image gcc).
#include "meter_core.h"

#include <unistd.h>

#include <charconv>
#include <csignal>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <fstream>
#include <map>
#include <string>
#include <vector>

namespace core = esphome::fan_meter::core;

namespace {

int g_passed = 0;
int g_failed = 0;

void check(bool ok, const std::string &name, const std::string &why) {
  if (ok) {
    g_passed++;
  } else {
    g_failed++;
    std::printf("FAIL %s: %s\n", name.c_str(), why.c_str());
  }
}

std::vector<std::string> split(const std::string &s, char sep) {
  std::vector<std::string> out;
  size_t start = 0;
  for (;;) {
    size_t p = s.find(sep, start);
    if (p == std::string::npos) {
      out.push_back(s.substr(start));
      return out;
    }
    out.push_back(s.substr(start, p - start));
    start = p + 1;
  }
}

// %HH -> byte. Returns false on a malformed escape.
bool unescape_pct(const std::string &in, std::string &out) {
  out.clear();
  for (size_t i = 0; i < in.size(); i++) {
    if (in[i] != '%') {
      out += in[i];
      continue;
    }
    if (i + 2 >= in.size()) return false;
    unsigned v = 0;
    auto r = std::from_chars(in.data() + i + 1, in.data() + i + 3, v, 16);
    if (r.ec != std::errc() || r.ptr != in.data() + i + 3) return false;
    out += static_cast<char>(v);
    i += 2;
  }
  return true;
}

struct Row {
  std::string name, kind, line, expect;
};

std::vector<Row> g_rows;

const Row *find_row(const std::string &name) {
  for (const auto &r : g_rows)
    if (r.name == name) return &r;
  return nullptr;
}

// The line of a named vector row; a missing row is a failed check and an empty line.
std::string row_line(const std::string &name) {
  const Row *r = find_row(name);
  check(r != nullptr, "row_" + name, "no such row in the vectors file");
  return r != nullptr ? r->line : std::string();
}

bool load_vectors(const char *path) {
  std::ifstream in(path);
  if (!in) {
    std::fprintf(stderr, "cannot open %s\n", path);
    return false;
  }
  std::string raw;
  int lineno = 0;
  std::map<std::string, bool> seen;
  while (std::getline(in, raw)) {
    lineno++;
    if (raw.empty() || raw[0] == '#') continue;
    auto cols = split(raw, '\t');
    if (cols.size() != 4) {
      check(false, "line " + std::to_string(lineno), "want 4 tab-separated columns, got " + std::to_string(cols.size()));
      continue;
    }
    Row r{cols[0], cols[1], "", cols[3]};
    if (!unescape_pct(cols[2], r.line)) {
      check(false, r.name, "bad %-escape in line column");
      continue;
    }
    if (seen[r.name]) {
      check(false, r.name, "duplicate row name");
      continue;
    }
    seen[r.name] = true;
    // "bad" rows are device lines only the host parses (the Go test runs them); the core never reads them.
    if (r.kind != "sample" && r.kind != "event" && r.kind != "info" && r.kind != "cmd_ok" && r.kind != "cmd_bad" &&
        r.kind != "bad") {
      check(false, r.name, "unknown row kind '" + r.kind + "'");
      continue;
    }
    g_rows.push_back(r);
  }
  return !g_rows.empty();
}

// Stub backend: a manual clock, recorded outputs and arms, settable counts, lock discipline checks.
struct StubBackend : core::Backend {
  struct Set {
    int port;
    uint32_t k, max;
  };
  int64_t now = 0;
  int64_t step_per_write = 0;  // the clock advances by this after every set_level
  std::vector<Set> sets;
  std::vector<int64_t> set_t;  // device time of every set_level
  std::vector<int64_t> arms;
  int cancels = 0;
  int64_t counts[core::PORTS] = {0, 0, 0, 0};
  bool locked = false;
  int lock_errors = 0;       // nested lock, unlock without lock
  int unlocked_writes = 0;   // set_level / arm / cancel outside the lock
  bool diag_ok = true;

  int64_t now_us() override { return this->now; }
  void set_level(int port, uint32_t k, uint32_t max) override {
    if (!this->locked) this->unlocked_writes++;
    this->sets.push_back({port, k, max});
    this->set_t.push_back(this->now);
    this->now += this->step_per_write;
  }
  void read_counts(int64_t out[core::PORTS]) override {
    for (int i = 0; i < core::PORTS; i++) out[i] = this->counts[i];
  }
  void arm_switch_at(int64_t t_us) override {
    if (!this->locked) this->unlocked_writes++;
    this->arms.push_back(t_us);
  }
  void cancel_switch() override {
    if (!this->locked) this->unlocked_writes++;
    this->cancels++;
  }
  void lock() override {
    if (this->locked) this->lock_errors++;
    this->locked = true;
  }
  void unlock() override {
    if (!this->locked) this->lock_errors++;
    this->locked = false;
  }
  bool diag(int port, uint32_t *duty_reg, uint32_t *freq_hz) override {
    if (!this->diag_ok) return false;
    *duty_reg = 1000u + static_cast<uint32_t>(port);
    *freq_hz = 25000;
    return true;
  }
};

struct RecSink : core::Sink {
  std::vector<std::string> samples, events, infos;
  void publish_samples(const char *line) override { this->samples.emplace_back(line); }
  void publish_event(const char *line) override { this->events.emplace_back(line); }
  void publish_info(const char *line) override { this->infos.emplace_back(line); }
};

constexpr uint32_t MAXD = 2047;

// A booted core on a fresh stub at t = 0 (the boot fail-safe event is published by the first loop()).
struct Rig {
  StubBackend be;
  RecSink sink;
  core::MeterCore core;
  explicit Rig(int sample_ms = 100, int batch = 5) : core(be, sink, "meter-0.1", MAXD, sample_ms, batch) {
    core.boot();
  }
};

std::string join_events(const std::vector<std::string> &v) {
  std::string s;
  for (const auto &e : v) s += (s.empty() ? "" : " ") + e;
  return s;
}

// Tracer path: Q,0,1,0.5,1000 on an idle core becomes set_level(1, 1024, 2047), an arm at 1000000, a
// go event and, five sample ticks later, one batched S line.
void test_path() {
  Rig r;
  r.core.command("Q,0,1,0.5,1000");
  bool wrote = false;
  for (const auto &s : r.be.sets)
    if (s.port == 1 && s.k == 1024 && s.max == MAXD) wrote = true;
  check(wrote, "path_set_level", "no set_level(1, 1024, 2047) after Q,0,1,0.5,1000");
  check(r.be.arms.size() == 1 && r.be.arms[0] == 1000000, "path_arm",
        "arms = " + std::to_string(r.be.arms.size()) + " (want one at 1000000)");
  for (int i = 1; i <= 5; i++) {
    r.be.now = i * 100000;
    r.be.counts[0] = i * 12;
    r.core.sample_tick();
  }
  r.core.loop();
  check(r.sink.samples.size() == 1, "path_one_line", "published " + std::to_string(r.sink.samples.size()) + " S lines");
  std::string want = "S";
  for (int i = 1; i <= 5; i++) {
    char b[96];
    std::snprintf(b, sizeof(b), "|%d,%d,0,1024,%d,0,0,0", i, i * 100000, i * 12);
    want += b;
  }
  check(!r.sink.samples.empty() && r.sink.samples[0] == want, "path_line",
        "S line = " + (r.sink.samples.empty() ? std::string("none") : r.sink.samples[0]) + ", want " + want);
  check(r.sink.events.size() == 2 && r.sink.events[0] == "E|fs,boot,0" && r.sink.events[1] == row_line("event_go"),
        "path_events", "events = " + join_events(r.sink.events));
  check(r.be.lock_errors == 0 && r.be.unlocked_writes == 0 && !r.be.locked, "path_lock_discipline",
        "lock_errors=" + std::to_string(r.be.lock_errors) + " unlocked_writes=" + std::to_string(r.be.unlocked_writes));
}

// The sample row of the vectors file is what the core publishes for two records of that stimulus.
void test_sample_vector() {
  Rig r(100, 2);
  r.core.command("Q,0,1,0.5,1000");
  for (int i = 1; i <= 2; i++) {
    r.be.now = i * 100000;
    r.be.counts[0] = i * 12;
    r.core.sample_tick();
  }
  r.core.loop();
  check(r.sink.samples.size() == 1 && r.sink.samples[0] == row_line("sample_two_records"), "vector_sample_line",
        "S line = " + (r.sink.samples.empty() ? std::string("none") : r.sink.samples[0]));
}

// Every cmd_ok row is accepted by an idle booted core; every cmd_bad row is refused with its code.
void test_command_vectors() {
  int ok_rows = 0, bad_rows = 0;
  for (const auto &row : g_rows) {
    if (row.kind != "cmd_ok" && row.kind != "cmd_bad") continue;
    Rig r;
    r.core.loop();
    r.sink.events.clear();
    std::string code;
    if (row.kind == "cmd_bad") {
      auto parts = split(row.expect, ';');
      code = parts[0];
      for (size_t i = 1; i < parts.size(); i++) {
        if (parts[i].rfind("after=", 0) != 0) continue;
        for (const auto &c : split(parts[i].substr(6), '|')) r.core.command(c.c_str());
      }
      r.core.loop();
      r.sink.events.clear();
    }
    size_t sets_before = r.be.sets.size();
    r.core.command(row.line.c_str());
    r.core.loop();
    bool err = !r.sink.events.empty() && r.sink.events.back().rfind("E|err,", 0) == 0;
    if (row.kind == "cmd_ok") {
      ok_rows++;
      check(!err, "cmd_ok_" + row.name, "refused: " + join_events(r.sink.events));
    } else {
      bad_rows++;
      std::string want = "E|err," + code + ",0";
      check(err && r.sink.events.back() == want, "cmd_bad_" + row.name,
            "events = " + join_events(r.sink.events) + ", want " + want);
      check(r.be.sets.size() == sets_before, "cmd_bad_no_duty_" + row.name, "a refused command wrote a duty");
    }
  }
  check(ok_rows > 0 && bad_rows > 0, "command_vectors_present", "no cmd_ok/cmd_bad rows");
}


bool lock_clean(const Rig &r) { return r.be.lock_errors == 0 && r.be.unlocked_writes == 0 && !r.be.locked; }

void check_lock(const Rig &r, const std::string &name) {
  check(lock_clean(r), name + "_lock_discipline",
        "lock_errors=" + std::to_string(r.be.lock_errors) + " unlocked_writes=" + std::to_string(r.be.unlocked_writes));
}

// The last n set_level calls as "port:k" text.
std::string last_sets(const Rig &r, size_t n) {
  std::string s;
  size_t from = r.be.sets.size() > n ? r.be.sets.size() - n : 0;
  for (size_t i = from; i < r.be.sets.size(); i++)
    s += (s.empty() ? "" : " ") + std::to_string(r.be.sets[i].port) + ":" + std::to_string(r.be.sets[i].k);
  return s;
}

bool no_err(const Rig &r) {
  for (const auto &e : r.sink.events)
    if (e.rfind("E|err,", 0) == 0) return false;
  return true;
}

// Never-commanded core: 0 % on every port, sample records with seg -1 and k = 0.
void test_never_commanded() {
  Rig r(100, 1);
  bool all_zero = r.be.sets.size() == 4;
  for (size_t i = 0; i < r.be.sets.size() && i < 4; i++)
    if (r.be.sets[i].port != static_cast<int>(i) + 1 || r.be.sets[i].k != 0) all_zero = false;
  check(all_zero, "empty_core_holds_0", "boot writes: " + last_sets(r, 8) + ", want 1:0 2:0 3:0 4:0");
  r.be.now = 100000;
  r.core.sample_tick();
  r.core.loop();
  check(r.sink.samples.size() == 1 && r.sink.samples[0] == "S|1,100000,-1,0,0,0,0,0", "empty_core_records_seg_minus_one",
        "S line = " + (r.sink.samples.empty() ? std::string("none") : r.sink.samples[0]));
  check_lock(r, "empty_core");
}

// FIFO of four behind the running segment: the sixth command is queue_full and changes nothing; the
// five accepted segments then run in order.
void test_queue_full() {
  Rig r;
  for (int i = 0; i < 5; i++) {
    char c[40];
    std::snprintf(c, sizeof(c), "Q,%d,1,0.5,1000", i);
    r.core.command(c);
  }
  r.core.loop();
  check(no_err(r), "queue_full_accepts_four_queued", "events = " + join_events(r.sink.events));
  size_t sets_before = r.be.sets.size();
  r.sink.events.clear();
  r.core.command("Q,5,1,0.5,1000");
  r.core.loop();
  check(r.sink.events.size() == 1 && r.sink.events[0] == row_line("event_err_queue_full"), "queue_full",
        "events = " + join_events(r.sink.events));
  check(r.be.sets.size() == sets_before && r.be.arms.size() == 1, "queue_full_changes_nothing",
        "sets " + std::to_string(sets_before) + "->" + std::to_string(r.be.sets.size()) + ", arms " +
            std::to_string(r.be.arms.size()));
  r.sink.events.clear();
  for (int i = 1; i <= 5; i++) {
    r.be.now = i * 1000000;
    r.core.switch_due();
  }
  r.core.loop();
  std::string want = "E|go,1,1000000,1,1024,2047 E|go,2,2000000,1,1024,2047 E|go,3,3000000,1,1024,2047 "
                     "E|go,4,4000000,1,1024,2047 E|end,4,5000000";
  check(join_events(r.sink.events) == want, "queue_runs_in_order", "events = " + join_events(r.sink.events));
  check_lock(r, "queue_full");
}

// Segment 1 takes effect at effect_0 + dwell_0 even when switch_due runs 7 ms late, and the next arm
// target is planned from the planned time, never from the late callback.
void test_late_switch_and_end() {
  Rig r(100, 1);
  r.core.command("Q,0,1,0.5,1000");
  r.core.command("Q,1,2,0.25,500");
  r.be.now = 1007000;  // 7 ms late
  r.core.switch_due();
  r.core.loop();
  bool go_late = !r.sink.events.empty() && r.sink.events.back() == row_line("event_go_late");
  check(go_late, "late_switch_go_event", "events = " + join_events(r.sink.events));
  check(r.be.arms.size() == 2 && r.be.arms[0] == 1000000 && r.be.arms[1] == 1500000, "late_switch_no_drift",
        "arms = " + std::to_string(r.be.arms.size()) + " second " +
            (r.be.arms.size() > 1 ? std::to_string(r.be.arms[1]) : std::string("none")) + ", want 1500000");
  check(last_sets(r, 2) == "1:2047 2:512", "late_switch_writes", "last sets = " + last_sets(r, 2));
  // The first record after the switch carries the new applied k and segment (record_applied_k).
  r.be.now = 1100000;
  r.core.sample_tick();
  r.core.loop();
  check(!r.sink.samples.empty() && r.sink.samples.back() == "S|1,1100000,1,512,0,0,0,0", "record_applied_k",
        "S line = " + (r.sink.samples.empty() ? std::string("none") : r.sink.samples.back()));
  // End of queue: end event, all four ports to 0 in order, later records seg -1 / k 0.
  r.sink.events.clear();
  r.be.now = 1500000;
  r.core.switch_due();
  r.core.loop();
  check(r.sink.events.size() == 1 && r.sink.events[0] == row_line("event_end"), "end_of_queue",
        "events = " + join_events(r.sink.events));
  check(last_sets(r, 4) == "1:0 2:0 3:0 4:0", "end_of_queue_0_percent", "last sets = " + last_sets(r, 4));
  r.be.now = 1600000;
  r.core.sample_tick();
  r.core.loop();
  check(!r.sink.samples.empty() && r.sink.samples.back() == "S|2,1600000,-1,0,0,0,0,0", "end_of_queue_records",
        "S line = " + (r.sink.samples.empty() ? std::string("none") : r.sink.samples.back()));
  size_t arms = r.be.arms.size();
  r.core.switch_due();  // a stray switch on an idle core
  r.core.loop();
  check(r.be.arms.size() == arms && r.sink.events.size() == 1, "idle_switch_is_silent", "arms or events changed");
  // X after the plan ran out: the host's stop holds 100 % on all four, and idle records carry k max.
  r.be.now = 1700000;
  r.core.command("X");
  check(last_sets(r, 4) == "1:2047 2:2047 3:2047 4:2047", "abort_after_plan_100_percent",
        "last sets = " + last_sets(r, 4));
  r.be.now = 1800000;
  r.core.sample_tick();
  r.core.loop();
  check(!r.sink.samples.empty() && r.sink.samples.back() == "S|3,1800000,-1,2047,0,0,0,0", "abort_after_plan_records",
        "S line = " + (r.sink.samples.empty() ? std::string("none") : r.sink.samples.back()));
  check_lock(r, "late_switch");
}

// X while a segment runs: switch cancelled, FIFO cleared, ports 1..4 at max in order, fs stamped after
// the last write. A switch_due arriving afterwards (the race) writes and publishes nothing.
void test_abort() {
  Rig r;
  r.core.command("Q,0,1,0.5,1000");
  r.core.command("Q,1,2,0.25,500");
  r.be.now = 300000;
  int cancels_before = r.be.cancels;
  r.core.command("X");
  check(r.be.cancels == cancels_before + 1, "abort_cancels_switch",
        "cancel_switch called " + std::to_string(r.be.cancels - cancels_before) + " times by X");
  check(last_sets(r, 4) == "1:2047 2:2047 3:2047 4:2047", "abort_100_percent", "last sets = " + last_sets(r, 4));
  r.be.now = 1000000;  // the due switch of segment 1 meets the abort
  size_t sets = r.be.sets.size(), arms = r.be.arms.size();
  r.core.switch_due();
  r.core.loop();
  check(r.be.sets.size() == sets && r.be.arms.size() == arms, "abort_wins_over_due_switch",
        "the late switch wrote or armed after the abort");
  std::string ev = join_events(r.sink.events);
  check(ev == row_line("event_fs_boot") + " " + row_line("event_go") + " E|fs,abort,300000", "abort_event_sequence",
        "events = " + ev);
  check(r.sink.events.size() == 3 && r.sink.events[2] == row_line("event_fs_abort"), "abort_event_row",
        "events = " + ev);
  // Ordering: with a clock that ticks per write, the fs event is stamped after the last write.
  Rig o;
  o.core.command("Q,0,1,0.5,1000");
  o.be.now = 300000;
  o.be.step_per_write = 10;
  o.be.sets.clear();
  o.be.set_t.clear();
  o.core.failsafe("abort");
  o.core.loop();
  bool ordered = o.be.sets.size() == 4 && o.be.set_t.size() == 4;
  for (size_t i = 0; ordered && i < 4; i++)
    if (o.be.sets[i].port != static_cast<int>(i) + 1 || (i > 0 && o.be.set_t[i] <= o.be.set_t[i - 1])) ordered = false;
  check(ordered && o.sink.events.back() == "E|fs,abort,300040", "fs_stamped_after_last_write",
        "events = " + join_events(o.sink.events) + ", writes " + std::to_string(o.be.sets.size()));
  // A new Q after the abort starts cleanly: no leftover queue.
  r.sink.events.clear();
  r.be.now = 2000000;
  r.core.command("Q,7,3,1,100");
  r.core.loop();
  check(r.sink.events.size() == 1 && r.sink.events[0] == "E|go,7,2000000,3,2047,2047", "restart_after_abort",
        "events = " + join_events(r.sink.events));
  check_lock(r, "abort");
  check_lock(o, "abort_order");
}

void test_disconnect_and_boot() {
  Rig r;
  check(r.sink.infos.size() == 1 && r.sink.infos[0] == row_line("info_boot") && std::string(r.core.info()) == row_line("info_boot"),
        "boot_info", "info = " + (r.sink.infos.empty() ? std::string("none") : r.sink.infos[0]));
  r.core.loop();
  check(r.sink.events.size() == 1 && r.sink.events[0] == row_line("event_fs_boot"), "boot_fs_event",
        "events = " + join_events(r.sink.events));
  r.core.command("Q,0,1,0.5,1000");
  r.core.command("Q,1,2,0.25,500");
  r.be.now = 450000;
  r.core.failsafe("disconnect");
  r.core.loop();
  check(r.sink.events.back() == row_line("event_fs_disconnect"), "disconnect",
        "events = " + join_events(r.sink.events));
  check(std::string(r.core.info()) == row_line("info_disconnect"), "disconnect_info", std::string("info = ") + r.core.info());
  check(last_sets(r, 4) == "1:0 2:0 3:0 4:0" && r.be.cancels == 2, "disconnect_0_percent",
        "last sets = " + last_sets(r, 4) + ", cancels " + std::to_string(r.be.cancels));
  size_t sets = r.be.sets.size();
  r.be.now = 1000000;
  r.core.switch_due();
  check(r.be.sets.size() == sets, "disconnect_clears_queue", "a queued segment ran after the disconnect");
  check_lock(r, "disconnect");
}

void test_cfg() {
  Rig r;
  r.core.loop();
  r.sink.events.clear();
  r.core.command("C,50,10");
  r.core.loop();
  check(r.core.sample_ms() == 50 && r.core.batch() == 10, "cfg_applies", "sample_ms/batch not applied");
  check(r.sink.events.size() == 1 && r.sink.events[0] == row_line("event_cfg"), "cfg_idle_only",
        "events = " + join_events(r.sink.events));
  check(r.sink.infos.size() == 2 && r.sink.infos.back().find("sample_ms=50;batch=10;") != std::string::npos, "cfg_info",
        "info = " + r.sink.infos.back());
  r.core.command("Q,0,1,0.5,1000");
  r.core.loop();
  r.sink.events.clear();
  r.core.command("C,100,5");
  r.core.loop();
  check(r.sink.events.size() == 1 && r.sink.events[0] == row_line("event_err_busy") && r.core.sample_ms() == 50,
        "cfg_busy_while_running", "events = " + join_events(r.sink.events));
  Rig q;
  q.core.command("C,15,5");
  q.core.command("C,100,0");
  q.core.command("C,1000,10");
  q.core.loop();
  check(q.core.sample_ms() == 100 && q.core.batch() == 5 && q.sink.events.size() == 4 &&
            q.sink.events[1] == row_line("event_err_out_of_range"),
        "cfg_out_of_range", "events = " + join_events(q.sink.events));
  check_lock(r, "cfg");
}

// Refusals: every refusal code appears in the vectors, an over-long command and a null pointer are refused,
// the longest legal command (64 bytes) is accepted.
void test_refusals() {
  std::map<std::string, int> codes;
  for (const auto &row : g_rows)
    if (row.kind == "cmd_bad") codes[split(row.expect, ';')[0]]++;
  bool all = true;
  for (const char *c : {"bad_command", "bad_port", "out_of_range", "queue_full", "busy"})
    if (codes[c] == 0) all = false;
  check(all, "refusals", "the vectors lack a cmd_bad row for some error code");
  Rig r;
  r.core.loop();
  r.sink.events.clear();
  r.core.command(nullptr);
  r.core.command("");
  r.core.loop();
  check(r.sink.events.size() == 2 && r.sink.events[0] == row_line("event_err_bad_command") &&
            r.sink.events[1] == row_line("event_err_bad_command"),
        "refuses_null_and_empty", "events = " + join_events(r.sink.events));
  // The longest legal Q is a 64-byte line; the Go formatter never writes one (shortest float64 text), so it is built here.
  std::string longest = "Q,0,1,0.";
  longest.append(core::MAX_COMMAND - longest.size() - std::strlen(",1000"), '5');
  longest += ",1000";
  r.sink.events.clear();
  r.core.command(longest.c_str());
  r.core.loop();
  check(longest.size() == core::MAX_COMMAND && no_err(r) && r.sink.events.size() == 1,
        "accepts_64_byte_command", "events = " + join_events(r.sink.events));
  check_lock(r, "refusals");
}

// 70 ticks without loop(): the ring (64) drops the newest records, seq still advances, drops counts them,
// and the published lines show the hole in seq.
void test_ring_overflow() {
  Rig r(100, 1);
  for (int i = 1; i <= 70; i++) {
    r.be.now = i * 100000;
    r.core.sample_tick();
  }
  check(r.core.drops() == 6, "ring_overflow_drops", "drops = " + std::to_string(r.core.drops()));
  check(std::string(r.core.info()) == row_line("info_drops"), "ring_overflow_info", std::string("info = ") + r.core.info());
  r.core.loop();
  r.be.now = 7100000;
  r.core.sample_tick();
  r.core.loop();
  bool hole = r.sink.samples.size() == 65 && r.sink.samples[63].rfind("S|64,", 0) == 0 &&
              r.sink.samples[64].rfind("S|71,", 0) == 0;
  check(hole, "ring_overflow_hole", "published " + std::to_string(r.sink.samples.size()) + " lines");
  check_lock(r, "ring_overflow");
}

// A long batch never makes an S line over its cap, and events keep device-time order with samples.
void test_line_cap_and_order() {
  Rig r(10, 10);
  r.core.command("Q,0,1,0.5,1000");
  for (int i = 1; i <= 10; i++) {
    r.be.now = 9000000000000LL + i * 10000;
    for (int p = 0; p < core::PORTS; p++) r.be.counts[p] = 9000000000000000000LL + i;
    r.core.sample_tick();
  }
  r.core.loop();
  bool capped = !r.sink.samples.empty();
  size_t records = 0;
  for (const auto &l : r.sink.samples) {
    if (l.size() > core::MAX_SAMPLES_LINE) capped = false;
    for (char c : l)
      if (c == '|') records++;
  }
  check(capped && records == 10 && r.sink.samples.size() >= 2, "sample_line_cap",
        "lines " + std::to_string(r.sink.samples.size()) + " records " + std::to_string(records));
  // An event stamped between two records flushes the partial batch first.
  Rig o(100, 5);
  o.core.loop();
  o.sink.events.clear();
  o.be.now = 100000;
  o.core.sample_tick();
  o.be.now = 150000;
  o.core.command("Q,9,1,0.5,1000");
  o.be.now = 200000;
  o.core.sample_tick();
  o.core.loop();
  std::vector<std::string> got;
  got.insert(got.end(), o.sink.samples.begin(), o.sink.samples.end());
  bool order = o.sink.samples.size() == 1 && o.sink.events.size() == 1 && o.sink.samples[0] == "S|1,100000,-1,0,0,0,0,0";
  check(order, "device_time_order", "samples " + std::to_string(o.sink.samples.size()) + " events " + join_events(o.sink.events));
  o.core.loop();
  o.core.sample_tick();
  check_lock(o, "order");
}

void test_diag_and_info() {
  Rig r;
  r.core.loop();
  r.sink.events.clear();
  r.core.command("D,1");
  r.core.loop();
  check(r.sink.events.size() == 1 && r.sink.events[0] == row_line("event_ledc"), "diag",
        "events = " + join_events(r.sink.events));
  r.sink.events.clear();
  r.be.diag_ok = false;
  r.core.command("D,1");
  r.core.loop();
  check(r.sink.events.size() == 1 && r.sink.events[0] == row_line("event_err_bad_command"), "diag_unsupported",
        "events = " + join_events(r.sink.events));
  size_t infos = r.sink.infos.size();
  r.core.command("I");
  check(r.sink.infos.size() == infos + 1 && r.sink.infos.back() == row_line("info_boot"), "info_republished",
        "infos " + std::to_string(infos) + "->" + std::to_string(r.sink.infos.size()));
  check_lock(r, "diag");
}

// The vectors fit the caps the core and the Go parser enforce.
void test_vector_caps() {
  bool ok = true;
  std::string bad;
  for (const auto &row : g_rows) {
    size_t cap = row.kind == "sample" ? core::MAX_SAMPLES_LINE
                 : row.kind == "event" ? core::MAX_EVENT_LINE
                 : row.kind == "info"  ? core::MAX_INFO
                                       : core::MAX_COMMAND;
    if (row.kind == "cmd_bad" || row.kind == "bad") continue;
    if (row.line.size() > cap) {
      ok = false;
      bad = row.name;
    }
  }
  check(ok, "vector_caps", "row " + bad + " is over its cap");
}

}  // namespace

int main(int argc, char **argv) {
  if (argc < 2) {
    std::fprintf(stderr, "usage: %s analyze/firmware/vectors/meter_lines.tsv\n", argv[0]);
    return 2;
  }
  alarm(20);
  if (!load_vectors(argv[1])) {
    std::fprintf(stderr, "no usable vector rows in %s\n", argv[1]);
    return 2;
  }
  test_path();
  test_sample_vector();
  test_command_vectors();
  test_never_commanded();
  test_queue_full();
  test_late_switch_and_end();
  test_abort();
  test_disconnect_and_boot();
  test_cfg();
  test_refusals();
  test_ring_overflow();
  test_line_cap_and_order();
  test_diag_and_info();
  test_vector_caps();
  std::printf("%d passed, %d failed\n", g_passed, g_failed);
  return g_failed == 0 && g_passed > 0 ? 0 : 1;
}
