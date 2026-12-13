// The SetupMan manual (owner request 2026-11-23: "restructure into cleanly organised tabs"): one tab
// per area, each with its own contents list. ?tab=<id> opens a tab, &s=<section> jumps to a section.
import { computed, watch, nextTick } from "vue";
import { useRoute, useRouter } from "vue-router";
import { setCrumbs } from "../components/common.js";

const TABS = [
  { id: "start", label: "Getting started", sections: [["welcome", "What SetupMan does"], ["games", "Supported games"], ["newgames", "iRacing, RaceRoom and AMS2"], ["find", "Finding a setup"]] },
  { id: "setups", label: "Setups", sections: [["values", "Seeing and changing values"], ["history", "Versions and families"], ["compare", "Comparing setups"],
    ["duplicates", "Duplicates"], ["folder", "Choosing what the game shows"], ["names", "Names"], ["temp", "Adjusting for temperature"], ["share", "Sharing, importing and downloading"]] },
  { id: "racing", label: "Driving and racing", sections: [["laps", "Lap times and sessions"], ["recognition", "Which setup you drive"], ["prep", "Race prep"],
    ["lfm", "Low Fuel Motorsport"], ["fuel", "Fuel calculator"], ["pit", "Pit stop advice"], ["weekend", "A race weekend, step by step"]] },
  { id: "telemetry", label: "Telemetry", sections: [["tele-files", "Where it comes from"], ["tele-find", "Finding a lap"], ["tele-analysis", "Lap analysis"], ["tele-3d", "3D track view"],
    ["tele-turns", "Turn numbers"], ["tele-brakes", "Brakes over a session"], ["tele-extra", "Extra telemetry log"], ["tele-video", "Video telemetry with OBS"]] },
  { id: "backups", label: "Backups", sections: [["backup-kinds", "Kinds of backup"], ["backup-where", "Where backups are"], ["log", "Log file"]] },
  { id: "devices", label: "Other devices", sections: [["network", "Phone, tablet and other PCs"], ["lan", "setupman.lan instead of an IP address"], ["lan-trouble", "If it does not work"]] },
  { id: "words", label: "Words", sections: [["words", "Words used in SetupMan"]] },
];

