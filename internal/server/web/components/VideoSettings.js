// Settings → Video telemetry (D-287, D-288): OBS connection, when to record, where recordings go, sync.
import { ref, computed, watch } from "vue";
import { get, post } from "../api.js";
import { store, showToast, loadVideo } from "../store.js";
import { FolderPicker } from "./FolderPicker.js";

export const VideoSettings = {
  components: { FolderPicker },
  props: { save: { type: Function, required: true } },
  setup(props) {
    const s = computed(() => store.settings.video || {});
    const v = computed(() => store.video);
    const address = ref(s.value.address || "");
    const password = ref(s.value.password || "");
    const showPw = ref(false);
    const delay = ref(s.value.delayMs || 0);
    watch(() => store.settings.video, (n) => { address.value = n?.address || ""; password.value = n?.password || ""; delay.value = n?.delayMs || 0; });
    const testing = ref(false);
    const fixing = ref(false);
    const confirmFix = ref(false);
    const picker = ref(false);
    // a failed action's message stays on the page until it is solved (D-299; toasts went away too soon)
    const problem = ref("");
    const fail = (e) => { problem.value = e.message || String(e); };
    const solved = () => { problem.value = ""; };
    watch(() => v.value && v.value.connected, (c) => { if (c && /OBS|connect|password|WebSocket/i.test(problem.value)) solved(); });

    const setVideo = (fn) => props.save((n) => { n.video = { ...(n.video || {}) }; fn(n.video); }).then(loadVideo);
    const setEnabled = (on) => setVideo((x) => { x.enabled = on; });
    const setMode = (m) => setVideo((x) => { x.mode = m; });
    const saveConnection = () => setVideo((x) => { x.address = address.value.trim(); x.password = password.value; });
    const connDirty = computed(() => address.value.trim() !== (s.value.address || "") || password.value !== (s.value.password || ""));
    const saveDelay = () => {
      const ms = Math.round(Number(delay.value) || 0);
      if (ms < -5000 || ms > 5000) { showToast("The video delay must be between -5000 and 5000 ms."); return; }
      setVideo((x) => { x.delayMs = ms; });
    };
    const useFolder = (f) => { picker.value = false; setVideo((x) => { x.folder = f; }); };
    const defaultFolder = () => setVideo((x) => { x.folder = ""; });

    async function test() {
      testing.value = true;
      try {
        if (connDirty.value) await saveConnection();
        store.video = await post("/api/video/test", {});
        solved();
        showToast("Connected to OBS " + store.video.obs + ".");
      } catch (e) { await loadVideo(); fail(e); }
      finally { testing.value = false; }
    }
    async function fixOBS() {
      fixing.value = true;
      try { store.video = await post("/api/video/obs-settings", {}); confirmFix.value = false; solved(); showToast("OBS now records in " + (store.video.format || "MP4").replace("_", " ").toUpperCase() + "."); }
      catch (e) { fail(e); }
      finally { fixing.value = false; }
    }
    // Start/stop without leaving the game (D-288): a keyboard shortcut and/or a controller button.
    const capturing = ref(false);
    const learning = ref(false);
    const keyName = (e) => {
      const k = e.key;
      if (/^F([1-9]|1[0-9]|2[0-4])$/.test(k)) return k;
      if (/^[a-z0-9]$/i.test(k)) return k.toUpperCase();
      if (e.code && /^Numpad[0-9]$/.test(e.code)) return e.code;
      return { " ": "Space", PageUp: "PageUp", PageDown: "PageDown", Home: "Home", End: "End", Insert: "Insert", Delete: "Delete", Pause: "Pause", ScrollLock: "ScrollLock", ArrowLeft: "Left", ArrowRight: "Right", ArrowUp: "Up", ArrowDown: "Down" }[k] || "";
    };
    function onShortcutKey(e) {
      if (e.key === "Tab") return;
      e.preventDefault();
      if (e.key === "Escape") { capturing.value = false; e.target.blur(); return; }
      const key = keyName(e);
      if (!key) return; // a modifier on its own: wait for the key
      const parts = [];
      if (e.ctrlKey) parts.push("Ctrl");
      if (e.altKey) parts.push("Alt");
      if (e.shiftKey) parts.push("Shift");
      if (e.metaKey) parts.push("Win");
      parts.push(key);
      capturing.value = false;
      e.target.blur();
      setVideo((x) => { x.hotkey = parts.join("+"); });
    }
    const clearHotkey = () => setVideo((x) => { x.hotkey = ""; });
    async function learnButton() {
      learning.value = true;
      try {
        const b = await post("/api/video/learn", {});
        await setVideo((x) => { x.button = b; });
        solved();
        showToast("Button " + b.button + " on " + b.device + " now starts and stops recording.");
      } catch (e) { fail(e); }
      finally { learning.value = false; }
    }
    const clearButton = () => setVideo((x) => { x.button = null; });
    // Keep rules and disk limit (D-290)
    const limit = ref(s.value.limitGB || 100);
    const keepLast = ref(s.value.keepLast ?? 5);
    watch(() => store.settings.video, (n) => { limit.value = n?.limitGB || 100; keepLast.value = n?.keepLast ?? 5; });
    const saveLimit = () => {
      const gb = Math.round(Number(limit.value) || 0);
      if (gb < 1 || gb > 100000) { showToast("The disk limit must be between 1 and 100000 GB."); limit.value = s.value.limitGB || 100; return; }
      setVideo((x) => { x.limitGB = gb; });
    };
    const saveKeepLast = () => {
      const n = Math.round(Number(keepLast.value));
      if (!(n >= 0 && n <= 1000)) { showToast("The number of recent laps must be between 0 and 1000."); keepLast.value = s.value.keepLast ?? 5; return; }
      setVideo((x) => { x.keepLast = n; });
    };
    const setKeep = (key, on) => setVideo((x) => { x[key] = on; });
    const gb = (b) => (b >= 1 << 30 ? (b / (1 << 30)).toFixed(1) + " GB" : Math.round(b / (1 << 20)) + " MB");
    const usedPct = computed(() => Math.min(100, ((v.value?.usedBytes || 0) / ((s.value.limitGB || 100) * (1 << 30))) * 100));
    // Picture: what OBS shows, or the game only (D-292)
    const lists = ref(null);
    const listError = ref("");
    const confirmSetup = ref(false);
    const settingUp = ref(false);
    async function loadLists() {
      if (!v.value || !v.value.connected || s.value.picture !== "game") return;
      try { lists.value = await get("/api/video/obs-lists"); listError.value = ""; }
      catch (e) { listError.value = e.message; }
    }
    watch(() => [v.value && v.value.connected, s.value.picture, s.value.gameSource], loadLists, { immediate: true });
    const setPicture = (p) => setVideo((x) => { x.picture = p; });
    const setGameSource = (src) => { confirmSetup.value = false; confirmScene.value = false; setVideo((x) => { x.gameSource = src; }); };
    const setGameScene = (sc) => setVideo((x) => { x.gameScene = sc; });
    async function setupGame() {
      settingUp.value = true;
      try { lists.value = await post("/api/video/game-setup", { source: s.value.gameSource }); confirmSetup.value = false; solved(); showToast("OBS records the game only from the next recording on."); }
      catch (e) { fail(e); }
      finally { settingUp.value = false; }
    }
    // without the plugin: SetupMan makes the game-only scene itself (D-299), after the user confirms
    const confirmScene = ref(false);
    const makingScene = ref(false);
    async function makeScene() {
      makingScene.value = true;
      try {
        const r = await post("/api/video/game-scene", { source: s.value.gameSource });
        lists.value = r.lists;
        confirmScene.value = false;
        await setVideo((x) => { x.gameScene = r.scene; });
        solved();
        showToast("Scene “" + r.scene + "” is ready in OBS. SetupMan shows it while it records (never while you stream).");
      } catch (e) { fail(e); }
      finally { makingScene.value = false; }
    }
    const formatName = (f) => ({ hybrid_mp4: "Hybrid MP4", mp4: "MP4", fragmented_mp4: "Fragmented MP4", mkv: "MKV", mov: "MOV", flv: "FLV" }[f] || (f || "").toUpperCase());
    return { s, v, address, password, showPw, delay, testing, fixing, confirmFix, picker, setEnabled, setMode, saveConnection, connDirty, saveDelay, useFolder, defaultFolder, test, fixOBS, formatName, capturing, learning, onShortcutKey, clearHotkey, learnButton, clearButton, limit, keepLast, saveLimit, saveKeepLast, setKeep, gb, usedPct, lists, listError, confirmSetup, settingUp, setPicture, setGameSource, setGameScene, setupGame, problem, solved, confirmScene, makingScene, makeScene };
  },
  template: `
    <section class="settings-section">
      <h2>Video telemetry</h2>
      <div class="setting">
        <div class="setting-text">
          <h3>Record video with OBS</h3>
          <p>SetupMan starts and stops recording in OBS Studio and remembers where every lap is in the video. Lap analysis then plays each lap next to its telemetry. Requires OBS Studio 30.2 or newer with its WebSocket server enabled (OBS: Tools → WebSocket Server Settings). Streaming is not affected: OBS records and streams separately.</p>
        </div>
        <label class="switch switch-lg"><input type="checkbox" :checked="!!s.enabled" @change="setEnabled($event.target.checked)"><span></span><span class="sr">Record video with OBS</span></label>
      </div>

      <template v-if="s.enabled">
        <div class="video-conn" :class="v && v.connected ? 'is-ok' : 'is-off'" role="status">
          <span class="video-conn-dot" aria-hidden="true"></span>
          <div class="video-conn-text">
            <b v-if="v && v.connected">Connected to OBS {{ v.obs }}</b>
            <b v-else>Not connected to OBS</b>
            <span v-if="v && v.connected">Records in {{ formatName(v.format) }}<template v-if="v.chapters">, with a chapter at every lap</template><template v-if="v.streaming"> · streaming now (not affected)</template><template v-if="v.recording"> · recording</template></span>
            <span v-else-if="v && v.error && v.error !== problem">{{ v.error }}</span>
            <span v-else>SetupMan tries to reach OBS every 15 seconds while video telemetry is enabled.</span>
          </div>
          <button type="button" class="btn btn-sm" :disabled="testing" @click="test">{{ testing ? 'Connecting…' : 'Test connection' }}</button>
        </div>

        <div v-if="problem" class="notice video-problem" role="alert">
          <p><b>Not working yet.</b> {{ problem }}</p>
          <button type="button" class="btn btn-sm btn-quiet" @click="solved">Hide</button>
        </div>
        <div v-if="v && v.connected && v.error" class="notice video-problem" role="alert">
          <p><b>Last problem with OBS.</b> {{ v.error }}</p>
          <p class="video-problem-sub">Stays here until a recording starts again.</p>
        </div>
        <div v-if="v && v.connected && v.colorNote" class="notice video-warn"><p>{{ v.colorNote }} Press Test connection afterwards to check again.</p></div>
        <div v-if="v && v.rateNote" class="notice video-warn"><p>{{ v.rateNote }}</p></div>

        <div v-if="v && v.connected && v.warning" class="notice video-warn">
          <p>{{ v.warning }}</p>
          <template v-if="!v.playable">
            <button v-if="!confirmFix" type="button" class="btn btn-sm" @click="confirmFix = true">Apply recommended OBS settings</button>
            <span v-else class="video-confirm">
              <span>Set OBS's recording format to {{ v.tooOld ? 'MP4' : 'Hybrid MP4' }}? No other OBS setting changes.</span>
              <button type="button" class="btn btn-sm btn-primary" :disabled="fixing" @click="fixOBS">Set format</button>
              <button type="button" class="btn btn-sm" @click="confirmFix = false">Cancel</button>
            </span>
          </template>
        </div>

        <div class="setting setting-stack">
          <div class="setting-text">
            <h3>OBS WebSocket server</h3>
            <p>The address and password from OBS: Tools → WebSocket Server Settings → Show Connect Info. Leave the address empty for OBS on this PC (localhost:4455).</p>
          </div>
          <div class="folder-row">
            <input v-model="address" placeholder="localhost:4455" spellcheck="false" autocomplete="off" aria-label="OBS WebSocket address">
            <input :type="showPw ? 'text' : 'password'" v-model="password" placeholder="Password" spellcheck="false" autocomplete="new-password" aria-label="OBS WebSocket password" @keyup.enter="saveConnection">
            <button type="button" class="btn btn-sm btn-quiet" @click="showPw = !showPw" :disabled="password.startsWith('•')">{{ showPw ? 'Hide' : 'Show' }}</button>
            <button type="button" class="btn btn-sm" :disabled="!connDirty" @click="saveConnection">Save</button>
          </div>
        </div>

        <div class="setting">
          <div class="setting-text">
            <h3>When to record</h3>
            <p v-if="s.mode === 'manual'">Only when you start it: the Record video button at the top of every page (also on a phone or tablet on your network).</p>
            <p v-else>From leaving the pits until 10 seconds back in the pits or in the menus, or until the session ends. Races are recorded through the pit stops. The Record video button at the top of every page starts or stops a recording at any time.</p>
          </div>
          <div class="segmented" role="radiogroup" aria-label="When to record">
            <button type="button" role="radio" :aria-checked="s.mode !== 'manual'" :class="{ on: s.mode !== 'manual' }" @click="setMode('auto')">Automatic</button>
            <button type="button" role="radio" :aria-checked="s.mode === 'manual'" :class="{ on: s.mode === 'manual' }" @click="setMode('manual')">Manual</button>
          </div>
        </div>

        <div class="setting setting-stack">
          <div class="setting-text">
            <h3>Picture</h3>
            <p v-if="s.picture === 'game'">Only the game, without webcam, chat or overlays. Choose the OBS source that captures the game. Best with the free Source Record plugin for OBS, which records that source by itself, also while you stream. Without the plugin SetupMan shows a scene with only the game while it records (it can make that scene for you), but only when you are not streaming.</p>
            <p v-else>The same picture OBS records and streams, with everything in your scene.</p>
          </div>
          <div class="segmented video-seg" role="radiogroup" aria-label="Picture">
            <button type="button" role="radio" :aria-checked="s.picture !== 'game'" :class="{ on: s.picture !== 'game' }" @click="setPicture('obs')">What OBS shows</button>
            <button type="button" role="radio" :aria-checked="s.picture === 'game'" :class="{ on: s.picture === 'game' }" @click="setPicture('game')">Game only</button>
          </div>
          <div v-if="s.picture === 'game'" class="video-inputs">
            <p v-if="!v || !v.connected" class="video-input-hint">Connect to OBS to choose the game source.</p>
            <p v-else-if="listError" class="video-input-error">{{ listError }}</p>
            <template v-else-if="lists">
              <div class="video-input-row">
                <span class="video-input-label">Game source</span>
                <select :value="s.gameSource || ''" @change="setGameSource($event.target.value)" aria-label="OBS source of the game">
                  <option value="">Choose…</option>
                  <option v-for="x in lists.sources" :key="x" :value="x">{{ x }}</option>
                </select>
                <span v-if="s.gameSource && lists.sourceRecord && lists.filter" class="video-ready">Ready: Source Record</span>
                <template v-else-if="s.gameSource && lists.sourceRecord">
                  <button v-if="!confirmSetup" type="button" class="btn btn-sm" @click="confirmSetup = true">Set up</button>
                  <span v-else class="video-confirm">
                    <span>Add a Source Record filter named “SetupMan video” to {{ s.gameSource }} in OBS? It records only while SetupMan records.</span>
                    <button type="button" class="btn btn-sm btn-primary" :disabled="settingUp" @click="setupGame">Add filter</button>
                    <button type="button" class="btn btn-sm" @click="confirmSetup = false">Cancel</button>
                  </span>
                </template>
              </div>
              <p v-if="!lists.sourceRecord" class="video-input-hint">The Source Record plugin is not installed in OBS. With it (obsproject.com, by Exeldro) SetupMan records the game only also while you stream, without switching scenes.</p>
              <div class="video-input-row">
                <span class="video-input-label">Game-only scene</span>
                <select :value="s.gameScene || ''" @change="setGameScene($event.target.value)" aria-label="OBS scene with only the game">
                  <option value="">None</option>
                  <option v-for="x in lists.scenes" :key="x" :value="x">{{ x }}</option>
                </select>
                <template v-if="s.gameSource && !s.gameScene && !lists.scenes.includes('SetupMan game only')">
                  <button v-if="!confirmScene" type="button" class="btn btn-sm" @click="confirmScene = true">Make the scene for me</button>
                  <span v-else class="video-confirm">
                    <span>Add a scene “SetupMan game only” to OBS with only {{ s.gameSource }} in it, filling the picture? Your own scenes stay as they are.</span>
                    <button type="button" class="btn btn-sm btn-primary" :disabled="makingScene" @click="makeScene">Make scene</button>
                    <button type="button" class="btn btn-sm" @click="confirmScene = false">Cancel</button>
                  </span>
                </template>
                <span v-else class="video-input-hint">{{ lists.sourceRecord ? 'Used when Source Record is not set up.' : 'Shown while SetupMan records, never while you stream.' }}</span>
              </div>
              <p v-if="!s.gameSource && !s.gameScene" class="video-input-hint">Choose the game source above and SetupMan can make the game-only scene for you.</p>
            </template>
            <p v-if="v && v.pictureNote" class="video-input-hint" role="status">Last recording: {{ v.pictureNote }}</p>
          </div>
        </div>

        <div class="setting setting-stack">
          <div class="setting-text">
            <h3>Start and stop from the rig</h3>
            <p>A keyboard shortcut that works in every program, also while the game has the focus, and a button on your wheel, button box or gamepad. Each press starts or stops a recording, like the Record video button.</p>
          </div>
          <div class="video-inputs">
            <div class="video-input-row">
              <span class="video-input-label">Keyboard shortcut</span>
              <input class="video-shortcut" readonly :value="capturing ? 'Press the keys…' : (s.hotkey || '')" placeholder="None" aria-label="Keyboard shortcut to start and stop recording" @focus="capturing = true" @blur="capturing = false" @keydown="onShortcutKey">
              <button v-if="s.hotkey" type="button" class="btn btn-sm btn-quiet" @click="clearHotkey">Remove</button>
              <span class="video-input-hint">Click the field and press the keys, e.g. Ctrl+Alt+R.</span>
            </div>
            <div class="video-input-row">
              <span class="video-input-label">Controller button</span>
              <span class="video-button-name" :class="{ 'is-none': !s.button }">{{ s.button ? 'Button ' + s.button.button + ' · ' + s.button.device : 'None' }}</span>
              <button type="button" class="btn btn-sm" :disabled="learning" @click="learnButton">{{ learning ? 'Press the button now…' : (s.button ? 'Change button' : 'Choose button') }}</button>
              <button v-if="s.button && !learning" type="button" class="btn btn-sm btn-quiet" @click="clearButton">Remove</button>
            </div>
            <p v-if="v && v.inputError" class="video-input-error" role="alert">{{ v.inputError }}</p>
          </div>
        </div>

        <div class="setting setting-stack">
          <div class="setting-text">
            <h3>Video folder</h3>
            <p>SetupMan's recordings go here. OBS's own recording folder is restored as soon as each recording has started, so recordings made in OBS itself keep going to their usual place.</p>
          </div>
          <div class="folder-row">
            <code class="video-folder">{{ v ? v.folder : (s.folder || 'Videos\\\\SetupMan') }}</code>
            <button type="button" class="btn btn-sm" @click="picker = true">Change</button>
            <button v-if="s.folder" type="button" class="btn btn-sm btn-quiet" @click="defaultFolder">Use default</button>
          </div>
        </div>

        <div class="setting setting-stack">
          <div class="setting-text">
            <h3>Disk limit and kept laps</h3>
            <p>Recordings are kept until SetupMan's videos use more than the disk limit. Then the oldest recordings are deleted, except the laps chosen below: those are first cut out into short clips (a few seconds before and after the lap). Starred laps (☆ Keep video in Lap analysis) are always kept. Recordings started in OBS itself are never deleted.</p>
          </div>
          <div class="video-keep">
            <div class="video-usage">
              <label class="inline-number">Disk limit <input type="number" min="1" max="100000" step="10" v-model="limit" @change="saveLimit" aria-label="Disk limit in GB"> GB</label>
              <div class="video-usage-bar" role="img" :aria-label="'In use: ' + gb(v ? v.usedBytes || 0 : 0) + ' of ' + (s.limitGB || 100) + ' GB'"><i :style="{ width: usedPct + '%' }" :class="{ 'is-full': usedPct >= 100 }"></i></div>
              <span class="video-usage-text">{{ gb(v ? v.usedBytes || 0 : 0) }} in use</span>
            </div>
            <p v-if="v && v.keepWarning" class="video-input-error" role="alert">{{ v.keepWarning }}</p>
            <label class="video-check"><input type="checkbox" :checked="!!s.keepSessionBest" @change="setKeep('keepSessionBest', $event.target.checked)"> Keep the fastest lap of every session</label>
            <label class="video-check"><input type="checkbox" :checked="!!s.keepPB" @change="setKeep('keepPB', $event.target.checked)"> Keep the fastest lap on video for every car and track</label>
            <label class="video-check"><input type="checkbox" :checked="!!s.keepRaces" @change="setKeep('keepRaces', $event.target.checked)"> Keep race recordings complete</label>
            <label class="video-check">Keep the last <input type="number" min="0" max="1000" class="video-keep-n" v-model="keepLast" @change="saveKeepLast" aria-label="Number of recent laps to keep"> laps</label>
          </div>
        </div>

        <div class="setting">
          <div class="setting-text">
            <h3>Video delay</h3>
            <p>Moves every video against its telemetry, for the time OBS takes to capture and encode a frame. Positive values show the picture later. Each recording can also be corrected on its own in Lap analysis.</p>
          </div>
          <label class="inline-number"><input type="number" min="-5000" max="5000" step="10" v-model="delay" @change="saveDelay" aria-label="Video delay in milliseconds"> ms</label>
        </div>
      </template>
      <FolderPicker :open="picker" :start="s.folder || (v && v.folder) || ''" title="Choose the video folder" @pick="useFolder" @close="picker = false" />
    </section>`,
};
