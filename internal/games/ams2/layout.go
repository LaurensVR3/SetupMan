package ams2

// AMS2's live data (D-283): the shared memory block "$pcars2$" that AMS2 makes when Options → System → Shared
// Memory is set to "Project CARS 2". Layout from Reiza's SharedMemory.h, version 14 (published with the game and
// in the open-source projects CREST2-AMS2 and CrewChief); the offsets below were worked out from that header with
// its natural alignment and checked against CrewChief's struct. Later versions add members at the end only.

const (
	mapName       = "$pcars2$"
	layoutVersion = 14    // SHARED_MEMORY_VERSION this layout was written from
	blockSize     = 20700 // sizeof(SharedMemory) in version 14

	oVersion         = 0
	oGameState       = 8
	oSessionState    = 12
	oViewedIndex     = 20
	oNumParticipants = 24
	oParticipants    = 28 // ParticipantInfo[64], 100 bytes each
	participantSize  = 100
	maxParticipants  = 64

	// ParticipantInfo members
	pIsActive     = 0
	pWorldPos     = 68 // float[3]
	pLapDistance  = 80
	pLapsComplete = 88
	pCurrentLap   = 92

	oUnfThrottle       = 6428
	oUnfBrake          = 6432
	oUnfSteering       = 6436
	oUnfClutch         = 6440
	oCarName           = 6444 // char[64]
	oCarClassName      = 6508 // char[64]
	oLapsInEvent       = 6572
	oTrackLocation     = 6576 // char[64]
	oTrackVariation    = 6640 // char[64]
	oTrackLength       = 6704
	oLapInvalidated    = 6712 // bool
	oLastLapTime       = 6720
	oCurrentTime       = 6724
	oEventTimeLeft     = 6740
	oPitMode           = 6808
	oFuelLevel         = 6840 // 0 … 1 of the tank
	oFuelCapacity      = 6844 // litres
	oSpeed             = 6848 // m/s
	oRpm               = 6852
	oGear              = 6876
	oAngularVelocity   = 6944 // float[3], rad/s
	oLocalAccel        = 6956 // float[3], m/s²
	oTyreTemp          = 7072 // float[4], °C
	oTyreWear          = 7136
	oBrakeTemp         = 7184 // float[4], °C
	oAmbientTemp       = 7292
	oTrackTemp         = 7296
	oRainDensity       = 7300
	oSequence          = 7320
	oSuspensionTravel  = 7340 // float[4], m
	oAirPressure       = 7372 // float[4], tyre pressures (PSI by the header)
	oTransTrackLoc     = 19252
	oTransTrackVar     = 19316
	oBrakeBias         = 19380
	oTyreCompound      = 19388 // char[4][40]
	oSessionDuration   = 20576 // minutes, 0 = a race over laps
	oAntiLockSetting   = 20660
	oTractionSetting   = 20664
	tyreCompoundLength = 40
)

// game states (eGameState) and sessions (eSessionState), pit modes (ePitMode)
const (
	gameExited       = 0
	gameFrontEnd     = 1
	gamePlaying      = 2
	gamePaused       = 3
	gameMenuTicking  = 4
	gameRestarting   = 5
	gameReplay       = 6
	gameFrontReplay  = 7
	pitInPit         = 2
	pitInGarage      = 4
	pitDrivingIn     = 1
	pitDrivingOut    = 3
	pitDrivingOutGar = 5
)
