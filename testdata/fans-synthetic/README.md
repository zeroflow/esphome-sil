# fans-synthetic

`arctic-p12-pwm-pst.toml` is the plain ARCTIC P12 PWM PST schema 2 file exactly as the fan
library shipped it until Phase 8, kept byte for byte (PD-01). It is the synthetic truth of the
analyze, replay, engine and e2e tests: their expected numbers are this file's numbers.

- It is not a library file. `fans/` does not list it and `sil` does not offer it as a fan.
- Its numbers are assumed (A1 history), not measured.
- The measured library fan is `arctic-p12-pro-pst-ln` (OpenSpec change p12-pro-model).
- Never edit it. A test that needs other numbers gets its own fixture in `testdata/fans-v2`.
- `TestSyntheticArcticPinned` (`internal/fanlib/synthetic_test.go`) pins the bytes:

```
e33c9afc7c6424afd0af5d5382187f5ff36ff35f13fa11f2e758c34024ed10a5  arctic-p12-pwm-pst.toml
```

Check by hand: `sha256sum testdata/fans-synthetic/arctic-p12-pwm-pst.toml`.
