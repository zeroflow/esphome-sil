# measuring-firmware Specification

## Purpose

Defines the fan levels the measuring firmware (`analyze/firmware`) sets on its own and on the host's stop command, so the bench is quiet outside a measurement and every recording starts from the same defined state.

## Requirements

### Requirement: Board idles at 0 % on its own fail-safes
The measuring firmware SHALL set every fan port to 0 % on boot, when the last client holding a state subscription disconnects, and when the queued plan runs out. It SHALL do this without the host and without writing flash.

#### Scenario: Boot
- **WHEN** the board boots
- **THEN** all four ports are at 0 % and the board publishes the event `fs,boot,<t>`

#### Scenario: Last subscribed client disconnects
- **GIVEN** a client with a state subscription is connected and a plan is running
- **WHEN** that client disconnects and no other subscribed client remains
- **THEN** the queue is cleared and all four ports go to 0 %
- **AND** the board publishes the event `fs,disconnect,<t>`

#### Scenario: Unauthenticated stray connection
- **GIVEN** a subscribed client is connected
- **WHEN** a connection without a state subscription opens and closes
- **THEN** no port changes and no `fs` event is published

#### Scenario: Plan runs out
- **WHEN** the dwell of the last queued segment ends and the queue is empty
- **THEN** all four ports go to 0 % and the board publishes the event `end,<seg>,<t>`

### Requirement: Host stop command holds 100 %
The stop command `X` SHALL clear the queue and set every port to 100 %, so the host can end the preflight hold and start a plan from a defined full-speed state.

#### Scenario: Stop command
- **WHEN** the host sends `X`
- **THEN** the queue is cleared, all four ports are at 100 % and the board publishes the event `fs,abort,<t>`

#### Scenario: Recording entry is unchanged
- **WHEN** `sil fan-analyze run` completes its preflight and starts the plan
- **THEN** segment 0 is entered from the 100 % hold, as in recordings made before this change

### Requirement: Fan is quiet after a run
After `sil fan-analyze run` ends, by completion, by error or by signal, the board SHALL settle at 0 % on every port without any other host process.

#### Scenario: Run completes
- **WHEN** a run finishes its plan and the client disconnects
- **THEN** all four ports are at 0 % within 3 s of the disconnect

#### Scenario: Host is killed
- **WHEN** the `run` process is killed with SIGKILL mid-plan
- **THEN** the disconnect fail-safe sets all four ports to 0 % within 3 s

### Requirement: Protocol unchanged
The info text SHALL keep `proto=1` and the event grammar of the measuring firmware, so a `sil` built before this change still talks to the new firmware.

#### Scenario: Older host against new firmware
- **WHEN** a `sil` built before this change connects to a board running the new firmware
- **THEN** it is not refused with `board_firmware_mismatch`
