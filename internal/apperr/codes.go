package apperr

// Registry lists every error code the sil CLI and its libraries emit, with its exit class
// (ExitFailed = 1 user-fixable, ExitInfra = 2 infrastructure). Success is the only exit 0.
//
// Consumers (the product repo pytest, agents) branch on the code and the exit class, so this is
// the single list: TestRegistryMatchesCallSites scans internal/ and cmd/ and fails when a call
// site uses an unregistered code, a different class, both classes, a non-literal code, or when
// a registered code is no longer used.
var Registry = map[string]int{
	// Exit 1: the user can fix it (bad name or argument, bad config, wrong state).
	"already_running":         ExitFailed,
	"board_firmware_mismatch": ExitFailed, // the board does not run the measuring firmware this sil speaks: an entity is missing or the info proto differs
	"button_busy":             ExitFailed,
	"button_not_held":         ExitFailed,
	"compile_failed":          ExitFailed,
	"config_invalid":          ExitFailed,
	"config_not_found":        ExitFailed,
	"fan_toml_invalid":        ExitFailed,
	"fault_history_full":      ExitFailed,
	"firmware_crash_loop":     ExitFailed,
	"firmware_not_connected":  ExitFailed,
	"firmware_not_running":    ExitFailed,
	"host_rejected":           ExitFailed,
	"instance_ambiguous":      ExitFailed,
	"input_not_available":     ExitFailed,
	"input_write_refused":     ExitFailed, // a fan-analyze verb refuses to write over one of its own inputs, as library_write_refused refuses the library
	"instance_busy":           ExitFailed,
	"invalid_argument":        ExitFailed,
	"invalid_name":            ExitFailed,
	"library_write_refused":   ExitFailed,
	"lint_rejected":           ExitFailed,
	"not_running":             ExitFailed,
	"measurement_invalid":     ExitFailed, // a run cannot yield a valid recording: the board stopped, refused, contradicted itself, or the run was interrupted
	"operation_not_allowed":   ExitFailed,
	"origin_rejected":         ExitFailed,
	"plan_invalid":            ExitFailed,
	"port_claimed":            ExitFailed,
	"stopping":                ExitFailed,
	"tolerance_exceeded":      ExitFailed,
	"tolerance_invalid":       ExitFailed,
	"unknown_fan":             ExitFailed,
	"unknown_fault":           ExitFailed,
	"unknown_key":             ExitFailed,
	"value_out_of_range":      ExitFailed,

	// Exit 2: infrastructure (docker, ports, sockets, files, internal failures).
	"api_identity_mismatch": ExitInfra,
	"board_unreachable":     ExitInfra, // a measuring board cannot be dialled, was lost, went silent or restarted during a run
	"build_failed":          ExitInfra,
	"control_error":         ExitInfra,
	"control_listen_failed": ExitInfra,
	"control_unreachable":   ExitInfra,
	"docker_unavailable":    ExitInfra,
	"engine_failed":         ExitInfra,
	"firmware_failed":       ExitInfra,
	"firmware_start_failed": ExitInfra,
	"handshake_rejected":    ExitInfra,
	"identity_corrupt":      ExitInfra,
	"identity_failed":       ExitInfra,
	"image_missing":         ExitInfra,
	"internal":              ExitInfra,
	"lock_failed":           ExitInfra,
	"logs_unreadable":       ExitInfra,
	"lock_timeout":          ExitInfra,
	"no_free_port":          ExitInfra,
	"no_home":               ExitInfra,
	"not_static":            ExitInfra,
	"output_write_failed":   ExitInfra,
	"plaintext_api":         ExitInfra,
	"port_bind_failed":      ExitInfra,
	"port_in_use":           ExitInfra,
	"ready_timeout":         ExitInfra,
	"resync_timeout":        ExitInfra,
	"run_dir_failed":        ExitInfra,
	"run_file_failed":       ExitInfra,
	"run_file_invalid":      ExitInfra,
	"run_file_unreadable":   ExitInfra,
	// A recording is a machine-written file like run.json and spec.json (run_file_invalid, spec_invalid), so
	// invalid content is class 2 (D-16); human-edited TOML inputs (fan_toml_invalid, plan_invalid) stay class 1.
	"recording_invalid":      ExitInfra,
	"recording_unreadable":   ExitInfra,
	"runtime_dir_unreadable": ExitInfra,
	"serve_exited":           ExitInfra,
	"serve_start_failed":     ExitInfra,
	"socket_path_too_long":   ExitInfra,
	"spec_invalid":           ExitInfra,
	"spec_unreadable":        ExitInfra,
	"stop_timeout":           ExitInfra,
	"supervisor_panic":       ExitInfra,
	"too_many_streams":       ExitInfra,
	"unsafe_runtime_dir":     ExitInfra,
}
