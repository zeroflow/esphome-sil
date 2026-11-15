// Host-side test of the sim_bus count sensor (`mode: count`, plan 07-10): the integrator that turns the
// pulse-quantised rpm the simulator pushes into the cumulative pulse count the host twin of the measuring
// firmware reads. A whole number of pulses must come out exactly (floor, never round, no 39.999...), a rate
// holds from its frame to the next, and a bus (dis)connect restarts the count.
//
// Compiles the shipped components/sim_bus/sim_sensor.cpp (by path, never a copy) against the stub ESPHome
// headers in tests/cpp/stubs/. The clock is a member the test sets by hand through the sensor's one virtual
// time source, so no test ever sleeps. This file must never live under components/: ESPHome compiles every
// .cpp it finds there.
//
// Build and run: make test-cpp (host g++), make test-cpp-image (image gcc).
#include "sim_sensor.h"

#include <cmath>
#include <cstdarg>
#include <cstdint>
#include <cstdio>
#include <limits>
#include <string>
#include <vector>

namespace sim_bus = esphome::sim_bus;

namespace {

int g_passed = 0;
int g_failed = 0;
std::vector<std::string> g_config_lines;  // every C message dump_config logged

void check(bool ok, const std::string &name, const std::string &why) {
  if (ok) {
    g_passed++;
  } else {
    g_failed++;
    std::printf("FAIL %s: %s\n", name.c_str(), why.c_str());
  }
}

void check_total(sim_bus::SimCountSensor &s, uint64_t want, const std::string &name, const std::string &what) {
  const uint64_t got = s.total();
  check(got == want, name, what + ": total " + std::to_string(got) + ", want " + std::to_string(want));
}

}  // namespace

namespace esphome::stub {
void log(char level, const char *, const char *fmt, ...) {
  char buf[512];
  va_list ap;
  va_start(ap, fmt);
  std::vsnprintf(buf, sizeof(buf), fmt, ap);
  va_end(ap);
  if (level == 'C') g_config_lines.emplace_back(buf);
}
}  // namespace esphome::stub

