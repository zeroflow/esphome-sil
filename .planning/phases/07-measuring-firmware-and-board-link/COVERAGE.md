# API Coverage — ESPHome native API (Phase 7 Go client, Noise-encrypted)

> Full coverage by default. Opt-outs are explicit, reasoned decisions.
> Scope: Phase 7 adds a hand-rolled Go client of the ESPHome 2026.10.1 native API (`internal/apiclient`, message IDs from the pinned `api.proto`, MEAS-05), used by `sil fan-analyze run` against the measuring firmware (`analyze/firmware/`, board and host twin) and by the bench and e2e tests; `internal/apiclient/apitest` and `internal/analyze/meterfake` are its in-repo fake server. Re-decided from the full-coverage baseline for this client, not carried over from Phase 2's `../../milestones/v0.1.0-phases/02-full-rev-3-3-bench/COVERAGE.md`. The gap-closure plans 07-14 and 07-15 add no API capability.

| capability | decision | reason |
|---|---|---|
| noise_handshake | INTEGRATE | |
| hello | INTEGRATE | |
| device_info | INTEGRATE | |
| list_entities | INTEGRATE | |
| subscribe_states | INTEGRATE | |
| ping | INTEGRATE | |
| disconnect | INTEGRATE | |
| subscribe_logs | INTEGRATE | |
| text_command | INTEGRATE | |
| button_command | INTEGRATE | |
| number_command | INTEGRATE | |
| switch_command | OPT-OUT | not needed: the measuring path reads switch state only and commands no switch entity |
| connect_password_auth | OPT-OUT | not needed: an encrypted API has no password/ConnectRequest step (07-02, verified against the pinned api.proto) |
| plaintext_frames | OPT-OUT | explicitly out of scope: Noise only (REQUIREMENTS Out of Scope "Plaintext native API"); a plaintext answer is refused as plaintext_api |
| fan_light_climate_cover_lock_valve_media_alarm_update_select_datetime_commands | OPT-OUT | not needed: the measuring firmware exposes none of these entities (meter-common.yaml) |
| execute_service | OPT-OUT | not needed: the measuring firmware defines no user actions |
| homeassistant_services_states_time | OPT-OUT | explicitly out of scope: the client is a measuring host, never a Home Assistant stand-in |
| noise_encryption_set_key | OPT-OUT | explicitly out of scope: each board's key lives in the git-ignored secrets.yaml and is compiled in (D-02) |
| bluetooth_proxy | OPT-OUT | explicitly out of scope: not part of the measuring firmware |
| voice_assistant | OPT-OUT | explicitly out of scope: not part of the product |
| camera_image | OPT-OUT | explicitly out of scope: not part of the product |
