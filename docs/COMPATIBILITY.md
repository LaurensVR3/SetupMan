# Game compatibility

What SetupMan can do per game, and how well each part has been tested. The same feature table is in the
app (Settings → About).

## Testing status

| Game | Status | Tested with |
|---|---|---|
| **Assetto Corsa Competizione** | **Tested on a sim rig**: four test rounds and online races | ACC 1.10.4 (Steam), November 2026 |
| **Assetto Corsa** | **Driven on a sim rig**: laps, telemetry, 3D | Steam version, November 2026 |
| **Assetto Corsa EVO** | **Driven on a sim rig**: laps, pit lane, fuel, telemetry, 3D; loading a changed setup is being retested | Steam version, November 2026 |
| **Assetto Corsa Rally** | **One stage driven on a sim rig**: time and telemetry; loading a changed setup is being retested | Version 0.7, November 2026 |

Tested with another version, or found something that differs? Please send a
[test report](https://github.com/LaurensVR3/SetupMan/issues/new?template=3-test-report.yml): it takes about
ten minutes of driving and is the fastest way to move a game up this table.

## Features per game

| Feature | ACC | AC | AC EVO | AC Rally |
|---|:-:|:-:|:-:|:-:|
| Read, compare and keep every version | ✓ | ✓ | ✓ | ✓ |
| Change values | ✓ | ✓ | Most settings | Numbers, game closed |
| Values in real units (degrees, mm, N/m) | ✓ | With AC installed | ✓ | ✓ |
| Choose which setups the game lists | ✓ | ✓ | ✓ | – |
| Rename, remove duplicates, naming standard | ✓ | ✓ | ✓ | – |
| Record laps or stages | ✓ | No valid-lap flag | ✓ | ✓ |
| Recognise the setup driven | ✓ | ✓ | ✓ | Chosen by hand |
| Pit stop advice | ✓ | ✓ | ✓ | No pit stops |
| Adjust for temperature | ✓ | ✓ | – | – |
| Race prep and fuel calculator | ✓ | ✓ | ✓ | No fuel use |
| Telemetry and lap analysis | From its MoTeC files | Recorded by SetupMan | From its MoTeC files | Recorded by SetupMan |
| Extra telemetry log (car position, slip, tyres) | ✓ | ✓ | ✓ | ✓ |
| 3D view on a real map | ✓ | ✓ | ✓ | ✓ |
| Data packs: share and import setups and laps | ✓ | ✓ | ✓ | – |
| Backups: setups folder and telemetry files | ✓ | ✓ | ✓ | ✓ |
| Timed race end from the race leader | ✓ | – | – | – |

Notes:

- **AC Rally** keeps all setups in one save file. SetupMan can change the numbers of a setup in it, only with the
  game closed and after a backup; new setups are made in the game.
  It is a rally game: no pit stops, so no fuel plans or pit stop advice.
- **AC real units** come from the car data of the installed game; on a PC without AC the values stay as
  stored in the setup file.
- **AC lap recording**: AC does not report whether a lap was valid, so every lap counts.
- **AC Rally** has no official documentation of its live data: SetupMan records stages from the fields the community found the
  game fills (stage clock, distance, position, car physics). Its game models no fuel use or tyre wear.
- **Telemetry** reads the MoTeC files ACC and AC EVO write (only read, never changed). AC writes none, so SetupMan
  records it itself. The same goes for AC Rally, where a stage counts as a lap.
- **3D view**: for places that exist in real life. 24 circuits and the Ransbysätter rally area are included; other circuits,
  street circuits and rally stages are looked up in OpenStreetMap once, from a driven lap or stage.

See the [roadmap](ROADMAP.md) for what is planned per game.
