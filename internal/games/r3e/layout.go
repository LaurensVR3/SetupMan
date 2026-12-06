package r3e

import "setupman/internal/games/gamekit"

// RaceRoom's live data (D-282): the shared memory block "$R3E", described by the official header r3e.h of
// Sector3 Studios' r3e-api (github.com/sector3studios/r3e-api, sample-c/src/r3e.h, MIT licence), version 3.6,
// packed to 1 byte. The members below are that header's, in its order; gamekit works out the offsets. The block
// starts with its own version and the place and size of the driver list, which SetupMan checks before using it.

const (
	mapName      = "$R3E"
	versionMajor = 3 // a block with another major version has another layout: not read
	versionMinor = 6 // the minor version this layout was written from; newer minor versions only add at the end
	numDrivers   = 128
)

var structs = gamekit.NewStructs(1)

var (
	vec3f32 = structs.Define("r3e_vec3_f32", []gamekit.Member{{"x", "f"}, {"y", "f"}, {"z", "f"}})
	vec3f64 = structs.Define("r3e_vec3_f64", []gamekit.Member{{"x", "d"}, {"y", "d"}, {"z", "d"}})
	_       = structs.Define("r3e_ori_f32", []gamekit.Member{{"pitch", "f"}, {"yaw", "f"}, {"roll", "f"}})
	_       = structs.Define("r3e_sectorStarts", []gamekit.Member{{"sector1", "f"}, {"sector2", "f"}, {"sector3", "f"}})

	playerT = structs.Define("r3e_playerdata", []gamekit.Member{
		{"user_id", "i"}, {"game_simulation_ticks", "i"}, {"game_simulation_time", "d"},
		{"position", "s:r3e_vec3_f64"}, {"velocity", "s:r3e_vec3_f64"}, {"local_velocity", "s:r3e_vec3_f64"},
		{"acceleration", "s:r3e_vec3_f64"}, {"local_acceleration", "s:r3e_vec3_f64"}, {"orientation", "s:r3e_vec3_f64"},
		{"rotation", "s:r3e_vec3_f64"}, {"angular_acceleration", "s:r3e_vec3_f64"}, {"angular_velocity", "s:r3e_vec3_f64"},
		{"local_angular_velocity", "s:r3e_vec3_f64"}, {"local_g_force", "s:r3e_vec3_f64"},
		{"steering_force", "d"}, {"steering_force_percentage", "d"}, {"engine_torque", "d"}, {"current_downforce", "d"},
		{"voltage", "d"}, {"ers_level", "d"}, {"power_mgu_h", "d"}, {"power_mgu_k", "d"}, {"torque_mgu_k", "d"},
		{"suspension_deflection", "d4"}, {"suspension_velocity", "d4"}, {"camber", "d4"}, {"ride_height", "d4"},
		{"front_wing_height", "d"}, {"front_roll_angle", "d"}, {"rear_roll_angle", "d"},
		{"third_spring_suspension_deflection_front", "d"}, {"third_spring_suspension_velocity_front", "d"},
		{"third_spring_suspension_deflection_rear", "d"}, {"third_spring_suspension_velocity_rear", "d"},
		{"unused1", "d"}, {"unused2", "d"}, {"unused3", "d"},
	})
	_ = structs.Define("r3e_flags", []gamekit.Member{
		{"yellow", "i"}, {"yellowCausedIt", "i"}, {"yellowOvertake", "i"}, {"yellowPositionsGained", "i"},
		{"sector_yellow", "i3"}, {"closest_yellow_distance_into_track", "f"}, {"blue", "i"}, {"black", "i"},
		{"green", "i"}, {"checkered", "i"}, {"white", "i"}, {"black_and_white", "i"},
	})
	_ = structs.Define("r3e_car_damage", []gamekit.Member{
		{"engine", "f"}, {"transmission", "f"}, {"aerodynamics", "f"}, {"suspension", "f"}, {"unused1", "f"}, {"unused2", "f"},
	})
	_ = structs.Define("r3e_cut_track_penalties", []gamekit.Member{
		{"drive_through", "f"}, {"stop_and_go", "f"}, {"pit_stop", "f"}, {"time_deduction", "f"}, {"slow_down", "f"},
	})
	_ = structs.Define("r3e_drs", []gamekit.Member{{"equipped", "i"}, {"available", "i"}, {"numActivationsLeft", "i"}, {"engaged", "i"}})
	_ = structs.Define("r3e_push_to_pass", []gamekit.Member{
		{"available", "i"}, {"engaged", "i"}, {"amount_left", "i"}, {"engaged_time_left", "f"}, {"wait_time_left", "f"},
	})
	tireTempT = structs.Define("r3e_tire_temp", []gamekit.Member{
		{"current_temp", "f3"}, {"optimal_temp", "f"}, {"cold_temp", "f"}, {"hot_temp", "f"},
	})
	brakeTempT = structs.Define("r3e_brake_temp", []gamekit.Member{
		{"current_temp", "f"}, {"optimal_temp", "f"}, {"cold_temp", "f"}, {"hot_temp", "f"},
	})
	aidT = structs.Define("r3e_aid_settings", []gamekit.Member{
		{"abs", "i"}, {"tc", "i"}, {"esp", "i"}, {"countersteer", "i"}, {"cornering", "i"},
	})
	driverInfoT = structs.Define("r3e_driver_info", []gamekit.Member{
		{"name", "c64"}, {"car_number", "i"}, {"class_id", "i"}, {"model_id", "i"}, {"team_id", "i"}, {"livery_id", "i"},
		{"manufacturer_id", "i"}, {"user_id", "i"}, {"slot_id", "i"}, {"class_performance_index", "i"}, {"engine_type", "i"},
		{"car_width", "f"}, {"car_length", "f"}, {"rating", "f"}, {"reputation", "f"}, {"unused1", "f"}, {"unused2", "f"},
	})
	driverDataT = structs.Define("r3e_driver_data", []gamekit.Member{
		{"driver_info", "s:r3e_driver_info"}, {"finish_status", "i"}, {"place", "i"}, {"place_class", "i"},
		{"lap_distance", "f"}, {"lap_distance_fraction", "f"}, {"position", "s:r3e_vec3_f32"}, {"track_sector", "i"},
		{"completed_laps", "i"}, {"current_lap_valid", "i"}, {"lap_time_current_self", "f"},
		{"sector_time_current_self", "f3"}, {"sector_time_previous_self", "f3"}, {"sector_time_best_self", "f3"},
		{"time_delta_front", "f"}, {"time_delta_behind", "f"}, {"pitstop_status", "i"}, {"in_pitlane", "i"},
		{"num_pitstops", "i"}, {"penalties", "s:r3e_cut_track_penalties"}, {"car_speed", "f"},
		{"tire_type_front", "i"}, {"tire_type_rear", "i"}, {"tire_subtype_front", "i"}, {"tire_subtype_rear", "i"},
		{"base_penalty_weight", "f"}, {"aid_penalty_weight", "f"}, {"drs_state", "i"}, {"ptp_state", "i"},
		{"virtual_energy", "f"}, {"penaltyType", "i"}, {"penaltyReason", "i"}, {"engineState", "i"},
		{"orientation", "s:r3e_vec3_f32"}, {"start_group", "i"}, {"start_phase", "i"}, {"formation_slot", "i"},
	})
	sharedT = structs.Define("r3e_shared", []gamekit.Member{
		{"version_major", "i"}, {"version_minor", "i"}, {"all_drivers_offset", "i"}, {"driver_data_size", "i"},
		{"game_mode", "i"}, {"game_paused", "i"}, {"game_in_menus", "i"}, {"game_in_replay", "i"}, {"game_using_vr", "i"},
		{"game_player_in_garage", "i"},
		{"player", "s:r3e_playerdata"},
		{"track_name", "c64"}, {"layout_name", "c64"}, {"track_id", "i"}, {"layout_id", "i"}, {"layout_length", "f"},
		{"sector_start_factors", "s:r3e_sectorStarts"}, {"race_session_laps", "i3"}, {"race_session_minutes", "i3"},
		{"event_index", "i"}, {"session_type", "i"}, {"session_iteration", "i"}, {"session_length_format", "i"},
		{"session_pit_speed_limit", "f"}, {"session_phase", "i"}, {"start_lights", "i"}, {"tire_wear_active", "i"},
		{"fuel_use_active", "i"}, {"number_of_laps", "i"}, {"session_time_duration", "f"}, {"session_time_remaining", "f"},
		{"max_incident_points", "i"}, {"start_mode", "i"}, {"start_group_count", "i"},
		{"pit_window_status", "i"}, {"pit_window_start", "i"}, {"pit_window_end", "i"}, {"in_pitlane", "i"},
		{"pit_menu_selection", "i"}, {"pit_menu_state", "i12"}, {"pit_state", "i"}, {"pit_total_duration", "f"},
		{"pit_elapsed_time", "f"}, {"pit_action", "i"}, {"num_pitstops", "i"}, {"pit_min_duration_total", "f"},
		{"pit_min_duration_left", "f"},
		{"flags", "s:r3e_flags"}, {"position", "i"}, {"position_class", "i"}, {"finish_status", "i"},
		{"cut_track_warnings", "i"}, {"penalties", "s:r3e_cut_track_penalties"}, {"num_penalties", "i"},
		{"completed_laps", "i"}, {"current_lap_valid", "i"}, {"track_sector", "i"}, {"lap_distance", "f"},
		{"lap_distance_fraction", "f"}, {"lap_time_best_leader", "f"}, {"lap_time_best_leader_class", "f"},
		{"session_best_lap_sector_times", "f3"}, {"lap_time_best_self", "f"}, {"sector_time_best_self", "f3"},
		{"lap_time_previous_self", "f"}, {"sector_time_previous_self", "f3"}, {"lap_time_current_self", "f"},
		{"sector_time_current_self", "f3"}, {"lap_time_delta_leader", "f"}, {"lap_time_delta_leader_class", "f"},
		{"time_delta_front", "f"}, {"time_delta_behind", "f"}, {"time_delta_best_self", "f"},
		{"best_individual_sector_time_self", "f3"}, {"best_individual_sector_time_leader", "f3"},
		{"best_individual_sector_time_leader_class", "f3"}, {"incident_points", "i"}, {"lap_valid_state", "i"},
		{"prev_lap_valid", "i"}, {"discharge_rate", "f"}, {"brake_regen", "f"}, {"unused1", "f"},
		{"vehicle_info", "s:r3e_driver_info"}, {"player_name", "c64"},
		{"control_type", "i"}, {"car_speed", "f"}, {"engine_rps", "f"}, {"max_engine_rps", "f"}, {"upshift_rps", "f"},
		{"gear", "i"}, {"num_gears", "i"}, {"car_cg_location", "s:r3e_vec3_f32"}, {"car_orientation", "s:r3e_ori_f32"},
		{"local_acceleration", "s:r3e_vec3_f32"}, {"total_mass", "f"}, {"fuel_left", "f"}, {"fuel_capacity", "f"},
		{"fuel_per_lap", "f"}, {"virtual_energy_left", "f"}, {"virtual_energy_capacity", "f"}, {"virtual_energy_per_lap", "f"},
		{"engine_temp", "f"}, {"engine_oil_temp", "f"}, {"fuel_pressure", "f"}, {"engine_oil_pressure", "f"},
		{"turbo_pressure", "f"}, {"throttle", "f"}, {"throttle_raw", "f"}, {"brake", "f"}, {"brake_raw", "f"},
		{"clutch", "f"}, {"clutch_raw", "f"}, {"steer_input_raw", "f"}, {"steer_lock_degrees", "i"},
		{"steer_wheel_range_degrees", "i"}, {"aid_settings", "s:r3e_aid_settings"}, {"drs", "s:r3e_drs"},
		{"pit_limiter", "i"}, {"push_to_pass", "s:r3e_push_to_pass"}, {"brake_bias", "f"},
		{"drs_numActivationsTotal", "i"}, {"ptp_numActivationsTotal", "i"}, {"battery_soc", "f"}, {"water_left", "f"},
		{"abs_setting", "i"}, {"headlights", "i"}, {"steer_wheel_max_rotation", "i"},
		{"tire_type", "i"}, {"tire_rps", "f4"}, {"tire_speed", "f4"}, {"tire_grip", "f4"}, {"tire_wear", "f4"},
		{"tire_flatspot", "i4"}, {"tire_pressure", "f4"}, {"tire_dirt", "f4"}, {"tire_temp", "s:r3e_tire_temp*4"},
		{"tire_type_front", "i"}, {"tire_type_rear", "i"}, {"tire_subtype_front", "i"}, {"tire_subtype_rear", "i"},
		{"brake_temp", "s:r3e_brake_temp*4"}, {"brake_pressure", "f4"},
		{"traction_control_setting", "i"}, {"engine_map_setting", "i"}, {"engine_brake_setting", "i"},
		{"traction_control_percent", "f"}, {"tire_on_mtrl", "i4"}, {"tire_load", "f4"},
		{"car_damage", "s:r3e_car_damage"},
		{"num_cars", "i"}, {"all_drivers_data_1", "s:r3e_driver_data*128"},
		{"formation_speed_limit", "f"}, {"formation_pace_floor", "f"}, {"start_corridor_lap_distance", "f"},
		{"formation_side", "i"}, {"formation_follow_slot_id", "i"}, {"pitlane_start_delay_remaining", "f"},
		{"start_penalty_pending", "i"},
	})
)

// readSize: the part of the block SetupMan reads, everything up to the driver list (the player's own data is
// all before it). The driver list (128 × driver_data) is not needed.
var readSize = sharedT.At("all_drivers_data_1")

// offsets used often
var (
	oPlayer  = sharedT.At("player")
	oVehInfo = sharedT.At("vehicle_info")
)

func p(name string) int  { return oPlayer + playerT.At(name) }
func s(name string) int  { return sharedT.At(name) }
func vi(name string) int { return oVehInfo + driverInfoT.At(name) }