export const ManualPage = {
  setup() {
    setCrumbs([{ label: "Manual" }]);
    const route = useRoute(), router = useRouter();
    const tab = computed(() => (TABS.some((t) => t.id === route.query.tab) ? route.query.tab : "start"));
    const current = computed(() => TABS.find((t) => t.id === tab.value));
    const setTab = (id) => router.replace({ query: { tab: id === "start" ? undefined : id } });
    const scroll = (s) => nextTick(() => setTimeout(() => document.getElementById("m-" + s)?.scrollIntoView({ behavior: "smooth", block: "start" }), 60));
    // a section, also on another tab
    function go(s) {
      const t = TABS.find((x) => x.sections.some((y) => y[0] === s));
      if (t && t.id !== tab.value) router.replace({ query: { tab: t.id === "start" ? undefined : t.id, s } });
      else scroll(s);
    }
    watch(() => route.query.s, (s) => s && scroll(s), { immediate: true });
    return { TABS, tab, current, setTab, go };
  },
  template: `
    <main class="page manual">
      <div class="page-head"><div>
        <h1 class="page-title">Manual</h1>
        <p class="page-sub">How SetupMan works, from finding a setup to analysing your laps.</p>
      </div></div>
      <nav class="tabs manual-tabs" role="tablist" aria-label="Manual">
        <button v-for="t in TABS" :key="t.id" type="button" role="tab" :aria-selected="tab === t.id" :class="{ on: tab === t.id }" @click="setTab(t.id)">{{ t.label }}</button>
      </nav>
      <div class="manual-layout">
        <nav v-if="current.sections.length > 1" class="manual-toc" aria-label="On this tab">
          <a v-for="s in current.sections" :key="s[0]" :href="'#/manual'" @click.prevent="go(s[0])">{{ s[1] }}</a>
        </nav>
        <article class="manual-body" :class="{ 'manual-wide': current.sections.length < 2 }">

          <!-- Getting started -->
          <template v-if="tab === 'start'">
            <section id="m-welcome">
              <h2>What SetupMan does</h2>
              <p>SetupMan keeps every setup you have, with every change you ever made, and helps you choose, compare and tidy them. It records your laps while you drive, works out fuel and pit stops, and analyses your telemetry, with a video of every lap if you use OBS Studio (see <a href="#/manual" @click.prevent="go('tele-video')">Video telemetry</a>).</p>
              <p>It runs in the background, with an icon next to the clock: click the icon to open SetupMan; right-click it for <b>Open SetupMan</b>, <b>Start with Windows</b> and <b>Stop SetupMan</b>. It finds your games and their setups folders by itself; if it can't, set the folder in <router-link to="/settings?tab=games">Settings → Games</router-link>.</p>
              <p>SetupMan only <b>reads</b> your setups until you enable folder management (see <a href="#/manual" @click.prevent="go('folder')">Choosing what the game shows</a>). It keeps its own copy of every setup and every change, so nothing gets lost.</p>
            </section>
            <section id="m-games">
              <h2>Supported games</h2>
              <ul>
                <li><b>Assetto Corsa Competizione (ACC)</b>: everything in this manual, except what is marked for another game.</li>
                <li><b>Assetto Corsa (AC)</b>: setups (.ini files) are read, compared and kept with their history; with folder management, SetupMan controls which setups AC lists. Values can be changed, and laps are recorded with pit stop advice (see <a href="#/manual" @click.prevent="go('recognition')">Which setup you drive</a> for what AC reports). Car and track names come from the installed game.</li>
                <li><b>Assetto Corsa EVO (AC EVO)</b>: setups (.carsetup files) are read, compared and kept with their history; with folder management, SetupMan controls which setups AC EVO lists. The file does not name its settings: the settings SetupMan is sure of can be changed, the others are only shown. Laps are recorded while you drive, with pit stop advice, and its telemetry is read. AC EVO does not show which setup you opened, so SetupMan goes by the values; setups with equal values can't be told apart.</li>
                <li><b>Assetto Corsa Rally (AC Rally)</b>: setups are read, compared and kept with their history. AC Rally keeps all setups in one save file. Change numbers in SetupMan, then select <b>Write to AC Rally</b> with the game closed; a backup is made first (Settings → Backups &amp; bin restores it). New setups are made, renamed and removed in the game.</li>
                <li><b>Le Mans Ultimate (LMU)</b>, in testing: setups (.svm files) are read, compared, changed and kept with their history; with folder management, SetupMan controls which setups LMU lists (LMU keeps every car of a track in one folder: only the setups of the car you choose are hidden or shown). Laps and telemetry are recorded while you drive; the setup you drive is the one LMU opened last. LMU only shares its live data with <b>Settings → Gameplay → Enable Plugins</b> switched on (restart LMU after switching it on); when LMU runs without it, a notice at the top of every page says so. If a game update changes how LMU or AC EVO share their live data, SetupMan notices it, records nothing rather than wrong numbers and says so in a notice at the top of every page until SetupMan is updated; setups can still be viewed and changed.</li>
                <li><b>iRacing</b>, <b>RaceRoom</b> and <b>Automobilista 2 (AMS2)</b>, not yet tested: built from the games' official documentation and open-source sim racing tools, without the games installed. All three encrypt their setup files, so SetupMan keeps every file and every version of it, but can't change values. Laps and telemetry are recorded while you drive, with fuel advice; tyre pressure advice uses the target you set in <router-link to="/settings?tab=games">Settings → Games</router-link>. See <a href="#/manual" @click.prevent="go('newgames')">iRacing, RaceRoom and AMS2</a> for what works differently.</li>
              </ul>
              <p>Settings → <router-link to="/settings?tab=about">About</router-link> has a table of the features per game.</p>
            </section>
            <section id="m-newgames">
              <h2>iRacing, RaceRoom and AMS2</h2>
              <p>These three games encrypt their setup files. SetupMan keeps every file, every version of it and the laps you drove with it, backs the folder up and exports the real files, but it doesn't break the encryption. A setup whose values SetupMan doesn't know is compared by its file alone: on the similarity map it shows a question mark, and only identical files count as duplicates. Each game's live data must reach SetupMan as described below; if a game update changes it, a notice at the top of every page says so and nothing wrong is recorded.</p>
              <h3>iRacing</h3>
              <ul>
                <li><b>Setups</b>: one folder per car in <code>Documents\\iRacing\\setups</code>, also in folders you make inside it. The track comes from a folder or file name that names it ("Spa", "Watkins Glen", "RBR"); other setups are under <b>Any track</b> and are offered at every track.</li>
                <li><b>Values</b>: iRacing shows them to SetupMan in two ways. Click <b>Export</b> in iRacing's garage after saving a setup: iRacing writes a page next to the setup, and SetupMan reads it within seconds. Or drive with the setup unchanged: SetupMan reads the values iRacing reports for it, during the session and from iRacing's telemetry files afterwards. Values are shown in iRacing's words and units, the corners side by side; temperatures, wear and corner weights are shown but not compared. The setup's notes are shown too.</li>
                <li><b>While you drive</b>: the setup iRacing says is loaded is the one SetupMan records your laps with. iRacing has no "lap valid" flag: a lap with an incident point or with the car off the track is invalid. iRacing reports no live tyre pressures, so the Pit stop page gives fuel advice and shows the pit menu values, without pressure advice.</li>
              </ul>
              <h3>RaceRoom</h3>
              <ul>
                <li><b>Setups</b>: <code>Documents\\My Games\\SimBin\\RaceRoom Racing Experience\\UserData\\CarSetups</code>, one folder per track and layout. RaceRoom names each file after the car (<code>audi_r8_lms_gt3_evo_race.svm</code>); SetupMan reads the car from the name, with RaceRoom's own car list from the installed game. Renaming and the naming standard keep the car at the start, as RaceRoom needs.</li>
                <li><b>While you drive</b>: RaceRoom shares its live data by itself. The setup you drive is the one RaceRoom opened last (this needs the Windows "last opened" setting, see <a href="#/manual" @click.prevent="go('recognition')">Which setup you drive</a>). RaceRoom reports no air or track temperature.</li>
              </ul>
              <h3>AMS2</h3>
              <ul>
                <li><b>Live data first</b>: in AMS2, set <b>Options → System → Shared Memory</b> to <b>Project CARS 2</b>. Without it SetupMan records nothing, and a notice says so.</li>
                <li><b>Setups</b>: AMS2 names its setup files itself, with names like <code>tso55nqbbliy22oabbga.vts</code> that say neither car nor track. SetupMan learns them: a setup AMS2 saves or opens while you are in a session is filed under that car and track, and so are other files whose names belong with it. Until then a setup is under <b>Car not known yet</b>. SetupMan never writes into AMS2's folder: no renaming, hiding or restoring backups there, because AMS2 would no longer find its files. Every version stays in SetupMan and can be exported.</li>
                <li><b>While you drive</b>: the setup you drive is the one AMS2 saved or opened last.</li>
              </ul>
            </section>
            <section id="m-find">
              <h2>Finding a setup</h2>
              <p>Click the game, then the car, then the track. The track page lists every setup for that car and track: click a column title to sort, and a name to open the setup.</p>
            </section>
          </template>

          <!-- Setups -->
          <template v-else-if="tab === 'setups'">
            <section id="m-values">
              <h2>Seeing and changing values</h2>
              <p>The <b>Setup</b> tab of a setup shows its values like the game's own setup screens: for ACC the tabs Tyres, Electronics, Fuel &amp; strategy, Mechanical grip, Dampers and Aero, with the game's names, and per-wheel settings side by side (left front, right front, left rear, right rear).</p>
              <p>Values are shown as the game shows them: camber and toe in degrees, ride height in mm, wheel rates in N/m, brake bias in %, caster from the car's own table, and so on. For ACC, SetupMan knows these numbers for every car (from the open-source Race Element project). For AC, it reads them from the car's data in the installed game, so on a PC without AC they stay as stored in the file. AC EVO stores real values already. Settings the game itself shows as steps (dampers, for example) stay in steps (clicks).</p>
              <p>Settings the game doesn't show, such as the car name and values it works out itself, are hidden; enable <b>Also show hidden settings</b> to see them. ACC ride heights can differ a few mm from the game, because ACC adjusts them per track (Balance of Performance) and those numbers are not published.</p>
              <h3>Changing values</h3>
              <p>Click <b>Change values</b>, use − and +, then <b>Save as new version</b> (the setup changes, the old version is kept) or <b>Save as new setup</b> (a copy with a new name). With folder management enabled, the game receives the change immediately. AC stores some settings below zero (camber, for example); those can be changed below zero too.</p>
              <p><b>LMU</b> setups store a step number for each setting, followed by the value the game showed. SetupMan changes the step. Next to it you see the value LMU will show, where SetupMan knows it from your other setups of that car: most settings change by the same amount per step, so two setups with different values are enough. Where it is not known yet, LMU shows the value when you load the setup, and writes it into the file when you save the setup in the game. SetupMan does not know the limits of LMU cars yet: stay within the steps the game offers.</p>
              <h3>Limits</h3>
              <p>Point at a number to see the lowest and highest value the car allows. − and + follow the game's own steps.</p>
              <ul>
                <li><b>AC EVO</b> (71 cars): values outside the limits are refused. After an update of the game they are only marked in orange, until the limits are checked again.</li>
                <li><b>AC</b>: the limits of the car in the installed game, mods included. Values outside are refused; fuel is only marked.</li>
                <li><b>AC Rally</b> (20 cars) and <b>ACC</b>: a value outside is marked in orange and never refused. For ACC, nearly every limit is known for six cars, and pressures, caster and wheel rates for most others.</li>
              </ul>
              <p>A setting without a limit in SetupMan has none that is known: check it on the game's setup screen.</p>
            </section>
            <section id="m-history">
              <h2>Versions and families</h2>
              <p>Every time a setup changes, in the game or in SetupMan, a new version is kept. The <b>History</b> tab lists them, newest first, with a short summary such as “Brake bias +2, Rear wing −1”. <b>Show changes</b> lists the full difference from the previous version, or compares any two versions.</p>
              <p>SetupMan also works out which setup was made from which: a <b>family</b>. The track page's <b>Families</b> tab shows every family as a tree. For setups you had before SetupMan, this is a guess from file dates and how alike the setups are; correct it on the setup's History tab.</p>
            </section>
            <section id="m-compare">
              <h2>Comparing setups</h2>
              <p>On a track page, select two or more setups and open the <b>Compare</b> tab. Settings that differ are highlighted. Setups hidden from the game can be compared too (their newest version). Clicking anywhere on a row selects it. The <b>Similarity map</b> tab shows how alike every pair is, as a percentage of settings that are the same; click a square to compare those two.</p>
              <p>When laps were recorded with the compared setups, the comparison starts with their best and average lap and the track temperature they were driven at; the fastest are marked. Comparing two versions on a setup's History tab does the same per version, so you see what a change was worth.</p>
              <p>Some settings are <b>ignored</b> when comparing, such as the car name, the tyre set, telemetry laps and ACC's fuel-per-lap estimate. They are shown in grey.</p>
            </section>
            <section id="m-duplicates">
              <h2>Duplicates</h2>
              <p><b>Duplicates</b> are setups that are identical, or at least 95% the same (near-duplicates; the percentage is set in Settings → Comparing &amp; history). <b>Remove duplicates…</b> on a track page, or on the game page for all tracks, lists every duplicate set with one setup selected to keep: preferably a name without a copy mark such as “(2)”, then the name that follows the naming standard best, then the newest. The others go to the bin.</p>
            </section>
            <section id="m-folder">
              <h2>Choosing what the game shows</h2>
              <p>A game lists every setup in its folder, which gets long. With <b>Folder management</b> enabled in Settings (ACC, AC and AC EVO), SetupMan controls which setups the game lists. Before it changes anything, SetupMan backs up the whole folder and checks that every setup is stored.</p>
              <p>Each setup is then either <b>shown</b> in the game or <b>hidden</b> from it. Hidden setups are not deleted: SetupMan keeps them, and <b>Show in …</b> puts them back. On a track page you can select setups and choose <b>Show only these</b>.</p>
              <p>New setups you save in the game appear on the track page as <b>new setups</b>: keep them, or hide them. Nothing changes while you are driving; it waits until you stop.</p>
            </section>
            <section id="m-names">
              <h2>Names</h2>
              <p>SetupMan reads details from setup names: initials, Q or R, temperature, game version, lap time and your own codes. Correct them on the <b>Notes &amp; details</b> tab.</p>
              <h3>Temperatures in names</h3>
              <p>People write temperatures differently. By default two numbers are the air and the track temperature as the game shows them (3040 = air 30 °C, track 40 °C), one number (23C) is the air temperature, and a dash (23-27C) is a range. In <b>Settings → General → Temperatures in setup names</b> you set this per author: by the initials at the front of the name, or by a word anywhere in it (for example “CDA” in “R 2327 1.10.4 CDA M LFM”). The list shows example names with how they are read, words that recur in names without a known author (select one to add a rule for it) and, where you recorded laps with those setups, which reading fits the measured temperatures.</p>
              <h3>The naming standard</h3>
              <p>SetupMan suggests a name following the naming standard: initials, session, temperature, game version, codes, then the rest of the old name. Click <b>Use this name</b>, or select setups on a track page and choose <b>Apply naming standard</b>. <b>Apply naming standard…</b> on the game page lists every proposed new name for all cars and tracks first; deselect any setup that should keep its name. The track page's <b>Game version</b> column shows the version from the name, or an estimate from the date the setup was last saved (in italics).</p>
              <p>In Settings, SetupMan can name new saves automatically: your initials (Settings → General) unless the name already has initials, the session you saved in (in practice, the session of the setup it was made from), the air and track temperature at that moment as the game shows them, rounded (air 30.7 °C and track 39.1 °C give 3139; outside a session, those of the setup it was made from), and the game version. The game still knows such a setup by its old name: when you save it again under that name, SetupMan stores the save as a new version of the renamed setup and updates the renamed file, so no second copy appears.</p>
            </section>
            <section id="m-temp">
              <h2>Adjusting for temperature</h2>
              <p>On a setup, choose <b>More → Adjust for another temperature</b>. SetupMan looks at your own setups of that car with a temperature in their name, and copies how you changed tyre pressures and brake ducts between them. It shows the proposed changes and what they are based on. Nothing is saved unless you choose to; the result is a new setup.</p>
            </section>
            <section id="m-share">
              <h2>Sharing, importing and downloading</h2>
              <p><b>Data packs</b> send setups together with your laps and telemetry to other SetupMan users, as one ZIP file. Settings → <b>Data packs</b> → <b>Create data pack</b>: choose the setups and laps, or a rule that is looked up at every export (your fastest lap of every car on every track, all your setups for a car). <b>Single laps</b> lists all your laps with telemetry, newest first: filter by car, track, date, valid laps or laps with video, sort by any column, and use <b>Select all shown</b> or <b>Fastest lap per session</b>. Then per setup the telemetry (fastest lap, fastest lap per session, all valid laps or selected sessions), the lap time summary, the full history and your notes (off by default); then export. SetupMan keeps what you chose: <b>Edit</b> opens it again, and before the next export it lists what is new, updated or no longer included. Only the chosen laps are cut out of the telemetry files, about 1 to 2 MB per lap, and they also open in MoTeC i2. The pack names you by your initials only (Settings → General).</p>
              <p>To add a data pack from someone else, use <b>Import data pack</b> in Settings → Data packs, or drop the file on the start page or a track page. SetupMan first shows what is inside. Everything gets the <b>External</b> badge with the sender's initials: you can compare their laps with yours and make one your reference lap, but they never count as your own (best laps, averages, Race prep, fuel per lap, temperature advice). A newer pack from the same person adds new versions to their setups instead of copies. With folder management on you can put the new setups in the game folder straight away (a folder backup is made first). Settings → <b>Data packs</b> lists every pack you opened, with Remove. Setups and laps from someone else's data pack can't be exported again. Older shared setups (.setupman files) still open.</p>
              <p><b>Download</b> gives the game's own setup files in a .zip, without SetupMan's notes, for use in the game or other tools. For AC Rally it gives the settings as text.</p>
              <p>To add setups, drop files anywhere on a track page: the game's setup files, ZIP files or shared setups. They are added to SetupMan; use <b>Show in …</b> to use them in the game.</p>
            </section>
          </template>

          <!-- Driving and racing -->
          <template v-else-if="tab === 'racing'">
            <section id="m-laps">
              <h2>Lap times and sessions</h2>
              <p>While a game runs, SetupMan records your laps (in AC Rally your stages): lap time, whether it was valid, fuel used, air and track temperature and hot tyre pressures.</p>
              <p>The <b>Lap times</b> tab of a setup shows your best and average lap (valid laps without pit stops), fuel per lap, and a graph of lap time against track temperature. Click a session in that list for the <b>session report</b>: a summary (best, average, consistency, fuel per lap, temperatures, tyre pressures), the stints between pit stops, and every lap with its time, gap to the best lap, fuel used, temperatures and hot tyre pressures. The <b>Fuel</b> section shows the litres in the tank and the fuel used per lap. The small cog above a lap table chooses its columns; the choice is the same for every lap table and device.</p>
            </section>
            <section id="m-recognition">
              <h2>Which setup you drive</h2>
              <p>SetupMan works out which setup you are using already in the pit box, before your first lap, and looks again when you leave the pits. ACC does not say which setup is loaded (it keeps it in memory only), so SetupMan compares what the car reports with your setups for that car and track: the fuel, the pit menu's tyre pressures (ACC takes them from the loaded setup's pit-stop strategy), TC, ABS and engine map and, when setups are equal in all of those, the tyre pressures while the tyres are still cold.</p>
              <p>When several setups still fit equally well, <b>Manual setup select</b> appears under the top bar with those setups as buttons: one click sets it. Leave the pit strategy as the setup has it until you are out of the pits, or SetupMan loses that clue. If it cannot tell, the session appears under <b>Unassigned sessions</b> on the track page, where you choose the setup.</p>
              <p>When <b>none</b> of your setups fits the car and the game opened none of your setup files, you drive the game's own default setup (ACC doesn't say which file it loaded, so there only when you have no setups for that car and track at all): the top bar says <i>default setup</i>, and the track page shows those laps under <b>Default setup</b>, with their best and average lap, apart from your setups. If it was one of your setups after all, choose it there. Games with one save file for all setups (AC Rally) and games that report no setup values stay unknown.</p>
              <p>While a session is recorded, the bar under the top bar always shows the setup laps are stored with; <b>Change setup…</b> corrects it. On track the choice covers the current stint (since you left the pits); in the pits it applies from then on. A setup you chose stays until you load another one: when you leave the pits with different setup values (the pit menu's pressures and fuel come from the setup), SetupMan recognises the new setup and the next laps go to it. In a race the setup stays after a pit stop. Leaving the server ends the session; the game can stay open.</p>
              <p>Laps of two setups in one session? Open the session (track page → Sessions, or Lap times) and choose each stint's setup under <b>Stints</b>; its laps move along. A stint ends at every pit stop and every return to the garage, so each run out of the pits is a stint of its own.</p>
              <p><b>AC</b> reports less than ACC. SetupMan also uses the setup file the game opened last; this needs Windows to record when files are opened (Settings → Games → Setup recognition shows the status). AC does not say whether a lap was valid (every lap counts as valid), and when the opened file doesn't decide, SetupMan compares only the fuel, so with several setups on the same fuel you may need to choose it yourself. When there is no setup for the track you drive, SetupMan looks at the car's setups of other tracks (and always at AC's <i>generic</i>, Any track, folder): the file the game opened decides, or you choose it. Laps driven on another track are shown per track on the setup's Lap times tab and never mixed; <b>Copy setup to this track</b> makes it a setup of that track with those laps.</p>
              <p><b>iRacing</b> says which setup is loaded, so SetupMan uses that name. <b>LMU, RaceRoom and AMS2</b> go by the setup file the game opened (AMS2 also: saved) last, like AC; this needs the same Windows setting.</p>
            </section>
            <section id="m-prep">
              <h2>Race prep</h2>
              <p><b>Race prep</b> (top bar, or the button on a track page) answers “which setup tonight?”. Choose car, track, session, its length and the expected temperature, and whether that is the air or the track temperature. SetupMan ranks your setups: first the ones made for that session, then the ones whose name has that temperature (e.g. 3040 = air 30 °C, track 40 °C) or comes closest, then the ones with your fastest recorded laps at a similar temperature (within 3 °C). Each setup says why it is ranked there.</p>
              <p>For the chosen setup it shows the fuel plan, from its own recorded laps where possible, with safety margin and tank size from the fuel calculator. A pit stop is planned as the drive through the pit lane, measured from your own recorded stops on that track (cars of the same class first, else any car), plus a planned standing time for tyres and fuel without repairs (Settings → Games → <b>Pit stop: standing still</b>, 30 s by default). Drive one full stop with SetupMan running and the pit lane is known; until then the fuel calculator's value is used. The standing time you measured is shown for information; repairing damage can cost about a lap. <b>How this is calculated</b> shows what the plan is based on. With folder management enabled, <b>Show in the game</b> or <b>Show only this one</b> puts it in the game's setup list in one click. Your choices are remembered, also for other devices.</p>
            </section>
            <section id="m-lfm">
              <h2>Low Fuel Motorsport</h2>
              <p>With your LFM ID in Settings → External platforms, Race prep shows your next LFM race: track, start time, session lengths, mandatory stops and the server's weather settings exactly as LFM sets them (for ACC: air temperature, cloud level, rain and randomness). These are settings, not a forecast; the link to the ACC weather simulator (Lenny's Lounge) shows what weather they can give.</p>
              <p>Any other race can be shown by its race number; <b>Next race in series</b> replaces a race with the one after it, and <b>Remove</b> takes a race off the list. A race you signed off from on LFM is no longer shown; select <b>Refresh</b> after signing up or off. <b>Prepare for this race</b> fills in Race prep for ACC and AC races: your car from the entry list, the track, the race length, the mandatory stops, the formation lap (ACC: full or short as the server is set; AC: none, AC races start from the grid) and, when Race prep is set to air temperature, the server's temperature. The formation lap can also be chosen in Race prep itself; <b>As in the fuel calculator</b> uses the fuel calculator's choice.</p>
            </section>
            <section id="m-fuel">
              <h2>Fuel calculator</h2>
              <p>Open it from the top bar, or from a track page to remember the numbers for that car and track and to use your recorded laps.</p>
              <p><b>Race:</b> race length, average lap time and fuel per lap, plus any mandatory stops, the time a stop costs, a safety margin and the tank size. The <b>pit window</b> is the time in the race when a stop is allowed, in minutes, as the race rules say. The answer is the fuel to start with and to add at each stop, in whole litres, rounded up.</p>
              <p><b>Formation lap:</b> the start fuel includes the formation lap. Choose <b>Full lap</b> (the fuel measured in your recorded races with this car on this track, else one normal lap), <b>Short</b> (the part of a lap you drive: your own value, else as measured in your recorded races with this car on this track, else 30 %) or <b>None</b>. The choice is remembered per car and track, and Race prep uses it too.</p>
              <p><b>Time lost per pit stop:</b> once you have driven a stop on that track with SetupMan running, it is filled in as the measured drive through the pit lane plus a planned standing time for tyres and fuel, without repairs (Settings → Games → <b>Pit stop: standing still</b>, 30 s by default); <b>Use this</b> puts that value back after you changed it. The standing time you measured is shown for information; repairing damage can cost about a lap. Until a stop has been driven on that track, the value you enter is used. <b>How this is calculated</b> shows what the plan is based on.</p>
              <p><b>Qualifying:</b> under 12 minutes is one run; longer sessions are two runs, each with an out-lap. It uses your best lap.</p>
            </section>
            <section id="m-pit">
              <h2>Pit stop advice</h2>
              <p>During a session in any game except AC Rally, the <b>Pit stop</b> page in the top bar shows what to set in the pit menu for the next stop. It fits one phone screen without scrolling: fuel to add, the pressures to set per tyre and the main facts; <b>How this is calculated</b> explains the numbers. A value shown in green is already set in the pit menu. It updates by itself, so it can stay open on a phone, tablet or second screen (see <a href="#/manual" @click.prevent="go('network')">Other devices</a>). SetupMan does not change the pit menu itself; enter the values in the game.</p>
              <p><b>Fuel to add:</b> the average fuel use and lap time of your last 5 valid laps (out-laps and in-laps not counted) give the laps still to go and the fuel needed to finish, including the safety margin from the fuel calculator (2 L unless set otherwise). The advice is marked provisional until 3 valid laps are recorded.</p>
              <p><b>End of a timed race:</b> the race ends when the leader crosses the line after the clock has run out, and you finish at your next crossing. That can be one lap more than your own clock suggests, for example when the leader starts another lap just before zero and you cross just after. In ACC, SetupMan follows the leader through ACC's broadcasting connection (the one timing tools use; set in Documents\\Assetto Corsa Competizione\\Config\\broadcasting.json, which SetupMan only reads), so the laps to go and the fuel count that lap. Without it, the laps are counted as if you lead, marked "(if you lead)".</p>
              <p><b>Stint plan:</b> nothing needs to be chosen during the race. With a race (R) setup the fuel is split evenly over the stops still needed. With an Endurance setup every stint is as long as the tank and the server's maximum stint time allow, and the last two stints are equal. The tank size and the maximum stint time come from ACC. Extra stops are planned when one stop can't add enough fuel.</p>
              <p><b>Tyre pressures:</b> the average hot pressure of each tyre over the last 3 laps is compared with the target (27.0 psi on dry tyres, 30.0 psi on wets; Settings → Games). The difference is added to the cold pressures the current tyres were fitted with. Changing the pit menu does not change the advice; a value that matches the pit menu turns green.</p>
              <p><b>AC</b> does not report its pit menu, mandatory stops, maximum stint time or rain tyres. The page then shows the pressure change per tyre instead of the value to set, and plans only the stops that fuel requires. Set the target pressures for the AC car you race in Settings → Games.</p>
            </section>
            <section id="m-weekend">
              <h2>A race weekend, step by step</h2>
              <ol class="manual-steps">
                <li><b>Before practice:</b> check that the extra telemetry log is enabled (Settings → Telemetry → Games); for an LFM race, have your LFM ID in Settings → External platforms.</li>
                <li><b>Practice</b> in the setup you plan to race. If <b>Manual setup select</b> appears, click the right setup once. Drive at least 5 clean laps on race fuel.</li>
                <li><b>Race prep:</b> choose the race and its temperature; it ranks your setups and shows the fuel plan from your practice laps. For another temperature, use <b>More → Adjust for another temperature</b> on the setup.</li>
                <li><b>Fuel calculator</b> (from the track page): race length, mandatory stops, the time a stop costs (filled in from your recorded stops when the box is empty) and safety margin; the fuel to start with and to add per stop.</li>
                <li><b>During the race:</b> keep <b>Pit stop</b> open on a phone or tablet; it shows the fuel to add and the pressures to set before each stop.</li>
                <li><b>Afterwards:</b> under Telemetry, open the race session for its laps and <b>Show brake wear and temperatures</b>, and compare laps in the lap analysis.</li>
              </ol>
            </section>
          </template>

          <!-- Telemetry -->
          <template v-else-if="tab === 'telemetry'">
            <section id="m-tele-files">
              <h2>Where it comes from</h2>
              <p>ACC writes MoTeC telemetry files (Documents\\Assetto Corsa Competizione\\MoTeC). SetupMan reads them and never changes them; it deletes them only when you ask (see <b>Deleting telemetry</b>). Settings → Telemetry → Games shows the folder and lets you choose another. New files are read in the background, never while you drive.</p>
              <p><b>AC EVO</b> writes MoTeC files too (Saved Games\\ACE\\MoTec). SetupMan reads them in the same way; laps of different layouts are kept apart. AC EVO saves only the laps set with the setup's Telemetry laps value, and its files do not say which setup was driven or whether a lap was valid.</p>
              <p><b>AC Rally</b> writes no telemetry of its own either: SetupMan records every stage you finish, from the start to the finish line, as a MoTeC file of its own. A stage counts as a lap: its time, telemetry and car position are kept like those of a lap. A stage you restart or leave is not kept. The game has no fuel use or tyre wear, so those graphs are missing. SetupMan cannot see which setup is loaded: choose it on the session page.</p>
              <p>AC writes no telemetry of its own, so SetupMan records it while you drive (50 readings per second) and saves each session as a MoTeC file in its own folder: while you drive (more often at the start), in the pits and when the session ends. AC sessions appear on the Telemetry page after you finish driving; choose AC at the top of the page. Recording can be switched off in Settings → Telemetry → Games.</p>
              <p><b>LMU</b> records telemetry of its own (its "auto record telemetry" setting, off by default), but in a format SetupMan can't read. SetupMan records LMU like AC, from LMU's live data, so it doesn't need that setting. LMU gives no lap time for an out-lap, a lap that ends in the pit lane or a lap with a track-limits cut: SetupMan times those laps itself and marks them as pit lap or invalid.</p>
              <p><b>iRacing, RaceRoom and AMS2</b> are recorded the same way, from their live data. RaceRoom and AMS2 report the car's position, so the track map is drawn from it. iRacing doesn't: its map is worked out from speed and turning, as for AC. iRacing's own telemetry files (.ibt) are read only for the setup values in them.</p>
              <p>ACC keeps one MoTeC file for as long as you stay on a server, so practice, qualifying and race can be in one file. The Sessions tab shows each session you drove as its own entry, with its own laps, best lap and setup.</p>
              <p>ACC keeps telemetry only for as many laps as the setup's <b>Telemetry laps</b> value (Electronics, at most 99). With folder management enabled, Settings → Telemetry → Games → <b>Set telemetry laps to 99…</b> lists the setups in the folder that have fewer and sets 99 in the ones you select, after a backup of the folder. Nothing else in the files changes and the setups get no new version.</p>
              <p><b>Deleting telemetry:</b> on a track's Telemetry page, tab Sessions, <b>Delete…</b> shows the files of a session and moves them to the Recycle Bin when you confirm. Select the laps to keep first: SetupMan cuts them into small files in its own folder, so they stay in Lap analysis (ACC and AC; not AC EVO). Lap times and session reports stay. When the Recycle Bin is switched off, too full, or the files are on a network drive, nothing is deleted.</p>
              <p>If the setup you drive has 0 telemetry laps, a warning appears at the top of every page while the session is recorded, because ACC then saves no telemetry. It also appears when SetupMan is not sure which setup you drive but every likely one has 0.</p>
              <p>ACC saves a session again and again while you drive, and each save keeps the full data (speed, pedals, tyres …) of its last laps only. SetupMan puts the saves of a session together and shows every lap once, taking its data from whichever save still has it. A lap no save has data for keeps its lap time and is marked <b>No data</b>; it can't be analysed.</p>
              <p>Laps that are not full laps (out-lap, in-lap, a restart, a cut or being sent back to the pits) are greyed out and not counted. Laps through the pit lane are full laps.</p>
            </section>
            <section id="m-tele-find">
              <h2>Finding a lap</h2>
              <p><b>Telemetry</b> in the top bar starts with your six latest sessions, then every track you drove, each with the circuit's shape, the cars you drove there, sessions, full laps and your fastest lap. Find a track or car with the search box, show only the tracks of one car, or sort by name, most recent or most laps. Colours follow a timing screen: <b>purple</b> is the fastest lap, <b>green</b> is gaining time, <b>red</b> is losing time.</p>
              <p>A track page starts with the <b>cars</b> you drove there, each with its fastest lap. Choose one or more cars to narrow everything below; choose two or more and select <b>Compare fastest laps</b> to put their fastest laps side by side, even cars of different classes. Three tabs then find a lap:</p>
              <ul>
                <li><b>Best laps</b>: every full lap, fastest first, filtered by setup, session type and period, leaving out invalid and pit-lane laps when SetupMan recorded them.</li>
                <li><b>Setups</b>: every setup driven there (per car) with its fastest lap, the gap to the fastest setup and the average of its best five laps; tick two or more and select <b>Compare fastest laps</b>.</li>
                <li><b>Sessions</b>: the sessions by day (<b>Go to</b> jumps to a month); open one for every lap, its note and the setup you drove. The session's fastest lap is purple; click a lap time to open that lap in the lap analysis. Sessions SetupMan recorded get their setup automatically (and change along when you correct it with <b>Change setup…</b>); for older sessions, choose the setup in the list. A session driven with several setups shows them per stint, for example “Setup A → Setup B”, with a <b>Setup</b> column in the lap list; <b>Change per stint</b> opens the session to correct a stint's setup.</li>
              </ul>
              <p>The star makes a lap the <b>reference lap</b> for that car on that track (one reference lap per car per track); <b>Fastest vs reference</b> compares the two in one click. An optimal lap can be the reference too (see Lap analysis).</p>
            </section>
            <section id="m-tele-analysis">
              <h2>Lap analysis</h2>
              <p>Tick up to four laps anywhere and select <b>Compare laps</b>. The lap analysis puts them on top of each other along the distance from the line, each stretched to the length of the first lap (blue); the others are orange, teal and pink. Laps are named “Lap n” within one session, by their setup when you compare setups, otherwise by their day; by their car when the cars differ. Each lap's card has <b>Make reference</b> to make it the reference lap for that car on that track; the current one shows <b>Reference lap</b>.</p>
              <ul>
                <li><b>Result</b>: the difference over the lap, where the second lap lost and gained the most (click to zoom in), top speed, full throttle and time on the brakes of every lap.</li>
                <li><b>Time difference</b> to the first lap: shaded red where the second lap loses time, green where it gains. <b>Compare against this</b> makes another lap the first.</li>
                <li><b>Graphs</b> of any channel: Driver, Tyres, Brakes and Suspension are ready-made sets; <b>Channels</b> picks any channel the file has. <b>Add preset</b> creates a preset of your own from the graphs shown; you can rename and delete it. Changing the channels of a ready-made set creates a preset of your own. Your presets are the same on every device. Point at a graph to read every lap at that point; drag to zoom in on the dragged part, drag with the right mouse button to move along the lap, the wheel zooms (Shift + wheel moves along the lap; with the whole lap shown, turning the wheel to zoom out scrolls the page), double-click for the whole lap. On a phone or tablet, a swipe moves along the lap. With a lap video: click a graph and the video goes there (and plays on from there if it was playing); while it plays, a zoomed-in graph scrolls along with it. With the keyboard: the arrow keys move the cursor, + and − zoom, 0 shows the whole lap.</li>
                <li><b>Track map</b> with the turn numbers: green where the second lap gains time, red where it loses; click the map to move the cursor there.</li>
                <li><b>Car</b>: tyre pressure, tyre temperature and brake temperature per wheel, coloured from cool to hot: the lap average, or the value at the cursor once you point at a graph.</li>
                <li><b>Turns</b>: the time gained or lost in every turn with a bar, and why, e.g. “Braking 12 m later · Minimum speed +4 km/h · Exit speed +3 km/h” (only reasons that explain the gain or loss). Click a turn to zoom in.</li>
              </ul>
              <p><b>Optimal lap</b>: <b>Add optimal lap</b> on a lap's card adds the fastest lap that can be pieced together from the laps of its session driven with the same setup version (valid full laps, no pit laps). On a track's Telemetry page, tab Sessions, <b>Optimal lap</b> on a session opens it against that session's fastest lap. A recording with practice, qualifying and race is shown as one entry per session, and each has its own optimal lap: open it from the session you want (the fastest lap of the evening may be in qualifying, with only a few laps). Data loggers add up the best sectors, but that lap can't be driven: an early apex in one lap and a late apex in the next don't fit together. SetupMan joins two laps only where the car was in the same state on both: on a calm stretch, at the same speed (within about 1.5 km/h), in the same gear, with the same pedals and, where it has the car position, at the same place across the track heading the same way. The lap that finishes it must cross the line the way the lap it starts with did. The dots in the graphs and on the map are the joins; point at one on the map to see which laps meet there. The card shows how many laps were used, your best real lap and the best sectors added up (not drivable). <b>Use all sessions</b> takes every session with this setup version (track conditions may differ). Laps without a car position (ACC laps from before SetupMan's extra log) are lined up by how they turn, which can be a few metres off: their joins are open dots and count as less accurate, and SetupMan joins them only near a turn where they were matched well, and only when it wins clearly. Race laps can include a tow from a car ahead. The optimal lap is shown in 3D too, with its joins as dots. <b>☆ Make reference</b> on its card makes it the reference lap for that car on that track (instead of a lap you drove): on the track page <b>Fastest vs reference</b> then compares against it. Made the reference with <b>Use all sessions</b>, it grows with every new session driven with that setup version. To watch it in the <b>Video</b> view, choose <b>Only laps with video</b> (shown when at least two of its laps have a recording): it is then pieced together only from laps you can watch, so it may be a little slower. Each piece plays from its own lap's recording, and at every join the picture changes to the next lap's video without waiting. Each recording keeps its own sync. An optimal lap made only of laps with video can't be made the reference; <b>All laps</b> goes back.</p>
            </section>
            <section id="m-tele-3d">
              <h2>3D track view</h2>
              <p>Select <b>3D</b> on the Track card of the lap analysis. Every lap is drawn on its own driving line on the real, hilly track, with a wall standing on it: choose the channel for the wall's <b>height</b> (e.g. speed) and for its <b>colour</b>. The colour is the lap's own colour by default; choose <b>Throttle / brake</b> (green on the throttle, red on the brakes, grey while coasting) or any other channel instead. The wall's size follows the zoom by itself, so it stays readable close up and from far away. All controls are on one line above the view; the <b>i</b> button explains how to move around. Point at the graphs and a marker per lap shows exactly where the car was; click a line to move the cursor there. Drag to rotate, right-drag to move, wheel to zoom; the camera stays where you put it. The 3D view stays at the top of the page while you scroll through the graphs below it.</p>
              <ul>
                <li><b>Exact position</b>: laps driven with SetupMan's extra telemetry log use the car position the game reported. Older laps are drawn on the track's typical line and marked “approximate position”; their channel values are still their own.</li>
                <li><b>Satellite</b>: sharp photos at every track with your own free MapTiler key (Settings → Telemetry → 3D track view). They load from MapTiler while you are online and are not stored.</li>
                <li><b>Aerial photo</b>: for tracks where a government offers aerial photos under an open licence (Zandvoort, Zolder, Spa, Nürburgring, Red Bull Ring, Paul Ricard, Barcelona, Valencia, Suzuka, the US tracks), <b>Download aerial photo</b> keeps them on this PC for offline use (a few MB to about 25 MB per track). Delete them in Settings → Telemetry → 3D track view.</li>
                <li><b>Modded AC tracks</b> and other tracks SetupMan has no map of are looked up on OpenStreetMap by their coordinates or name the first time you open them in 3D (nothing is sent before that). The place is used when your lap really lies on a race track there, also when the mod is a few per cent larger or smaller than the real track. When the mod differs more (another layout, a track drawn by eye), it is placed there as well as possible, with your car's own positions as the game has them, and <b>Differs from the real track</b> says how much of the lap lies on the real one; the photo and terrain may not line up there. <b>Location…</b> shows how the track was found and lets you enter another place. Fictional tracks cannot be placed.</li>
                <li><b>Rally stages</b> are compared by the position along the stage, so runs still line up after a spin or a reset to the track. A round arrow on the map, the 3D view and the graphs marks each reset; the lap card lists them with the time until the car passed that point again. Select one to zoom in.</li>
                <li><b>Rally stages and street circuits</b> are placed on ordinary roads, from a driven stage or lap with the car position. It counts only when nearly all of it lies on roads and no other place fits. The roads come from OpenFreeMap (OpenStreetMap data): about 300 small map tiles, once per stage, when you open it in 3D. The stage is looked up by its name; if that fails, enter a village or coordinates near it with Location….</li>
                <li>The terrain is downloaded the first time you open a track in 3D and kept. The first time also places the game's track on the real map, which takes a few seconds.</li>
              </ul>
            </section>
            <section id="m-tele-turns">
              <h2>Turn numbers</h2>
              <p>Turns use the circuit's official numbers, taken from Wikimedia Commons track maps, so T5 is the T5 you know. Point at a turn number in the turns table or on the track map for its name, where known. For a track without official numbers yet, SetupMan counts the track's slow points itself, and the Turns card says so.</p>
            </section>
            <section id="m-tele-brakes">
              <h2>Brakes over a session</h2>
              <p><b>Show brake wear and temperatures</b> in an opened session on a track page charts each wheel's pad life and brake temperature lap by lap over the whole session, with the pad and disc used per lap and per hour: made for long stints. Wear comes from the extra telemetry log; without it, brake temperatures come from ACC's own files for the laps they kept.</p>
            </section>
            <section id="m-tele-extra">
              <h2>Extra telemetry log</h2>
              <p>MoTeC files have no car position, fuel, lap validity or brake wear. While you drive, SetupMan records those and more (slip angle and ratio, brake pressure, temperature and wear, ride height, pitch and roll) about 10 times per second in its own folder: a few MB per hour, included in full backups. With it, the track map follows the car's real position, brakes over a session shows the wear, and the extra channels appear under <b>Channels</b>, marked “extra”. It can be disabled in Settings → Telemetry → Games.</p>
            </section>
            <section id="m-tele-video">
              <h2>Video telemetry with OBS</h2>
              <p>SetupMan can start and stop recording in <b>OBS Studio</b> (30.2 or newer) and remembers where every lap is in the video. Lap analysis then plays each lap with its telemetry on the picture. It is off until you enable it in <router-link to="/settings?tab=telemetry&sub=video">Settings → Telemetry → Video</router-link>. In OBS, enable the WebSocket server (Tools → WebSocket Server Settings) and enter its address and password in SetupMan. Streaming is not affected: OBS records and streams separately.</p>
              <ul>
                <li><b>When to record</b>: <b>Automatic</b> records from leaving the pits until 10 seconds in the pit box (30 seconds in the pit lane, so a drive-through keeps recording) or in the menus (pause, garage), or until the session ends; races are recorded through the pit stops. A recording you start by hand in the garage keeps going until you have driven out. A rally stage is recorded from the start line until 10 seconds after the finish (a pause during the stage does not stop it), and the stage is shown like a lap. <b>Manual</b> records only when you start it. Start and stop with the <b>Record video</b> button at the top of every page (also on a phone or tablet), a <b>keyboard shortcut</b> that works while the game has the focus, or a <b>button on your wheel or button box</b> (Choose button, then press it). In Automatic mode, a recording you stop yourself stays stopped until you have been back in the pits.</li>
                <li><b>Picture</b>: <b>What OBS shows</b> records your scene as you stream it. <b>Game only</b> leaves out webcam, chat and overlays, in every game: press <b>Set up game-only recording</b> once and SetupMan adds its own scene “SetupMan game only” to OBS with its own game capture “SetupMan game” and its capture of the game's sound “SetupMan game sound” (an Application Audio Capture, OBS 30 or newer), and points both at whichever game runs before each recording. Your own scenes and sources are not changed. With the free Source Record plugin for OBS that capture is recorded by itself, also while you stream (SetupMan adds the filter “SetupMan video” to it). The sound of those recordings is OBS's audio track 1, the same sound you stream (with your microphone if it is on track 1; OBS → Edit → Advanced Audio Properties sets which sources go to which track). A game picture wider than 4096 pixels (a super-wide or triple screen) is recorded with HEVC at full size when your graphics card has it, else scaled down. If Source Record writes no video file, SetupMan records the game-only scene instead and says why, until OBS is restarted or Settings are saved. Without the plugin, SetupMan shows its game-only scene while it records, never while you stream. The game must run in a window or borderless window (not exclusive full screen) for OBS to capture it.</li>
                <li><b>Playing on a phone, tablet or another PC</b>: that device must be able to decode OBS's video. Record in H.264 with OBS's colour format <b>NV12</b> (OBS: Settings → Advanced → Video); 4:4:4 (I444) or 10-bit video often only plays on the PC itself. Keep the recording quality reasonable (40 to 80 Mbit/s is plenty): very high rates fill the disk limit quickly and stutter over Wi-Fi. Settings → Telemetry → Video says when OBS's settings are likely to cause this.</li>
                <li><b>In Lap analysis</b> the Video card shows the laps <b>side by side</b>, as an <b>overlay</b> (the second lap <b>see-through</b> on top of the first, or <b>split</b>: the left part of one video next to the right part of the other, the slider moves the line) or <b>one lap</b>. <b>Same position</b> keeps every video at the same point of the track, so you see where a lap gains; <b>Same lap time</b> lets the gap grow as on track, with both videos at real speed (with Same position the other videos play a little faster or slower to stay level). <b>Sound</b> chooses whose sound you hear: one lap at a time, or Off. Paused, the video follows the cursor in the graphs; Space plays, the arrow keys step one frame. Each video is placed in time by itself. <b>Auto sync</b> puts each recording exactly in step with its telemetry, using the game's own lap timer on the picture: press <b>Mark the lap timer</b> and drag a box around the running lap (or stage) time, as tight around the digits as you can. Then say where it is: <b>On the HUD</b> (the game's own display, in the same place for every car: SetupMan uses the box for every car of the game that has none of its own) or <b>On this car's dashboard</b> (used for this car only; every car's dashboard is different). A car without a box of its own and without a HUD box is not synced: SetupMan asks you to mark its timer. From then on every new recording is synced by itself the first time you watch it: SetupMan plays the seconds around each lap's start and end in a small video you don't see, finds the moment the timer jumps back to zero (or a stage clock starts), and stores the correction. <b>Sync again</b> reads the timer again; <b>Mark the lap timer again</b> after you changed the HUD or the camera. A recording with another picture shape asks for the box to be marked on it. If the timer is not found clearly, SetupMan says so and changes nothing. For a rally stage the start line is used (the dashboard moves with the camera under braking at the finish). By hand: press <b>Adjust sync</b> on the lap card and type the value in ms (or use <b>−50</b> / <b>+50</b>): pause where the game's own lap timer is easy to read and compare it with SetupMan's lap time on the picture; if the game's timer shows more, lower the value by the difference, if it shows less, raise it. <b>Video delay</b> in Settings corrects every recording. <b>Size</b>: SetupMan arranges the videos side by side, above each other or 2 × 2, whichever makes them largest; <b>Normal</b> keeps the graphs in view below, <b>Large</b> uses the whole window height, <b>Full screen</b> the whole screen (Esc to leave).</li>
                <li><b>Disk limit and kept laps</b>: recordings stay until SetupMan's videos use more than the disk limit (100 GB unless you change it). Then the oldest recordings are deleted, except the laps you keep: the fastest lap of every session, the fastest lap on video per car and track, complete races, the last laps, and every lap you starred with <b>☆ Keep video</b>. Those are first cut out into short clips (without losing quality). Only recordings SetupMan made are ever deleted; recordings you start in OBS yourself are never touched. A recording that Automatic mode started and that ends without a single lap goes to the Recycle Bin at once.</li>
                <li><b>Data packs</b>: tick <b>Include videos</b> when you create a data pack to send the chosen laps' videos along (a lap at 1080p is roughly 100 to 400 MB). They are removed again when the receiver removes the pack. A pack with videos needs SetupMan 1.0.18 or newer to open.</li>
                <li>Videos are kept in Videos\\SetupMan unless you choose another folder. OBS's own recording folder is restored as soon as each recording has started.</li>
              </ul>
            </section>
          </template>

          <!-- Backups -->
          <template v-else-if="tab === 'backups'">
            <section id="m-backup-kinds">
              <h2>Kinds of backup</h2>
              <p>A <b>setups folder backup</b> is a copy of a game's setups folder; restoring it makes the game's current setups folder exactly as it was. A backup made of another folder (on another PC, or before the setups folder was changed in Settings) is restored into the current setups folder; the confirmation says so.</p>
              <p>A <b>SetupMan backup</b> holds everything SetupMan knows, of all games: all versions, history, notes, lap times, settings, telemetry notes and reference laps, extra telemetry logs and kept laps. <b>Back up now</b> makes one. <b>Download complete ZIP</b> puts it in one file with a copy of every setups folder, for another drive or PC.</p>
              <p><b>Telemetry files</b> (MoTeC files of the game, or the ones SetupMan records) are copied to the backup folder for the games where you enable it: Settings → Backups &amp; bin, Per game. Each file is copied once, never while driving, and stays in the backup folder when you delete the session. <b>Restore telemetry…</b> puts back the files that are missing and never replaces one.</p>
              <p>A <b>backup folder</b> (Settings → Backups), for example on OneDrive, a NAS or a USB drive, holds every backup (when it can't be reached, backups are saved on this PC and moved into it later) and gets a new one by itself after changes, at most every 6 hours and never while driving. <b>Restore</b> makes a full backup of the copy and its logs and then restores that. The network PIN and MapTiler key are not copied; this PC keeps its own when you restore.</p>
              <p>Before every restore, SetupMan backs up the current state, so a restore can be undone.</p>
            </section>
            <section id="m-backup-where">
              <h2>Where backups are</h2>
              <p>Without a backup folder, backups are saved in <code>%APPDATA%\\SetupMan\\backups</code> (setups folder backups, per game) and <code>%APPDATA%\\SetupMan\\full-backups</code>; <b>Open folder</b> shows them in Explorer (only on the PC SetupMan runs on, not while driving). To use a full backup from another PC or drive, choose <b>Restore from a file…</b>.</p>
            </section>
            <section id="m-log">
              <h2>Log file</h2>
              <p>SetupMan writes what it does to <code>%APPDATA%\\SetupMan\\setupman.log</code>: when a game starts and stops, when you start and stop driving, every recorded lap with what the game reported, which setup it recognised, and what changed in the setups folder. Your Windows user name, the computer name, addresses on your network and network folders are left out, so you can attach it to a report; your setup names are in it. Type that path in Windows' Run box (Windows key + R) to open it. When something doesn't work as expected, this file shows what SetupMan saw.</p>
            </section>
          </template>

          <!-- Other devices -->
          <template v-else-if="tab === 'devices'">
            <section id="m-network">
              <h2>Phone, tablet and other PCs</h2>
              <p>In <router-link to="/settings?tab=network">Settings → Network</router-link>, enable <b>Network access</b>. The tab then shows the address to open on the other device (for example http://192.168.1.20:8765) and a 6-digit PIN. Type the PIN once on each device; after that it has full use of SetupMan. <b>Generate new PIN</b> locks out every other device that used the old one.</p>
              <p>On a network where you trust every device, such as your own PC and phone at home, <b>Require PIN</b> can be disabled: every device on the network then has full use of SetupMan without a PIN. Enabled is recommended.</p>
            </section>
            <section id="m-lan">
              <h2>setupman.lan instead of an IP address</h2>
              <p>With a reverse proxy such as <b>Nginx Proxy Manager</b> (NPM) on your network, every device can open SetupMan at <b>http://setupman.lan</b>, without an IP address or port number. SetupMan does not need to run on the same computer as NPM.</p>
              <ol class="manual-steps">
                <li><b>Give the PC a fixed address.</b> In your router, reserve the PC's current IP address (often called <i>DHCP reservation</i> or <i>static lease</i>), so it stays the same after a restart.</li>
                <li><b>Enable network access in SetupMan.</b> <router-link to="/settings?tab=network">Settings → Network</router-link> shows the PC's address and port, for example 192.168.1.20 and 8765.</li>
                <li><b>Point the name at NPM.</b> setupman.lan must lead to the computer that runs NPM (not the SetupMan PC, unless NPM runs there). Add a local DNS record in your router, Pi-hole (<i>Local DNS → DNS Records</i>) or AdGuard Home (<i>Filters → DNS rewrites</i>): <code>setupman.lan</code> → the IP address of the NPM computer. Without a local DNS server, add the line <code>192.168.1.10 setupman.lan</code> (the NPM computer's address) to the hosts file of each device instead; on Windows that is <code>C:\\Windows\\System32\\drivers\\etc\\hosts</code>. Avoid names ending in <i>.local</i>: those are reserved for automatic device discovery and often fail.</li>
                <li><b>Add a proxy host in NPM.</b> <i>Hosts → Proxy Hosts → Add Proxy Host</i>. Domain Names: <code>setupman.lan</code>. Scheme: <code>http</code>. Forward Hostname / IP: the SetupMan PC's address (192.168.1.20 in the example; if NPM runs in Docker on the same PC, use <code>host.docker.internal</code>). Forward Port: SetupMan's port (8765). Leave the SSL tab at <i>None</i>: certificates from Let's Encrypt are not available for .lan names. Save.</li>
                <li><b>Enter the name in SetupMan.</b> Settings → Network → <b>Network name</b>: <code>setupman.lan</code>, then <b>Save</b>. SetupMan refuses names it does not know, which protects it against malicious web pages.</li>
                <li><b>Open http://setupman.lan</b> on any device and type the PIN once. Live pages such as Pit stop update through the proxy without further settings.</li>
              </ol>
            </section>
            <section id="m-lan-trouble">
              <h2>If it does not work</h2>
              <ul>
                <li>“Use the IP address to open SetupMan from another computer”: the network name in SetupMan is empty or different from the name in the address bar.</li>
                <li>“SetupMan only accepts connections from its own PC”: network access is disabled.</li>
                <li>NPM shows <i>502 Bad Gateway</i>: it cannot reach SetupMan. Check the forward address and port, and allow SetupMan through Windows Firewall for private networks. If you change SetupMan's port, change the Forward Port in NPM as well.</li>
                <li><b>Works on one device but not on another</b> (often a phone or tablet): that device does not ask your DNS server for the name. Most devices get their DNS server from the router, so set the router to hand out your DNS server (on a Fritz!Box: <i>Home Network → Network → Network Settings</i>, <b>Local DNS server</b> under both IPv4 and IPv6). On the phone, set Android's <b>Private DNS</b> to Automatic, or on an iPhone turn off <b>Limit IP Address Tracking</b> and <b>iCloud Private Relay</b>. Then turn Wi-Fi off and on.</li>
              </ul>
            </section>
          </template>

          <!-- Words -->
          <template v-else>
            <section id="m-words">
              <h2>Words used in SetupMan</h2>
              <dl class="manual-words">
                <dt>Version</dt><dd>One saved state of a setup. Every change makes a new version.</dd>
                <dt>Family</dt><dd>Setups made from each other, shown as a tree.</dd>
                <dt>Duplicates</dt><dd>Setups that are identical, or at least 95% the same (near-duplicates).</dd>
                <dt>Clicks</dt><dd>The game's steps for a setting, as stored in the setup file.</dd>
                <dt>Shown / hidden</dt><dd>Whether the setup is in the game's setups folder. Hidden setups are kept by SetupMan.</dd>
                <dt>Ignored settings</dt><dd>Settings left out when SetupMan decides how alike setups are (shown in grey).</dd>
                <dt>Hidden settings</dt><dd>Values in the setup file that the game doesn't show on its setup screens.</dd>
                <dt>Full lap</dt><dd>A lap that starts and ends at the line and is as long as the track (laps through the pit lane included); only full laps count in lap totals and best laps.</dd>
                <dt>No data</dt><dd>A telemetry lap ACC kept only the lap time of: it can't be analysed.</dd>
                <dt>Reference lap</dt><dd>The lap marked with a star for a car on a track, to compare others against, or an optimal lap made the reference.</dd>
                <dt>Optimal lap</dt><dd>Your laps of one session and setup version pieced together, joined only where the car was in the same state on both laps.</dd>
                <dt>Limits</dt><dd>The lowest and highest value a car allows for a setting. Orange: outside them.</dd>
                <dt>Stage</dt><dd>In AC Rally, from the start to the finish line. A stage counts as a lap.</dd>
                <dt>Extra telemetry log</dt><dd>SetupMan's own recording while you drive: car position, fuel, lap validity, brake wear and more.</dd>
              </dl>
            </section>
          </template>
        </article>
      </div>
    </main>`,
};
