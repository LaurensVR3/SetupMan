# Privacy and security

Short version: **SetupMan runs on your PC, keeps everything on your PC and has no account, no tracking and
no analytics.** It only goes online for the few optional things listed below, and only for that one thing.

## What SetupMan stores, and where

Everything is in `%APPDATA%\SetupMan` on your own PC:

| File or folder | What it holds |
|---|---|
| `settings.json` | Your settings (game folders, initials, optional LFM ID and MapTiler key, network PIN, OBS address and password) |
| `library.db` | Every setup version, notes, family trees, laps and sessions |
| `backups\` | Backups of a game's setups folder (ZIP files) |
| `full-backups\` | Full SetupMan backups you made |
| `backup-folder.json` | Which backup folder you chose, if any |
| `telemetry\` | Extra telemetry logs, recorded AC, AC Rally, LMU, iRacing, RaceRoom and AMS2 sessions, kept laps and data pack telemetry |
| `learned-iracing.json`, `learned-ams2.json` | What SetupMan learned from these games: setup values iRacing showed, the cars and tracks of AMS2's setup files, car and track names |
| `maps\` | Terrain and offline aerial photos for the 3D track view |
| `logos\` | Logos of cars (Wikimedia Commons) and games (also copied from Steam on your PC, or iRacing's own logo download), cached |
| `setupman.log` | The log: what SetupMan saw of your games. Your Windows user name, computer name, network addresses and network folders are left out; setup names, the folders of your games and a 3D location you entered are in it |

Nothing is sent anywhere automatically. The log only leaves your PC if you attach it to a report yourself.

## What SetupMan reads and changes

- **Setups folders**: only read, until you enable **folder management** for a game. Enabling it makes a
  backup of the whole folder first. Reading never changes a file's "last opened" time. LMU keeps its setups inside
  the game's own folder (`UserData\player\Settings`); the same rule applies to it. AMS2's setups folder is never
  written at all, also not with folder management: AMS2 names its files itself.
- **The games' telemetry folders** (ACC, AC EVO): files are never changed. **Delete…** moves the files of a session to the Windows
  Recycle Bin after you confirm them by name. **Restore telemetry…** puts back files that are missing and never replaces one.
- **AC Rally's save file**: only changed when you select **Write to AC Rally**, with the game closed and after a backup.
- **ACC's broadcasting settings** (`broadcasting.json`): only read, to follow the race leader in timed
  races. SetupMan never sends commands to the game.
- **The games' shared memory** (every game): only read, while the game runs, to record laps and telemetry.
- **iRacing's own files**: the setup pages its garage exports and the session text at the start of its telemetry files (`.ibt`)
  are only read, for setup values and car and track names. Nothing of iRacing is changed.
- **The installed games**: names, logos and the limits of AC cars are read from them. Nothing else in a game is ever changed.
- **Data packs**: made only when you export one, as a file in your Downloads folder. A pack contains the setups
  and laps you selected and your initials, nothing else about you or your PC. Nothing is sent anywhere; you
  decide who gets the file.
- **OBS Studio** (only with **Video telemetry** enabled): SetupMan connects to OBS's WebSocket server at the address you enter
  (this PC unless you enter another) to start and stop recordings, set the recording folder for its own recordings (and put
  yours back right after) and, for **Game only**, after you confirm, add its own scene "SetupMan game only" with its own window capture
  "SetupMan game" and sound capture "SetupMan game sound" (both pointed at the running game before each recording) and a filter named "SetupMan video" on that capture. It never stops a recording or stream you started yourself, and never switches scenes while you stream.
- **Videos** (Video telemetry): SetupMan's recordings are in `Videos\SetupMan` unless you choose another folder. Over the disk
  limit you set, SetupMan deletes the oldest of its **own** recordings (kept laps are cut out first); recordings you made in OBS
  yourself are never deleted. Auto sync reads the videos in your browser (the lap timer box you mark is kept in
  `settings.json`). Nothing leaves your PC. Videos are in a data
  pack only when you tick **Include videos**.
- **Keyboard, wheel and button box**: only with Video telemetry enabled and a shortcut or button chosen, SetupMan listens for
  that one shortcut or button to start and stop recording. Other keys and buttons are not recorded.
- **Windows registry**: only the **Start with Windows** entry, when you enable it.

If you choose a **backup folder** (Settings → Backups & bin), SetupMan copies its library, settings and telemetry logs
there, and the telemetry files of the games you enable it for. If that folder is synchronised with a cloud service, that service receives them. The network PIN, the
MapTiler key and the OBS password are never copied.

## When SetupMan goes online

| What | Goes to | When | What is sent |
|---|---|---|---|
| Brand logos | Wikimedia Commons | The first time a car brand is shown; cached afterwards | The logo's file name |
| iRacing logo | iracing.com (iRacing's logo download) | Once, when iRacing is shown and Steam has no copy of its logo; cached afterwards | Nothing |
| LFM next race | Low Fuel Motorsport | Only if you enter your LFM ID (Settings, External platforms) or a race number (Race prep) | Your LFM ID or a race number |
| LFM car list | Low Fuel Motorsport | At most once a day, when an AC race with you in its entry list is shown, to name your car | Nothing |
| 3D terrain | Mapzen terrain tiles (Amazon S3) | The first time you open a track in 3D; kept | The map tiles around the circuit |
| Roads for rally stages and street circuits (3D) | OpenFreeMap (map tiles); Overpass only when that can't be reached | The first time you open such a track in 3D; kept | Which map tiles: the area around the place found or entered |
| Track location (3D) | OpenStreetMap (Nominatim, and Overpass or OpenStreetMap's own server) | The first time you open a track in 3D that SetupMan has no map of, such as a modded AC track, or when you enter its location; kept | The track's name and country or coordinates, or what you entered |
| Offline aerial photos | The government map service of that country | Only when you choose to download them | The map tiles around the circuit |
| Satellite photos | MapTiler | Only if you enter your own MapTiler key and choose Satellite | Your key and the map tiles, loaded by your browser |
| Feedback buttons | GitHub | Only when you click one | Opens a form in your browser with the version filled in; nothing is sent until you submit it |

MapTiler photos stay in your browser's temporary cache only, as MapTiler's terms require; SetupMan never
stores them. SetupMan does not check for updates on its own.

## Network access (tablet, phone, second PC)

By default SetupMan only answers on your own PC (`127.0.0.1`). Nothing on your network can reach it.

When you enable **Settings → Network → Network access**, other devices on your network can open it:

- They must enter a **PIN** once (enabled by default). The PC SetupMan runs on never needs it.
- A device with the PIN has full use of SetupMan, Settings included. Treat the PIN like a Wi-Fi password.
- SetupMan only answers requests addressed by IP address or its own network name, which blocks web pages
  that try to reach it through a trick address (DNS rebinding). Requests a page of another web site makes
  are refused, reading included; changes are also only accepted as JSON requests.
- You can turn the PIN off (SetupMan asks first). Then every device on your network has full use.
- SetupMan uses plain HTTP, not HTTPS. Use network access on your home network only, never on public
  Wi-Fi, and allow SetupMan through the Windows firewall for **private** networks only.

## The program itself

- SetupMan is open source (MIT). Every release is built by GitHub from the public source and published with
  a SHA256 checksum (see [Installing](INSTALL.md#checking-the-download)).
- It is pure Go with three direct libraries (SQLite in Go, the tray icon and Windows system calls) plus
  Vue and three.js for the pages. All are included in the program: the pages load nothing from the internet.
