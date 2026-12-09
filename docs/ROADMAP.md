# Roadmap

Where SetupMan is heading. Plans change with what testers report, so nothing below has a date.
Have an idea? [Suggest it](https://github.com/LaurensVR3/SetupMan/issues/new?template=4-idea.yml).

## In testing

Everything in 1.1 works on the developer's sim rig. These need players most:

- **Video telemetry**, new in 1.1: OBS versions, graphics cards (NVIDIA, AMD, Intel), screen sizes and games other than ACC
  and AC Rally; game-only recording with Source Record while streaming; auto sync with other HUDs and dashboards.
- **Le Mans Ultimate**, new in 1.0.10: setups, changing values, laps and telemetry with other cars and tracks, and whether
  the values SetupMan shows next to changed steps match the game.
- **iRacing, RaceRoom and Automobilista 2**, new in 1.0.13 and not yet driven at all: whether setups appear under the right car
  and track, laps and telemetry are recorded, and iRacing's values match its garage.
- **The optimal lap**, new in 1.1.5: whether the joins look right on your laps, most of all older ACC laps without a car
  position, and the video version with your recordings.
- **Cars, tracks and mods** nobody has tried: values, limits, names, lap recording and the 3D view.
- **AC Rally stages**: whether each stage is found on the map, and whether resets are marked where they were.
- **AC EVO and AC Rally limits**, after an update of the game.
- **Other PCs**: Windows 10, multiple monitors, VR, and frame rate with SetupMan running.
- **Timed race end from the race leader** (ACC) in races with several classes.

What to test first, with steps: [Help test SetupMan](https://github.com/LaurensVR3/SetupMan/wiki/Help-test-SetupMan).

## Planned

- **The last AC EVO setting names**, so every value can be changed.
- **More ACC limits**: all settings of the cars that have only part of them.
- **More external platforms** next to Low Fuel Motorsport.

## Being considered

- Project Motor Racing.
- Changing values of iRacing, RaceRoom and AMS2 setups, if their file formats ever become readable.

## Done

- **1.1.5**: the optimal lap (your laps of one session pieced together only where the car was in the same state; in the graphs,
  2D, 3D, as the reference lap and on video), an Optimal lap button per session; AC EVO 0.10 (limits of the new build with six
  new cars, its new setup files, free roam) and Le Mans Ultimate v1.5; a setup file that has not changed is never a new version.
- **1.1.0**: video telemetry with OBS Studio (recording started and stopped by SetupMan, game only with Source Record, laps played
  in step with the telemetry side by side or as a see-through or split overlay, auto sync from the game's lap timer, sound per lap,
  kept laps within a disk limit, videos in data packs); graphs dragged along the lap and clicked to play from there; data pack laps
  picked from one table of all laps; Settings → Telemetry split into 3D track view, Games and Video.
- **1.0.13**: iRacing, RaceRoom and Automobilista 2 (setups with every version, laps, telemetry, fuel advice; untested).
- **1.0.10**: Le Mans Ultimate (setups, changing values, folder management, laps, telemetry, 3D, data packs); each run out of
  the pits shown as its own stint; AC Rally stage names with capitals.
- **1.0**: AC EVO and AC Rally driven, recorded and analysed; AC telemetry recording; limits per car; 3D for modded tracks, street
  circuits and rally stages; resets to the track marked; backup folder that keeps itself up to date, restoring telemetry; deleting
  telemetry to the Recycle Bin; saved data packs; LFM under External platforms; private log.
- **0.25**: data packs.
- **0.24**: telemetry suite (ACC MoTeC files linked to sessions and setups, lap analysis of up to four laps,
  official turn numbers, time gained or lost per turn), 3D track view on real terrain, session and reference
  laps, race prep ranking setups by tyre temperature, pit stops planned with a standing time.
- **0.23**: public release, feedback forms, race prep (best setup for the session, fuel
  plan), setup recognition from the pit strategy, LFM next race.
- **Earlier**: setup library with every version and family trees, compare and similarity, change values,
  fuel calculator, lap recording, pit stop advice on a second screen, naming standard and auto-rename,
  temperature adjustment, sharing, folder management with backups, full backups, network access with PIN.
