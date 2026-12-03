package lmu

import "fmt"

// LMU's live data (D-263): one shared memory block "LMU_Data", the game's own since v1.2 (Settings →
// Gameplay → Enable Plugins, then restart the game). Its layout is the official header in the game's
// Support\SharedMemoryInterface folder (SharedMemoryInterface.hpp, InternalsPlugin.hpp), packed to 4 bytes.
// The fields below were written from TinyPedal's pyLMUSharedMemory (MIT), which copies that header; the
// offsets are worked out here from the field list, so a change in the header is a change in this list.
// Checked on the rig 2026-12-02 (D-266): the same fields as the official header (game version 14200), and
// a real block reads correctly (TestRigBlock). SharedMemoryInterface.hpp itself is not packed to 4: its
// size_t scoringStreamSize sits on 8 bytes, which the 12 bytes after ScoringInfo (548 bytes) cover.

// member is one field of a C struct: its name and type. Types: "d" double, "f" float, "i" int, "h" short,
// "b" byte, "q" 64-bit, "cN" N bytes (text or padding), "dN"/"fN" N doubles/floats, "vN" N vectors of 3
// doubles, "s:<name>×N" N structs.
type member struct{ name, kind string }

// cstruct is a C struct with its members' offsets, packed to 4 bytes (#pragma pack(4)).
type cstruct struct {
	name   string
	size   int
	offset map[string]int
	sub    map[string]*cstruct // struct members
}

var structs = map[string]*cstruct{}

// sizeAlign gives a member's size and alignment (at most 4, the packing).
func sizeAlign(kind string) (size, align int, sub *cstruct) {
	n := 1
	elem := kind
	switch {
	case kind[0] == 's':
		var name string
		if _, err := fmt.Sscanf(kind, "s:%s", &name); err != nil {
			panic(kind)
		}
		cnt := 1
		for i := len(name) - 1; i >= 0; i-- {
			if name[i] == '*' {
				fmt.Sscanf(name[i+1:], "%d", &cnt)
				name = name[:i]
				break
			}
		}
		s := structs[name]
		if s == nil {
			panic("unknown struct " + name)
		}
		return s.size * cnt, 4, s
	case len(kind) > 1:
		fmt.Sscanf(kind[1:], "%d", &n)
		elem = kind[:1]
	}
	switch elem {
	case "d", "q":
		return 8 * n, 4, nil
	case "f", "i":
		return 4 * n, 4, nil
	case "h":
		return 2 * n, 2, nil
	case "b", "c":
		return n, 1, nil
	case "v":
		return 24 * n, 4, nil
	}
	panic("unknown kind " + kind)
}

func define(name string, members []member) *cstruct {
	s := &cstruct{name: name, offset: map[string]int{}, sub: map[string]*cstruct{}}
	off := 0
	for _, m := range members {
		size, align, sub := sizeAlign(m.kind)
		off = (off + align - 1) / align * align
		s.offset[m.name] = off
		if sub != nil {
			s.sub[m.name] = sub
		}
		off += size
	}
	s.size = (off + 3) / 4 * 4
	structs[name] = s
	return s
}

// at returns the offset of a member path such as "scoring.scoringInfo.mSession".
func (s *cstruct) at(path string) int {
	off, cur := 0, s
	for path != "" {
		name := path
		rest := ""
		for i := 0; i < len(path); i++ {
			if path[i] == '.' {
				name, rest = path[:i], path[i+1:]
				break
			}
		}
		o, ok := cur.offset[name]
		if !ok {
			panic(cur.name + " has no " + name)
		}
		off += o
		cur, path = cur.sub[name], rest
	}
	return off
}

