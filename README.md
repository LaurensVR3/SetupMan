<p align="center"><img src="docs/images/logo.svg" width="88" height="88" alt="SetupMan logo"></p>

<h1 align="center">SetupMan</h1>

<p align="center"><b>Every version of every setup, the laps you drove with it,<br>and the fuel and tyre pressures for your next stint.</b></p>

<p align="center">Free setup manager and telemetry tool for Assetto Corsa Competizione, Assetto Corsa, AC EVO, AC Rally and Le Mans Ultimate, with first support for iRacing, RaceRoom and Automobilista 2.</p>

<p align="center">
  <a href="https://github.com/LaurensVR3/SetupMan/releases/latest/download/SetupMan.exe"><img alt="Download SetupMan for Windows" src="docs/images/download.svg" width="300" height="60"></a>
</p>

<p align="center">
  <a href="https://github.com/LaurensVR3/SetupMan/releases/latest"><img alt="Latest version" src="https://img.shields.io/github/v/release/LaurensVR3/SetupMan?label=latest&color=2ea44f"></a>
  <img alt="Windows 10 and 11" src="https://img.shields.io/badge/Windows-10%20%7C%2011-0078D6">
  <a href="https://github.com/LaurensVR3/SetupMan/actions/workflows/ci.yml"><img alt="Tests" src="https://github.com/LaurensVR3/SetupMan/actions/workflows/ci.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="MIT licence" src="https://img.shields.io/badge/licence-MIT-blue"></a>
</p>

<p align="center">
  <a href="docs/INSTALL.md"><b>Install guide</b></a> ·
  <a href="docs/COMPATIBILITY.md"><b>Supported games</b></a> ·
  <a href="docs/PRIVACY.md"><b>Privacy</b></a> ·
  <a href="docs/ROADMAP.md"><b>Roadmap</b></a> ·
  <a href="https://github.com/LaurensVR3/SetupMan/wiki"><b>Wiki</b></a> ·
  <a href="https://github.com/LaurensVR3/SetupMan/discussions"><b>Discussions</b></a>
</p>

