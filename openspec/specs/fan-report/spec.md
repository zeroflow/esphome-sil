# fan-report Specification

## Purpose

Defines the graphs and tables `sil fan-analyze report` shows so a person can judge at a glance how a fitted fan model differs from the real fan it was measured from, and where to look next.

## Requirements

### Requirement: Steady curve graph
The report SHALL draw the fan's steady curve as rpm against duty. The measured end-of-dwell rate of every `top`, `sweep_up` and `sweep_down` segment is shown as points, up and down distinguishable, and the model's `curve.up` and `curve.down` as lines.

#### Scenario: Staircase recording
- **WHEN** `sil fan-analyze report <fit> --fit <cal-rich recording>` runs
- **THEN** the report contains a steady-curve plot with one point per staircase level per direction, and both model curves

#### Scenario: Recording without sweeps
- **WHEN** the recording has no `top`, `sweep_up` or `sweep_down` segment
- **THEN** the steady-curve section says so instead of drawing an empty plot

### Requirement: Superimposed step graph
The report SHALL draw every `step` segment of at least 10 s, measured and replayed, on a common axis of seconds since the command. Each step is normalised so its start rpm is 0 and its end rpm is 1, and the mean measured and mean model responses are emphasised.

#### Scenario: Step segments present
- **WHEN** the recording contains `step` segments of at least 10 s
- **THEN** the report contains a superimposed-step plot whose x axis is seconds since the command and whose y axis is the normalised response

#### Scenario: Tiny step
- **WHEN** a step changes rpm by less than three times the recording's tach noise
- **THEN** that step is left out of the plot and listed as left out

### Requirement: Response time graph
The report SHALL plot t50 and t90 of each step in the superimposed set against the size of the step in rpm, coloured by the start rpm, for the measured and the replayed response.

#### Scenario: No rate limit
- **GIVEN** a model whose step timing does not depend on step size
- **WHEN** the report is generated
- **THEN** the model's t50 and t90 points form a flat band across step sizes, so a measured trend with size stands out

#### Scenario: Speed dependence
- **WHEN** steps start from different speeds
- **THEN** the colour of each point shows its start rpm

### Requirement: Worst segments table
The report SHALL list the ten segments with the highest replay rms, each with its index, role, duty before and after, and rms, and a link to that time in the time-series plots.

#### Scenario: Ranking
- **WHEN** a report is generated for any fit and recording
- **THEN** the table is sorted by replay rms, highest first, and has at most ten rows

### Requirement: Self-contained report
The report SHALL stay one HTML file that needs no network access, using the vendored plot library.

#### Scenario: No external references
- **WHEN** a report is generated
- **THEN** the HTML contains no `http://` or `https://` resource reference and renders offline