var (
	wheelT = define("Wheel", []member{
		{"mSuspensionDeflection", "d"}, {"mRideHeight", "d"}, {"mSuspForce", "d"}, {"mBrakeTemp", "d"},
		{"mBrakePressure", "d"}, {"mRotation", "d"}, {"mLateralPatchVel", "d"}, {"mLongitudinalPatchVel", "d"},
		{"mLateralGroundVel", "d"}, {"mLongitudinalGroundVel", "d"}, {"mCamber", "d"}, {"mLateralForce", "d"},
		{"mLongitudinalForce", "d"}, {"mTireLoad", "d"}, {"mGripFract", "d"}, {"mPressure", "d"},
		{"mTemperature", "d3"}, {"mWear", "d"}, {"mTerrainName", "c16"}, {"mSurfaceType", "b"}, {"mFlat", "b"},
		{"mDetached", "b"}, {"mStaticUndeflectedRadius", "b"}, {"mVerticalTireDeflection", "d"},
		{"mWheelYLocation", "d"}, {"mToe", "d"}, {"mTireCarcassTemperature", "d"},
		{"mTireInnerLayerTemperature", "d3"}, {"mOptimalTemp", "f"}, {"mCompoundIndex", "b"},
		{"mCompoundType", "b"}, {"mExpansion", "c18"},
	})
	telemT = define("VehicleTelemetry", []member{
		{"mID", "i"}, {"mDeltaTime", "d"}, {"mElapsedTime", "d"}, {"mLapNumber", "i"}, {"mLapStartET", "d"},
		{"mVehicleName", "c64"}, {"mTrackName", "c64"}, {"mPos", "v1"}, {"mLocalVel", "v1"}, {"mLocalAccel", "v1"},
		{"mOri", "v3"}, {"mLocalRot", "v1"}, {"mLocalRotAccel", "v1"}, {"mGear", "i"}, {"mEngineRPM", "d"},
		{"mEngineWaterTemp", "d"}, {"mEngineOilTemp", "d"}, {"mClutchRPM", "d"}, {"mUnfilteredThrottle", "d"},
		{"mUnfilteredBrake", "d"}, {"mUnfilteredSteering", "d"}, {"mUnfilteredClutch", "d"},
		{"mFilteredThrottle", "d"}, {"mFilteredBrake", "d"}, {"mFilteredSteering", "d"}, {"mFilteredClutch", "d"},
		{"mSteeringShaftTorque", "d"}, {"mFront3rdDeflection", "d"}, {"mRear3rdDeflection", "d"},
		{"mFrontWingHeight", "d"}, {"mFrontRideHeight", "d"}, {"mRearRideHeight", "d"}, {"mDrag", "d"},
		{"mFrontDownforce", "d"}, {"mRearDownforce", "d"}, {"mFuel", "d"}, {"mEngineMaxRPM", "d"},
		{"mScheduledStops", "b"}, {"mOverheating", "b"}, {"mDetached", "b"}, {"mHeadlights", "b"},
		{"mDentSeverity", "c8"}, {"mLastImpactET", "d"}, {"mLastImpactMagnitude", "d"}, {"mLastImpactPos", "v1"},
		{"mEngineTorque", "d"}, {"mCurrentSector", "i"}, {"mSpeedLimiter", "b"}, {"mMaxGears", "b"},
		{"mFrontTireCompoundIndex", "b"}, {"mRearTireCompoundIndex", "b"}, {"mFuelCapacity", "d"},
		{"mFrontFlapActivated", "b"}, {"mRearFlapActivated", "b"}, {"mRearFlapLegalStatus", "b"},
		{"mIgnitionStarter", "b"}, {"mFrontTireCompoundName", "c18"}, {"mRearTireCompoundName", "c18"},
		{"mSpeedLimiterAvailable", "b"}, {"mAntiStallActivated", "b"}, {"mUnused", "c2"},
		{"mVisualSteeringWheelRange", "f"}, {"mRearBrakeBias", "d"}, {"mTurboBoostPressure", "d"},
		{"mPhysicsToGraphicsOffset", "f3"}, {"mPhysicalSteeringWheelRange", "f"}, {"mDeltaBest", "d"},
		{"mBatteryChargeFraction", "d"}, {"mElectricBoostMotorTorque", "d"}, {"mElectricBoostMotorRPM", "d"},
		{"mElectricBoostMotorTemperature", "d"}, {"mElectricBoostWaterTemperature", "d"},
		{"mElectricBoostMotorState", "b"}, {"mLapInvalidated", "b"}, {"mABSActive", "b"}, {"mTCActive", "b"},
		{"mSpeedLimiterActive", "b"}, {"mWiperState", "b"}, {"mTC", "b"}, {"mTCMax", "b"}, {"mTCSlip", "b"},
		{"mTCSlipMax", "b"}, {"mTCCut", "b"}, {"mTCCutMax", "b"}, {"mABS", "b"}, {"mABSMax", "b"},
		{"mMotorMap", "b"}, {"mMotorMapMax", "b"}, {"mMigration", "b"}, {"mMigrationMax", "b"},
		{"mFrontAntiSway", "b"}, {"mFrontAntiSwayMax", "b"}, {"mRearAntiSway", "b"}, {"mRearAntiSwayMax", "b"},
		{"mLiftAndCoastProgress", "b"}, {"mTrackLimitsSteps", "b"}, {"mRegen", "f"}, {"mStateOfCharge", "f"},
		{"mVirtualEnergy", "f"}, {"mTimeGapCarAhead", "f"}, {"mTimeGapCarBehind", "f"},
		{"mTimeGapPlaceAhead", "f"}, {"mTimeGapPlaceBehind", "f"}, {"mVehicleModel", "c30"},
		{"mVehicleClass", "b"}, {"mVehicleChampionship", "b"}, {"mExpansion", "c20"}, {"mWheels", "s:Wheel*4"},
	})
	vehScoringT = define("VehicleScoring", []member{
		{"mID", "i"}, {"mDriverName", "c32"}, {"mVehicleName", "c64"}, {"mTotalLaps", "h"}, {"mSector", "b"},
		{"mFinishStatus", "b"}, {"mLapDist", "d"}, {"mPathLateral", "d"}, {"mTrackEdge", "d"},
		{"mBestSector1", "d"}, {"mBestSector2", "d"}, {"mBestLapTime", "d"}, {"mLastSector1", "d"},
		{"mLastSector2", "d"}, {"mLastLapTime", "d"}, {"mCurSector1", "d"}, {"mCurSector2", "d"},
		{"mNumPitstops", "h"}, {"mNumPenalties", "h"}, {"mIsPlayer", "b"}, {"mControl", "b"}, {"mInPits", "b"},
		{"mPlace", "b"}, {"mVehicleClass", "c32"}, {"mTimeBehindNext", "d"}, {"mLapsBehindNext", "i"},
		{"mTimeBehindLeader", "d"}, {"mLapsBehindLeader", "i"}, {"mLapStartET", "d"}, {"mPos", "v1"},
		{"mLocalVel", "v1"}, {"mLocalAccel", "v1"}, {"mOri", "v3"}, {"mLocalRot", "v1"}, {"mLocalRotAccel", "v1"},
		{"mHeadlights", "b"}, {"mPitState", "b"}, {"mServerScored", "b"}, {"mIndividualPhase", "b"},
		{"mQualification", "i"}, {"mTimeIntoLap", "d"}, {"mEstimatedLapTime", "d"}, {"mPitGroup", "c24"},
		{"mFlag", "b"}, {"mUnderYellow", "b"}, {"mCountLapFlag", "b"}, {"mInGarageStall", "b"},
		{"mUpgradePack", "c16"}, {"mPitLapDist", "f"}, {"mBestLapSector1", "f"}, {"mBestLapSector2", "f"},
		{"mSteamID", "q"}, {"mVehFilename", "c32"}, {"mAttackMode", "h"}, {"mFuelFraction", "b"},
		{"mDRSState", "b"}, {"mExpansion", "c4"},
	})
	scoringInfoT = define("ScoringInfo", []member{
		{"mTrackName", "c64"}, {"mSession", "i"}, {"mCurrentET", "d"}, {"mEndET", "d"}, {"mMaxLaps", "i"},
		{"mLapDist", "d"}, {"mResultsStreamPointer", "c8"}, {"mNumVehicles", "i"}, {"mGamePhase", "b"},
		{"mYellowFlagState", "b"}, {"mSectorFlag", "c3"}, {"mStartLight", "b"}, {"mNumRedLights", "b"},
		{"mInRealtime", "b"}, {"mPlayerName", "c32"}, {"mPlrFileName", "c64"}, {"mDarkCloud", "d"},
		{"mRaining", "d"}, {"mAmbientTemp", "d"}, {"mTrackTemp", "d"}, {"mWind", "v1"}, {"mMinPathWetness", "d"},
		{"mMaxPathWetness", "d"}, {"mGameMode", "b"}, {"mIsPasswordProtected", "b"}, {"mServerPort", "h"},
		{"mServerPublicIP", "i"}, {"mMaxPlayers", "i"}, {"mServerName", "c32"}, {"mStartET", "f"},
		{"mAvgPathWetness", "d"}, {"mSessionTimeRemaining", "f"}, {"mTimeOfDay", "f"}, {"mIsFixedSetup", "b"},
		{"mTrackGripLevel", "b"}, {"mCloudCoverage", "b"}, {"mTrackLimitsStepsPerPenalty", "b"},
		{"mTrackLimitsStepsPerPoint", "b"}, {"mExpansion", "c187"}, {"mVehiclePointer", "c8"},
	})
	appStateT = define("ApplicationState", []member{
		{"mAppWindow", "q"}, {"mWidth", "i"}, {"mHeight", "i"}, {"mRefreshRate", "i"}, {"mWindowed", "i"},
		{"mOptionsLocation", "b"}, {"mOptionsPage", "c31"}, {"mExpansion", "c204"},
	})
	genericT = define("Generic", []member{{"events", "c64"}, {"gameVersion", "i"}, {"FFBTorque", "f"}, {"appInfo", "s:ApplicationState"}})
	pathsT   = define("Paths", []member{{"userData", "c260"}, {"customVariables", "c260"}, {"stewardResults", "c260"},
		{"playerProfile", "c260"}, {"pluginsFolder", "c260"}})
	scoringT = define("ScoringData", []member{{"scoringInfo", "s:ScoringInfo"}, {"scoringStreamSize", "c12"},
		{"vehScoringInfo", "s:VehicleScoring*104"}, {"scoringStream", "c65536"}})
	telemDataT = define("TelemetryData", []member{{"activeVehicles", "b"}, {"playerVehicleIdx", "b"},
		{"playerHasVehicle", "b"}, {"telemInfo", "s:VehicleTelemetry*104"}})
	objectT = define("ObjectOut", []member{{"generic", "s:Generic"}, {"paths", "s:Paths"}, {"scoring", "s:ScoringData"},
		{"telemetry", "s:TelemetryData"}})
)

// The places SetupMan reads.
var (
	mapSize       = objectT.size
	offAppLoc     = objectT.at("generic.appInfo.mOptionsLocation")
	offAppWindow  = objectT.at("generic.appInfo.mAppWindow")
	offVersion    = objectT.at("generic.gameVersion")
	offUserData   = objectT.at("paths.userData")
	offInfo       = objectT.at("scoring.scoringInfo")
	offVehScoring = objectT.at("scoring.vehScoringInfo")
	offPlayerIdx  = objectT.at("telemetry.playerVehicleIdx")
	offHasVehicle = objectT.at("telemetry.playerHasVehicle")
	offTelem      = objectT.at("telemetry.telemInfo")
	maxVehicles   = 104
)
