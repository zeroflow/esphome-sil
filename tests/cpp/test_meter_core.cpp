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
    if (r.kind != "sample" && r.kind != "event" && r.kind != "info" && r.kind != "cmd_ok" && r.kind != "cmd_bad") {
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
  std::vector<Set> sets;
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
  std::printf("%d passed, %d failed\n", g_passed, g_failed);
  return g_failed == 0 && g_passed > 0 ? 0 : 1;
}
