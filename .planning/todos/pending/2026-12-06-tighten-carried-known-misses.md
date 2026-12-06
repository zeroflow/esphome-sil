---
created: 2026-12-06
title: Tighten the two carried known-miss checks (07.1 review WR-02, WR-03)
area: internal/analyze/fit, e2e
source: 07.1-REVIEW.md, maintainer decision "Later, as a /gsd-quick"
---

- WR-02: `fit.ClassifyRecovery` "no worse than recorded" ignores direction, allows a whole extra band, and NaN defeats it; an empty WhyPrefix is not rejected in the function. The carried `tach.noise_rpm` (recorded 26.7, truth 20, band 6) accepts about 7.3..32.7. Make it direction-aware (same side of the truth, not further out than recorded plus a small margin), NaN-safe, and reject empty WhyPrefix in the function.
- WR-03: `holdKnown` (Noctua seed 21 `tau_up` 1.178) has a tautological kind check: `holdVerdict` builds the why text itself, always starting with the entry's WhyPrefix. Give it a real kind, or move it onto `ClassifyRecovery`.
- Keep bands, tolerances and seeds as they are (P-09). `GOFLAGS=-p=1 make check` green.
