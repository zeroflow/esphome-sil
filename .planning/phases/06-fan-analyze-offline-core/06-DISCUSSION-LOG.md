# Phase 6: fan-analyze Offline Core - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-11-12
**Phase:** 06-fan-analyze-offline-core
**Areas discussed:** Synthetic recordings, Fit scope & output, Verify & tolerance, Report contents

---

## Synthetic recordings

| Question | Options | Selected |
|----------|---------|----------|
| How is a synthetic recording produced? | User-facing CLI `simulate` / Test-only generator / Hidden flag on `run` | User-facing CLI |
| Measurement plan ownership | Built-in default + file override / Built-in only / Plan file only | Built-in default + file override |
| Tach signal per sample | Cumulative counts + 1 s reading / 1 s readings only / Edge timestamps | Cumulative counts + 1 s reading |
| Recording layout | Separate recordings / One recording with labelled segments | Separate recordings |
| Hold-out sequence | Second built-in plan / Same plan, different seed | Second built-in plan |
| Sample rate | 100 ms configurable / 50 ms | 100 ms configurable |

**Notes:** The user first answered "i have lots of boards" (they misread the question as being about hardware availability). The question was clarified and repeated.

---

## Fit scope & output

| Question | Options | Selected |
|----------|---------|----------|
| Non-observable values | `--base`, else unobservable / Base required / Flags per value | `--base`, else unobservable |
| ppr | Given + plausibility check / Given, no check | Given + plausibility check |
| Output path | `--out` required, refuses fans/ / Default next to recording | `--out` required, refuses fans/ |
| Weakly identified params | unobservable + reason / Always fit, flag low confidence | unobservable + reason |
| Curve grid | Plan's sweep points / Fixed grid | Plan's sweep points |
| Recovery acceptance | Per-parameter bands in tests / You decide | Per-parameter bands in tests |

---

## Verify & tolerance

| Question | Options | Selected |
|----------|---------|----------|
| Repeatability source | Held-out repeat block / Separate recording / Both | Held-out repeat block |
| Metrics | Per-test set / Single whole-trace metric | Per-test set |
| Tolerance before Phase 8 | Tolerance file + provisional default / Flags only | Tolerance file + provisional default |
| Verdict output | JSON stdout, exit 0/1/2 / You decide | JSON stdout, exit 0/1/2 (conflicts with the apperr exit classes; flagged for the planner) |
| Negative test | Realistic mistakes / One gross error | Realistic mistakes |

---

## Report contents

| Question | Options | Selected |
|----------|---------|----------|
| Inputs | fit rec + fan.toml + held-out rec (reruns verify) / Consume verify JSON | Reruns verify from inputs |
| Extra sections (multi) | Provenance header / Residual strips / Unobservable list / Base-vs-fitted diff | All four |
| Embedded data | Decimated only / Full raw recording | Decimated only |
| Determinism | Byte-reproducible, no timestamps / Include generation time | Byte-reproducible |

---

## Claude's Discretion

- Field names, plan TOML schema, concrete plan dwell and step values, `DefaultTolerance` starting values
- Window phase alignment method, optimiser choice (Nelder-Mead first, LM fallback), the flat-objective threshold, package layout

## Deferred Ideas

- ANLZ-08 fit uncertainty, ANLZ-09 wear check, edge-timestamp recordings, parallel multi-port measurement