namespace {

/// The sensor with a clock the test sets (microseconds).
struct Count : sim_bus::SimCountSensor {
  int64_t now = 0;
  int64_t now_us_() const override { return now; }
  void at(int64_t us) { now = us; }
};

constexpr int64_t S = 1000000;  // one second in microseconds

void one_second_at_1200_rpm() {
  const char *n = "one_second";
  Count c;
  c.at(5 * S);
  c.on_value(1200.0f);
  c.at(6 * S);
  check_total(c, 40, n, "1200 rpm at ppr 2 for 1 s");
  c.at(7 * S);
  check_total(c, 80, n, "and a second more");
}

void rate_change_integrates_piecewise() {
  const char *n = "piecewise";
  Count c;
  c.at(0);
  c.on_value(1200.0f);  // 40 pulses/s
  c.at(S / 2);
  c.on_value(600.0f);  // 20 pulses/s from here: 20 pulses so far
  c.at(S / 2 + 1);
  check_total(c, 20, n, "just after the change");
  c.at(3 * S / 2);
  check_total(c, 40, n, "0.5 s at 1200 rpm and 1 s at 600 rpm");
  c.on_value(0.0f);
  c.at(10 * S);
  check_total(c, 40, n, "a stopped fan adds nothing");
}

void total_between_pushes_includes_the_elapsed_part() {
  const char *n = "between_pushes";
  Count c;
  c.at(0);
  c.on_value(600.0f);  // 20 pulses/s
  c.at(S / 2);
  check_total(c, 10, n, "half a second into the first rate, before any further frame");
  c.at(S);
  c.on_value(1200.0f);
  check_total(c, 20, n, "at the moment of the second frame");
  c.at(S + S / 4);
  check_total(c, 30, n, "a quarter second into the second rate");
}

void floor_never_round() {
  const char *n = "floor";
  Count c;
  c.at(0);
  c.on_value(600.0f);  // 20 pulses/s: 1.98 pulses after 99 ms
  c.at(99000);
  check_total(c, 1, n, "1.98 pulses");
  c.at(100000);
  check_total(c, 2, n, "exactly 2 pulses");
  c.at(149999);
  check_total(c, 2, n, "2.99998 pulses");
}

void whole_pulses_are_exact() {
  const char *n = "exact";
  // The engine pushes whole pulses per 50 ms: 3 pulses is 1800 rpm at ppr 2. 100 frames of 50 ms must be
  // exactly 300 pulses, not 299 from a sum of inexact fractions.
  Count c;
  c.at(0);
  for (int i = 0; i < 100; i++) {
    c.on_value(1800.0f);
    c.at((i + 1) * 50000);
  }
  check_total(c, 300, n, "100 frames of 3 pulses");
  // Rates that are not multiples of 600 rpm: 1234.5 rpm is a float32 and divides 60 s badly.
  Count d;
  d.at(0);
  d.on_value(1200.0f);
  d.at(60 * S);
  check_total(d, 2400, n, "a minute at 1200 rpm");
  Count e;
  e.at(0);
  e.on_value(2010.0f);  // 67 pulses/s
  e.at(1000 * S);
  check_total(e, 67000, n, "1000 s at 2010 rpm");
}

void ppr_scales_the_count() {
  const char *n = "ppr";
  Count c;
  c.set_ppr(4);
  c.at(0);
  c.on_value(1200.0f);
  c.at(S);
  check_total(c, 80, n, "ppr 4 doubles the pulses of ppr 2");
  Count d;  // the default is 2
  d.at(0);
  d.on_value(1200.0f);
  d.at(S);
  check_total(d, 40, n, "default ppr");
}

void nothing_before_the_first_rate() {
  const char *n = "no_rate";
  Count c;
  c.at(3 * S);
  check_total(c, 0, n, "no frame yet");
  c.at(9 * S);
  check_total(c, 0, n, "still no frame, time passing");
  c.on_value(600.0f);
  check_total(c, 0, n, "the first frame starts the count at 0");
  c.at(10 * S);
  check_total(c, 20, n, "and the rate counts from there");
}

void connect_and_disconnect_reset() {
  const char *n = "reset";
  Count c;
  c.at(0);
  c.on_value(1200.0f);
  c.at(S);
  check_total(c, 40, n, "before the disconnect");
  c.on_disconnected();
  c.at(2 * S);
  check_total(c, 0, n, "after the disconnect: no rate is known, the count restarts at 0");
  c.at(5 * S);
  check_total(c, 0, n, "and stays there while the simulator is away");
  c.on_connected();
  c.on_value(600.0f);
  c.at(6 * S);
  check_total(c, 20, n, "a new session counts from its own first frame");
  c.on_connected();
  check_total(c, 0, n, "a reconnect restarts the count");
}

void bad_rates_and_clocks() {
  const char *n = "robust";
  Count c;
  c.at(0);
  c.on_value(600.0f);
  c.at(S);
  c.on_value(std::numeric_limits<float>::quiet_NaN());
  c.at(2 * S);
  check_total(c, 20, n, "NaN counts as a stopped fan");
  c.on_value(-600.0f);
  c.at(3 * S);
  check_total(c, 20, n, "a negative rate counts as a stopped fan");
  c.on_value(600.0f);
  c.at(3 * S + S / 2);
  check_total(c, 30, n, "a valid rate counts again");
  c.at(3 * S);  // the clock stepping back must not subtract
  check_total(c, 30, n, "a clock that goes back changes nothing");
  c.at(4 * S + S / 2);
  check_total(c, 50, n, "and counting resumes from the last accounting point");
}

void dump_config_names_channel_and_ppr() {
  const char *n = "dump_config";
  Count c;
  c.set_channel("port3.rpm");
  c.set_ppr(4);
  c.dump_config();
  check(g_config_lines.size() == 1 && g_config_lines[0].find("port3.rpm") != std::string::npos &&
            g_config_lines[0].find("4") != std::string::npos,
        n, "dump_config did not log the channel and the pulses per revolution");
  check(std::string(c.direction()) == "in", n, "a count sensor listens: direction in");
  check(c.published == 0, n, "a count sensor publishes nothing by itself");
}

}  // namespace

int main() {
  one_second_at_1200_rpm();
  rate_change_integrates_piecewise();
  total_between_pushes_includes_the_elapsed_part();
  floor_never_round();
  whole_pulses_are_exact();
  ppr_scales_the_count();
  nothing_before_the_first_rate();
  connect_and_disconnect_reset();
  bad_rates_and_clocks();
  dump_config_names_channel_and_ppr();
  std::printf("sim_count: %d passed, %d failed\n", g_passed, g_failed);
  return g_failed == 0 ? 0 : 1;
}
