# Game compatibility

What SetupMan can do per game, and how well each part has been tested. The same feature table is in the
app (Settings → About).

## Testing status

Everything below was tested on **one** sim rig. Other PCs, cars, tracks and mods still need players.

| Game | Status | Tested with |
|---|---|---|
| **Assetto Corsa Competizione** | Sim rig and online races: setups, laps, pit stops, telemetry, 3D, race prep | ACC 1.10.4 (Steam), November and December 2026 |
| **Assetto Corsa** | Sim rig: setups, limits, laps, telemetry, 3D | Steam version, November and December 2026 |
| **Assetto Corsa EVO** | Sim rig: setups, changed setups loaded in the game, laps, pit lane, fuel, telemetry, 3D | Steam version, December 2026 |
| **Assetto Corsa Rally** | Sim rig: setups, stages driven and compared, telemetry, 3D on real roads | Version 0.7, December 2026 |
| **Le Mans Ultimate** | New, in testing. Sim rig: setups read, changed and loaded in the game, laps, out-laps and pit laps, telemetry, 3D | Steam version (game build 14200), December 2026 |
| **iRacing** | New, **not tested in the game**: built from the iRacing SDK and open-source tools, checked with shared setups, exported setup pages and a simulation of its live data | Not yet |
| **RaceRoom** | New, **not tested in the game**: built from Sector3's r3e-api (version 3.6) and open-source tools, checked with shared setups, the game's car list and a simulation of its live data | Not yet |
| **Automobilista 2** | New, **not tested in the game**: built from Reiza's shared memory header (version 14) and open-source tools, checked with shared setups and a simulation of its live data | Not yet |

