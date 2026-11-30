# Game compatibility

What SetupMan can do per game, and how well each part has been tested. The same feature table is in the
app (Settings → About).

## Testing status

| Game | Status | Tested with |
|---|---|---|
| **Assetto Corsa Competizione** | **Tested on a sim rig**: four test rounds and online races | ACC 1.10.4 (Steam), November 2026 |
| **Assetto Corsa** | Built and unit-tested on real setup files; **needs players** to drive with it | Setup files from a real installation |
| **Assetto Corsa EVO** | Built from real setup files and public information; **needs players** | Setup files from a real installation |
| **Assetto Corsa Rally** | Built from a real save file; **needs players** | One save file from a real installation |

Tested with another version, or found something that differs? Please send a
[test report](https://github.com/LaurensVR3/SetupMan/issues/new?template=3-test-report.yml): it takes about
ten minutes of driving and is the fastest way to move a game up this table.

## Features per game

| Feature | ACC | AC | AC EVO | AC Rally |
|---|:-:|:-:|:-:|:-:|
| Read, compare and keep every version | ✓ | ✓ | ✓ | ✓ |
| Change values | ✓ | ✓ | Most settings | Numbers, game closed |
| Values in real units (degrees, mm, N/m) | ✓ | With AC installed | ✓ | As stored |
| Choose which setups the game lists (folder management) | ✓ | ✓ | ✓ | – |
| Rename, remove duplicates, naming standard | ✓ | ✓ | ✓ | – |
| Record laps and recognise the setup driven | ✓ | No valid-lap flag | To be tested | – |
| Pit stop advice (second screen) | ✓ | ✓ | To be tested | – |
| Adjust for temperature | ✓ | ✓ | – | – |
| Race prep and fuel calculator | ✓ | ✓ | ✓ | – |
| Share and import | ✓ | ✓ | ✓ | – |
| Download and backups | ✓ | ✓ | ✓ | ✓ |
| Telemetry: lap analysis | ✓ | Recorded by SetupMan | ✓ | Recorded by SetupMan (a stage counts as a lap) |
| 3D track view | ✓ | – | – | – |
| Timed race end from the race leader | ✓ | – | – | – |

Notes:

- **AC Rally** keeps all setups in one save file. SetupMan can change the numbers of a setup in it, only with the
  game closed and after a backup; new setups are made in the game.
  It is a rally game: no pit stops, so no fuel plans or pit stop advice.
- **AC real units** come from the car data of the installed game; on a PC without AC the values stay as
  stored in the setup file.
- **AC lap recording**: AC does not report whether a lap was valid, so every lap counts.
- **AC EVO live data** follows the interface its developer published; it still has to be tested on track.
  **AC Rally** has no official documentation either: SetupMan records stages from the fields the community found the
  game fills (stage clock, distance, position, car physics). Its game models no fuel use or tyre wear. Not driven yet.
- **Telemetry** reads the MoTeC files ACC and AC EVO write (only read, never changed). AC writes none, so SetupMan
  records AC's telemetry itself.
- **3D track view**: 24 circuits that have race track lines in OpenStreetMap; Mount Panorama does not.

See the [roadmap](ROADMAP.md) for what is planned per game.
