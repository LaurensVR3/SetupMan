package lmu

import "testing"

// The block's layout must come out as the official header describes it (D-266). ScoringInfo must stay
// 4 bytes off an 8-byte boundary: the header's size_t after it is 8-aligned (4 padding + 8 = "c12").
func TestLayoutSizes(t *testing.T) {
	t.Logf("Wheel %d, VehicleTelemetry %d, VehicleScoring %d, ScoringInfo %d, block %d",
		wheelT.size, telemT.size, vehScoringT.size, scoringInfoT.size, mapSize)
	if mapSize < offTelem+maxVehicles*telemT.size {
		t.Fatal("block smaller than its telemetry")
	}
	if scoringInfoT.size%8 != 4 || offInfo%8 != 0 || offVehScoring%8 != 0 {
		t.Fatalf("8-byte padding of the header no longer covered: ScoringInfo %d at %d, vehicles at %d", scoringInfoT.size, offInfo, offVehScoring)
	}
}