Tested with another version, or found something that differs? Please send a
[test report](https://github.com/LaurensVR3/SetupMan/issues/new?template=3-test-report.yml): about ten minutes of driving is
enough, and "everything works" is a useful report too. [What to test first](https://github.com/LaurensVR3/SetupMan/wiki/Help-test-SetupMan).

## Features per game

| Feature | ACC | AC | AC EVO | AC Rally | LMU | iRacing | RaceRoom | AMS2 |
|---|:-:|:-:|:-:|:-:|:-:|:-:|:-:|:-:|
| Read, compare and keep every version | ✓ | ✓ | ✓ | ✓ | ✓ | Values once iRacing has shown them | Kept; values encrypted | Kept; values encrypted |
| Change values | ✓ | ✓ | Most settings | Numbers, game closed | In steps | – | – | – |
| Values in real units (degrees, mm, N/m) | ✓ | With AC installed | ✓ | ✓ | As the game shows them | As the game shows them | – | – |
| Limits of the car | Marked; all of six cars, part of most | Refused; with AC installed | Refused (71 cars) | Marked (20 cars) | – | – | – | – |
| Choose which setups the game lists | ✓ | ✓ | ✓ | – | ✓ | ✓ | ✓ | – |
| Rename, remove duplicates, naming standard | ✓ | ✓ | ✓ | – | ✓ | ✓ | Names start with the car | – |
| Record laps or stages | ✓ | No valid-lap flag | ✓ | ✓ | ✓ | Valid: no incident, not off track | ✓ | ✓ |
| Recognise the setup driven | ✓ | ✓ | By its values | Chosen by hand | The file LMU opened last | The setup iRacing reports | The file RaceRoom opened last | The file AMS2 saved or opened last |
| Pit stop advice | ✓ | ✓ | ✓ | No pit stops | Fuel; pressures with your own target | Fuel (no live tyre pressures) | Fuel; pressures with your own target | Fuel; pressures with your own target |
| Adjust for temperature | ✓ | ✓ | – | – | – | – | – | – |
| Race prep and fuel calculator | ✓ | ✓ | ✓ | No fuel use | ✓ | ✓ | ✓ | ✓ |
| Telemetry and lap analysis | From its MoTeC files | Recorded by SetupMan | From its MoTeC files | Recorded by SetupMan | Recorded by SetupMan | Recorded by SetupMan | Recorded by SetupMan | Recorded by SetupMan |
| Extra telemetry log (car position, slip, tyres) | ✓ | ✓ | ✓ | ✓ | ✓ | No car position | ✓ | ✓ |
| 3D view on a real map | ✓ | ✓ | ✓ | ✓ | ✓ | From the worked-out line | ✓ | ✓ |
| Data packs: share and import setups and laps | ✓ | ✓ | ✓ | – | ✓ | ✓ | ✓ | – |
| Video telemetry with OBS (new in 1.1) | ✓ | Not tried yet | Not tried yet | ✓ | Not tried yet | Not tried yet | Not tried yet | Not tried yet |
| Backups: setups folder and telemetry files | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | Made; restored by hand |
| Timed race end from the race leader | ✓ | – | – | – | – | – | – | – |

Notes:

- **AC Rally** keeps all setups in one save file. SetupMan can change the numbers of a setup in it, only with the
  game closed and after a backup; new setups are made in the game.
  It is a rally game: no pit stops, so no fuel plans or pit stop advice.
- **AC real units** come from the car data of the installed game; on a PC without AC the values stay as
  stored in the setup file.
- **AC lap recording**: AC does not report whether a lap was valid, so every lap counts.
- **AC Rally** has no official documentation of its live data: SetupMan records stages from the fields the community found the
  game fills (stage clock, distance, position, car physics). Its game models no fuel use or tyre wear.
- **Limits**: *refused* means a value outside is not accepted, *marked* means it is shown in orange. In AC EVO the limits belong to
  one build of the game: after an update they are marked until they are checked again. Fuel in AC is only marked.
- **AC EVO** does not show which setup you opened, so SetupMan goes by the values: setups with equal values can't be told apart.
- **Telemetry** reads the MoTeC files ACC and AC EVO write (never changed; moved to the Recycle Bin only when you delete them). AC writes none, so SetupMan
  records it itself. The same goes for AC Rally, where a stage counts as a lap.
- **Le Mans Ultimate** only shares its live data with **Settings → Gameplay → Enable Plugins** switched on (restart LMU
  after switching it on). Without it SetupMan shows a notice and records no laps or telemetry. LMU's own telemetry
  recording is not needed: its files are in a format SetupMan can't read, so SetupMan records LMU itself, like AC.
- **LMU setups** store a step number per setting. SetupMan changes the steps and shows the value the game will show where
  your other setups of that car tell it. LMU keeps the setups of every car of a track in one folder; folder management only
  hides or shows the setups of the car you choose.
- **LMU laps**: LMU gives no lap time for an out-lap, a lap ending in the pit lane or a lap with a track-limits cut. SetupMan
  times those laps itself and marks them, so they never count as a best lap. LMU has no known tyre pressure target, so the
  pressure advice waits until you set your own in Settings → Games.
- **iRacing, RaceRoom and AMS2** encrypt their setup files. SetupMan keeps every file and version, backs them up and
  exports the real files, but can't change values. Setups whose values are unknown are compared by their file only: a question
  mark on the similarity map, and only identical files count as duplicates.
- **iRacing values**: click **Export** in iRacing's garage after saving a setup (SetupMan reads the page iRacing writes next to it),
  or drive with the setup unchanged (SetupMan reads the values iRacing reports, also from its telemetry files afterwards). iRacing
  has no valid-lap flag and no live tyre pressures; it reports which setup is loaded. Setups get a track from a folder or file
  name that names it, else they are for any track.
- **RaceRoom** names setup files after the car; SetupMan reads the car from the name with the game's own car list, and keeps the
  car at the start when renaming. RaceRoom reports no air or track temperature.
- **AMS2** needs **Options → System → Shared Memory: Project CARS 2**. Its setup files have names that say neither car nor track:
  SetupMan learns them from the setups AMS2 saves or opens during a session. SetupMan never writes into AMS2's setups folder.
- **Program names** of iRacing, RaceRoom and AMS2 are taken from CrewChief and not yet confirmed on a PC with the games.
- **3D view**: for places that exist in real life. 24 circuits are included; other circuits, street circuits and rally
  stages are looked up on OpenStreetMap data once, from a driven lap or stage.

See the [roadmap](ROADMAP.md) for what is planned per game.
