package lmu

import "testing"

// The block's layout must come out as the header describes it: these are the sizes of the structs as
// TinyPedal's copy of the header gives them (to be checked against the official header on the rig).
func TestLayoutSizes(t *testing.T) {
	t.Logf("Wheel %d, VehicleTelemetry %d, VehicleScoring %d, ScoringInfo %d, block %d",
		wheelT.size, telemT.size, vehScoringT.size, scoringInfoT.size, mapSize)
	if mapSize < offTelem+maxVehicles*telemT.size {
		t.Fatal("block smaller than its telemetry")
	}
}