> [!NOTE]
> SetupMan runs next to ACC, AC, AC EVO, AC Rally and Le Mans Ultimate on the developer's sim rig, in practice and in online ACC races on Low Fuel Motorsport: more than 500 laps
> and 90 sessions recorded, 900 setups kept with every version, 1,200 telemetry files (22 GB) and the first lap videos. Every
> change passes more than 400 automated tests and a rig test list of about 100 checks, and every design decision is written down
> (300+ in the [spec](SetupMan%20Spec.md)). The screenshots on this page are the developer's own data.
>
> **More drivers make it better, most of all in Le Mans Ultimate, iRacing, RaceRoom and Automobilista 2.** LMU has been
> driven less than the Assetto Corsa games, and iRacing, RaceRoom and AMS2 are built from the games' documentation and
> open-source tools and are waiting for their first drivers. A short [test report](https://github.com/LaurensVR3/SetupMan/issues/new?template=3-test-report.yml)
> ("everything worked" counts too), a [problem](https://github.com/LaurensVR3/SetupMan/issues/new?template=1-problem.yml),
> an [idea](https://github.com/LaurensVR3/SetupMan/issues/new?template=4-idea.yml) or a post in the
> [Discussions](https://github.com/LaurensVR3/SetupMan/discussions) all help. What to try first:
> [Help test SetupMan](https://github.com/LaurensVR3/SetupMan/wiki/Help-test-SetupMan). Want to build with us? See
> [Contributing](CONTRIBUTING.md).

![Video telemetry: two laps at Laguna Seca as a split overlay, the left half one lap, the right half the other, with speed, gear and the gap on the picture](docs/images/lap-video.jpg)

## What it does

<table>
<tr>
<td width="50%" valign="top">
<img src="docs/images/compare.jpg" alt="Compare two setups: only the differences"><br>
<b>Never lose a setup again.</b> Every change you save in the game is kept as a version, with a family tree
of where each setup came from. Compare any two setups and see only what differs.
</td>
<td width="50%" valign="top">
<img src="docs/images/race-prep.jpg" alt="Race prep: your setups ranked for the session, with the fuel plan"><br>
<b>Race prep in one click.</b> Pick car, track and session: your setups are ranked by tyre temperature and
lap time, with the pressure change for today's temperature and a complete fuel and pit stop plan.
</td>
</tr>
<tr>
<td width="50%" valign="top">
<img src="docs/images/telemetry-sessions.jpg" alt="Telemetry sessions with stints and setups per lap"><br>
<b>Telemetry linked to your setups.</b> From the MoTeC files of ACC and AC EVO, and recorded by SetupMan for AC,
AC Rally, Le Mans Ultimate, iRacing, RaceRoom and AMS2. Compare up to four laps or stages, turn by turn, also in 3D on the real track or road, or against your optimal lap.
</td>
<td width="50%" valign="top">
<img src="docs/images/lap-analysis-3d.jpg" alt="Lap analysis in 3D: two laps on the real track at Laguna Seca"><br>
<b>See what you did, not only the numbers.</b> New in 1.1: SetupMan has OBS record every lap and plays it in Lap
analysis, in step with the telemetry, side by side or on top of each other (above). Or put the laps on the real track
in 3D, turn by turn.
</td>
</tr>
<tr>
<td width="50%" valign="top">
<img src="docs/images/pit-stop.jpg" alt="The Pit stop page: fuel to add and tyre pressures to set"><br>
<b>On your second screen while you race.</b> Pit stop advice on a tablet or phone: fuel to add and tyre
pressures for the next stop, worked out from your last laps.
</td>
<td width="50%" valign="top">
<img src="docs/images/data-pack.jpg" alt="Creating a data pack: every lap in one table to filter and pick from"><br>
<b>Share laps and setups.</b> Data packs bundle setups, laps, telemetry and lap videos for team mates.<br><br>
<b>Your PC, your data.</b> Everything stays on your PC: no account, no tracking. SetupMan only reads your
setups folder until you allow more, and backs it up first.
</td>
</tr>
</table>

## Get started

1. **[Download `SetupMan.exe`](https://github.com/LaurensVR3/SetupMan/releases/latest/download/SetupMan.exe)**,
   put it in a folder of its own and double-click it.
2. Windows may warn that it doesn't know the program yet: **More info → Run anyway**
   ([why, and how to check the file](docs/INSTALL.md#the-windows-warnings)).
3. SetupMan opens in your browser and finds your installed games.

Upgrading, uninstalling and using a tablet: [installation guide](docs/INSTALL.md).

**Reference laps for ACC.** The [Shareables](Shareables) folder has data packs to import with **Settings → Data packs → Import data pack**, such as the [fastest laps of 22 tracks](https://github.com/LaurensVR3/SetupMan/raw/main/Shareables/LVR%2022%20tracks%20SetupMan%20pack%202026-11-25.zip) (26 laps, mostly Ferrari 296 GT3). Compare your own laps with them in Lap analysis, or make one your reference lap.
The Manual inside SetupMan (top bar → Manual) and the [wiki](https://github.com/LaurensVR3/SetupMan/wiki) explain every feature.

> **New in 1.1.5: the optimal lap.** The fastest lap you could really have driven: SetupMan pieces it together from your
> own laps of one session and setup version, joining two laps only where the car was in the same state (speed, gear, pedals
> and place on the track), so an early apex is never glued to a late one. In the graphs, 2D, 3D, as your reference lap and
> on video: [how it works](https://github.com/LaurensVR3/SetupMan/wiki/Optimal-lap). Also ready for AC EVO 0.10 and Le Mans
> Ultimate v1.5.
>
> **New in 1.1: video telemetry with OBS Studio** (opt-in). SetupMan starts and stops OBS for you, records only the game if
> you like (with the free Source Record plugin, also while you stream), and Lap analysis plays every lap in step with its
> telemetry: side by side, as a see-through or split overlay, at real speed or level on the track. Auto sync reads the
> game's own lap timer on the picture. A disk limit keeps your best and starred laps. Tested on the developer's rig with
> ACC and AC Rally on a 5120 × 1440 screen: [how to set it up](https://github.com/LaurensVR3/SetupMan/wiki/Video-telemetry).
>
> Earlier: **Le Mans Ultimate** (1.0.10; needs **Settings → Gameplay → Enable Plugins**), and **iRacing, RaceRoom and
> Automobilista 2** (1.0.13; built from the games' documentation, not driven yet; AMS2 needs **Options → System → Shared
> Memory: Project CARS 2**). What works per game: [supported games](docs/COMPATIBILITY.md).

## All features

**Setups**
- Shows your setups per game, car and track, with readable names and logos, and values as the game shows them.
- **Keeps every version** of every setup and shows where a setup came from (family tree with Q / R / endurance
  branches), with your notes. Your existing setups get a *probable* history, which you can correct.
- **Compares** setups side by side and finds identical and near-identical ones.
- **Changes values**, as a new version or a new setup. **Limits** per car: − and + follow the game's steps, and a value
  outside what the car allows is refused or marked ([per game](docs/COMPATIBILITY.md)).
- **Naming standard**: suggested names per setup or for a whole game at once (with a preview), rename by
  hand, or apply it to new in-game saves automatically (opt-in).
- **Adjust for temperature**: proposes tyre pressure and brake duct changes, learned from your own setups.
- **Folder management** (opt-in): the game only lists the setups you pick (see below).

**Driving and racing**
- **Records your laps and rally stages** while you drive: best and average, fuel per lap, temperatures and tyre pressures
  per setup version, and a report of every session with its stints (each run out of the pits is a stint of its own). The setup you drive is recognised from what the
  car reports; when several fit equally well, **Manual setup select** sets it with one click.
- **Pit stop advice** on a second screen, tablet or phone: fuel to add and tyre pressures for the next stop, from your
  last laps. In ACC it knows when the race leader gives you an extra lap.
- **Race prep**: ranks your setups for the session (tyres in the window first, then lap time), suggests the pressure
  change for the day's temperature, and plans fuel and pit stops. With your LFM ID it fills in your next
  Low Fuel Motorsport race.
- **Fuel calculator** for races (stops, pit window, formation lap) and qualifying, per car and track.

**Telemetry**
- Every lap linked to its session and setup, per stint when you swap setups. ACC and AC EVO write MoTeC files, which SetupMan
  reads; AC, AC Rally, Le Mans Ultimate, iRacing, RaceRoom and AMS2 are recorded by SetupMan (the files also open in MoTeC i2).
- **Lap analysis**: up to four laps along the distance, with the time difference, any channel, the track map with official turn
  numbers, tyres and brakes, and a table of time gained or lost per turn. Rally stages are compared by the position on the
  stage, with every reset to the track marked.
- **3D view** on real terrain: circuits, modded tracks, street circuits and rally stages that exist in real life.
- **Extra telemetry log**: car position, fuel, tyres, slip and more, which the games' own files lack.
- **Video telemetry** (opt-in) with OBS Studio: SetupMan starts and stops the recording (automatically from the pit lane, or with a
  keyboard shortcut, wheel button or the web button), and Lap analysis plays each lap with its telemetry on the picture, side by side
  or as a see-through or split overlay, in step with the graphs: drag the graphs along the lap, click one to play from there,
  choose whose sound you hear. Auto sync reads the game's own lap timer on the picture (you mark it once per car). Game only
  leaves out webcam and overlays, in every game, also while you stream. A disk limit keeps your best and starred laps and removes the rest.
- **Delete telemetry** you no longer need: files go to the Recycle Bin after you confirm, and laps you want to keep are cut out first.

**Sharing and safety**
- **Data packs**: setups, laps, telemetry and lap videos in one ZIP file for other SetupMan users, picked from one table of all
  your laps. Imported setups and laps carry an External badge: comparable with your own, never counted as yours.
- **Backups**: a backup folder of your choice (OneDrive, a NAS, a USB drive) that SetupMan keeps up to date by itself, complete
  backups as one file, and setups folder backups. Every restore can be undone.
- **On your network** (opt-in, with a PIN): phone, tablet or a second PC.


## Folder management

By default SetupMan only *reads* your setups folder. When you enable **Settings → Games → Folder management**:

1. SetupMan first creates a backup of the whole folder and verifies that every setup is stored in its library.
2. On a track page you select which setups the game lists (**Show only these in ACC**); the others are hidden
   from the game but stay stored in SetupMan, and can be shown again at any time (also older versions).
3. New setups you save in ACC are listed as "New setups saved in ACC", so you can keep or hide them.
4. Nothing changes while you are driving; changes wait until you stop.

**Settings → Backups & bin** lists your ACC setups folder backups. **Restore** puts the folder back exactly as it
was at that moment (every file, name and date); SetupMan creates a backup of the current state first, so a
restore can be undone too. These backups contain only the game folder, not SetupMan's own history and notes.

Every design decision is recorded in [`SetupMan Spec.md`](SetupMan%20Spec.md).

## Running SetupMan

The tray icon next to the clock: left-click opens SetupMan; right-click has **Start with Windows** and
**Stop SetupMan**. Closing the browser does not stop SetupMan.

Options (from a terminal):

```
SetupMan.exe --port 9000      use another port for this run (normally set in Settings → Network; default 8765)
SetupMan.exe --no-browser     don't open the browser (used by Start with Windows)
SetupMan.exe --no-tray        no tray icon; stop with Ctrl+C (for development)
```

All of SetupMan's data is in `%APPDATA%\SetupMan` (settings, the library with every setup version, backups,
the log `setupman.log`). What is stored and when SetupMan goes online: [Privacy and security](docs/PRIVACY.md).
The games' own telemetry files are never changed; only **Delete…** moves files, to the Recycle Bin, after you confirm.

## How "similar" is calculated

Every setting counts as one field (each wheel separately). The score is the percentage of fields that are
identical. Shown but not scored:
- the car name and the track BoP type;
- telemetry laps, the selected tyre set, and ACC's own fuel-per-lap estimate;
- values the game calculates itself: static camber, linear toe and rod length.

Unused pit-strategy slots are ignored.

## Build from source

Requires Go (`winget install GoLang.Go`), nothing else. See [CONTRIBUTING.md](CONTRIBUTING.md) for building,
testing, the code layout and pull requests. Every release is built by GitHub from this source, with a SHA256
checksum next to the download.

## Feedback

SetupMan is made by one sim racer and driven on a sim rig every day: ACC (also in online races), AC, AC EVO and AC Rally
regularly, **Le Mans Ultimate less often, and iRacing, RaceRoom and AMS2 not yet**. For those four games, players decide what
SetupMan becomes: tell what works, what doesn't, and what you would want it to do for you. Your PC, cars, tracks and mods are
different too, so reports from players make it better quickly. Developers are welcome too: see [Contributing](CONTRIBUTING.md). What helps most right now is on [Help test SetupMan](https://github.com/LaurensVR3/SetupMan/wiki/Help-test-SetupMan).
The easiest way to report: in SetupMan, **Settings → About → Feedback**. Each button opens a short form with your version filled in:

- **Report a problem**: something is wrong, missing or doesn't start;
- **A value differs from the game**: a number, limit or name on the Setup tab doesn't match the game's setup screen;
- **Send a test report**: tick what worked with a game (about ten minutes of driving);
- **Suggest an idea**.

Or [open an issue](https://github.com/LaurensVR3/SetupMan/issues/new/choose) here directly. The log file helps
most: Settings → About → **Open log folder**, then drag `setupman.log` into the form. Your Windows user name, computer name,
network addresses and network folders are left out; it does contain your setup names and the folders of your games.

Questions, or want to share how you use SetupMan? Join the [Discussions](https://github.com/LaurensVR3/SetupMan/discussions).

## Credits

- [Vue](https://vuejs.org), [Vue Router](https://router.vuejs.org) and [three.js](https://threejs.org) (MIT). Licences are in `internal/server/web/vendor`.
- 3D track view: race track lines © [OpenStreetMap](https://www.openstreetmap.org/copyright) contributors (ODbL); roads from
  [OpenFreeMap](https://openfreemap.org) © OpenMapTiles, data from OpenStreetMap;
  terrain from the open [Mapzen terrain tiles](https://registry.opendata.aws/terrain-tiles/) (SRTM, EU-DEM, USGS 3DEP and others);
  satellite photos from [MapTiler](https://www.maptiler.com) with your own key (loaded by your browser, never stored);
  offline aerial photos from PDOK (NL), Digitaal Vlaanderen and SPW Wallonie (BE), LVermGeo Rheinland-Pfalz (DE),
  basemap.at (AT), IGN (FR), PNOA / IGN (ES), GSI (JP) and USGS (US), each credited on the view as its licence asks.
- Official turn numbers: worked out from the circuit maps on [Wikimedia Commons](https://commons.wikimedia.org).
- Real setup values for every ACC car, and ACC's limits: the numbers from the open-source [Race Element](https://github.com/RiddleTime/Race-Element) project (GPL-3; only its data is used, not its code).
- Limits of AC EVO and AC Rally cars: the numbers in the games' own data (nothing else of the games is included). Limits of AC cars are read from the installed game.
- Le Mans Ultimate's live data: read as described in the header files that come with the game (`Support\SharedMemoryInterface`).
- iRacing's live data and telemetry files: read as described in the iRacing SDK (`irsdk_defines.h`); car names from the sample data of
  iracing-data-client; the garage's exported setup page as read by CarTunes.
- RaceRoom's live data: read as described in Sector3's [r3e-api](https://github.com/sector3studios/r3e-api) (MIT); car names from the game's own `r3e-data.json`.
- Automobilista 2's live data: read as described in Reiza's `SharedMemory.h` (version 14), with CREST2-AMS2 as a second source.
- Program names of iRacing, RaceRoom and AMS2, and how their live data behaves in practice: from [CrewChief](https://gitlab.com/mr_belowski/CrewChiefV4).
- AC Rally's live data: established by the community projects named in `internal/games/acr/stage.go`; AC EVO's was checked against acevo-shared-memory (MIT).
- [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) (pure Go SQLite), [fyne.io/systray](https://github.com/fyne-io/systray) and [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys).
- Brand logos are downloaded from [Wikimedia Commons](https://commons.wikimedia.org) when SetupMan runs, the iRacing logo from
  [iRacing's logo page](https://www.iracing.com/resources/logos/). They are trademarks of their owners and are only used to
  identify the cars and games.
