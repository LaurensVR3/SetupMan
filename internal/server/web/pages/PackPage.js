// Create or edit a data pack (Q-DP5, Q-FB2), opened from Settings → Data packs: what goes in (setups, laps,
// rules), the options per setup, and the export. The contents and size stay visible at the side. A
// saved pack keeps the choices; every export takes the newest data.
import { ref, reactive, computed, watch, onBeforeUnmount } from "vue";
import { useRoute, useRouter } from "vue-router";
import { api, get, post, put, enc } from "../api.js";
import { store, showToast } from "../store.js";
import { Loading, setCrumbs } from "../components/common.js";
import { plural, dateTime } from "../format.js";
import { bytes, kindLabel, when } from "../telemetry.js";
import { lapTime } from "../components/LapTimes.js";

const TELE = [["none", "No telemetry"], ["best", "Fastest lap"], ["session", "Fastest lap per session"], ["all", "All valid laps"]];
const STEPS = [["contents", "1. Contents"], ["options", "2. Options"], ["export", "3. Export"]];

export const PackPage = {
  components: { Loading },
  setup() {
    const route = useRoute(), router = useRouter();
    const isNew = route.params.id === "new";
    const pack = reactive({ id: "", name: "", setups: [], laps: [], rules: [], extra: true, video: false, exported: null });
    const st = reactive({ ready: false, error: "", step: "contents", preview: null, previewError: "", busy: false, saved: "", asking: false });
    const sources = ref([]);
    const pick = reactive({ game: "", car: "", q: "", track: "", laps: null });
    const snapshot = () => JSON.stringify({ name: pack.name, setups: pack.setups, laps: pack.laps, rules: pack.rules, extra: pack.extra, video: pack.video });
    const dirty = computed(() => st.ready && snapshot() !== st.saved);

    setCrumbs([{ label: "Settings", to: "/settings" }, { label: "Data packs", to: "/settings?tab=packs" }, { label: isNew ? "Create data pack" : "Edit data pack" }]);
    (async () => {
      try {
        sources.value = await get("/api/pack-sources");
        if (!isNew) {
          const d = await get("/api/pack-defs/" + enc(route.params.id));
          Object.assign(pack, { id: d.id, name: d.name, setups: d.setups || [], laps: d.laps || [], rules: d.rules || [], extra: d.extra !== false, video: !!d.video, exported: d.exported || null });
        }
        pick.game = sources.value[0]?.game || "";
        st.saved = snapshot();
        st.ready = true;
        refresh();
      } catch (e) { st.error = e.message; }
    })();

    const src = computed(() => sources.value.find((g) => g.game === pick.game));
    const gameOf = (id) => sources.value.find((g) => g.game === id);
    const cars = computed(() => src.value?.cars || []);
    const carOf = (g, id) => (gameOf(g)?.cars || []).find((c) => c.id.toLowerCase() === String(id).toLowerCase());
    watch(() => pick.game, () => { pick.car = ""; pick.track = ""; pick.laps = null; });
    const car = computed(() => cars.value.find((c) => c.id === pick.car));
    const tracks = computed(() => {
      const q = pick.q.trim().toLowerCase();
      return (car.value?.tracks || []).map((t) => ({ ...t, setups: t.setups.filter((s) => !q || (s.name + " " + t.name).toLowerCase().includes(q)) })).filter((t) => t.setups.length);
    });
    const lapTracks = computed(() => {
      const m = new Map();
      for (const c of cars.value) for (const t of c.tracks) m.set(t.id, t.name);
      return [...m].map(([id, name]) => ({ id, name })).sort((a, b) => a.name.localeCompare(b.name));
    });
    async function loadLaps() {
      pick.laps = null;
      if (!pick.track) return;
      const want = pick.track;
      try {
        const d = await get(`/api/telemetry/games/${enc(pick.game)}/files?track=${enc(want)}`);
        if (pick.track === want) pick.laps = (d.laps || []).filter((l) => !l.ext).slice(0, 100);
      } catch (e) { if (pick.track === want) { pick.laps = []; showToast(e.message); } }
    }
    watch(() => pick.track, loadLaps);

    // setups
    const hasSetup = (id) => pack.setups.some((s) => s.id === id);
    function toggleSetup(s) {
      const i = pack.setups.findIndex((x) => x.id === s.id);
      if (i >= 0) pack.setups.splice(i, 1);
      else pack.setups.push({ id: s.id, name: s.name, telemetry: src.value?.telemetry ? "best" : "none", lapTimes: true, history: false, note: false, sessions: [] });
    }
    function toggleTrack(t) {
      const all = t.setups.every((s) => hasSetup(s.id));
      for (const s of t.setups) if (all === hasSetup(s.id)) toggleSetup(s);
    }
    // laps
    const hasLap = (l) => pack.laps.some((x) => x.fileId === l.fileId && x.n === l.n);
    function toggleLap(l) {
      const i = pack.laps.findIndex((x) => x.fileId === l.fileId && x.n === l.n);
      if (i >= 0) pack.laps.splice(i, 1);
      else pack.laps.push({ fileId: l.fileId, n: l.n, label: [lapTime(l.lapMs), l.carName, lapTracks.value.find((t) => t.id === pick.track)?.name, "lap " + l.lap].filter(Boolean).join(" · ") });
    }
    // rules
    const same = (a, b) => a.kind === b.kind && a.game === b.game && a.car === b.car && a.track === b.track;
    const hasRule = (r) => pack.rules.some((x) => same(x, r));
    function toggleRule(r) {
      const i = pack.rules.findIndex((x) => same(x, r));
      if (i >= 0) pack.rules.splice(i, 1);
      else pack.rules.push(r.kind === "car" ? { ...r, telemetry: src.value?.telemetry ? "best" : "none", lapTimes: true, history: false, note: false } : { ...r });
    }
    const fastest = computed(() => ({ kind: "fastest", game: pick.game, car: "", track: "" }));
    const allOfCar = computed(() => ({ kind: "car", game: pick.game, car: pick.car, track: "" }));
    const ruleText = (r) => {
      const g = gameOf(r.game)?.short || r.game;
      if (r.kind === "fastest") return `My fastest lap of every car on every track (${g})`;
      return `All my setups for ${carOf(r.game, r.car)?.name || r.car}`;
    };

    // preview
    let timer = 0, seq = 0;
    const request = () => ({ defId: pack.id, extra: pack.extra, video: pack.video, rules: pack.rules,
      setups: pack.setups.map((s) => ({ id: s.id, name: s.name, telemetry: s.telemetry, sessions: s.sessions || [], lapTimes: s.lapTimes, history: s.history, note: s.note })),
      laps: pack.laps.map((l) => ({ fileId: l.fileId, n: l.n, label: l.label })) });
    const empty = computed(() => !pack.setups.length && !pack.laps.length && !pack.rules.length);
    async function refresh() {
      const my = ++seq;
      if (empty.value) { st.preview = null; st.previewError = ""; return; }
      try {
        const p = await post("/api/datapacks/preview", request());
        if (my === seq) { st.preview = p; st.previewError = ""; }
      } catch (e) { if (my === seq) { st.preview = null; st.previewError = e.message; } }
    }
    watch(() => [pack.setups, pack.laps, pack.rules, pack.extra, pack.video], () => { if (st.ready) { clearTimeout(timer); timer = setTimeout(refresh, 250); } }, { deep: true });
    watch(() => store.version, () => st.ready && refresh());
    onBeforeUnmount(() => { clearTimeout(timer); seq++; });
    const info = (id) => st.preview?.setups.find((s) => s.id === id);
    const teleLabel = (s, t) => {
      const p = info(s.id), n = p && { best: p.lapsBest, session: p.lapsSession, all: p.lapsAll }[t];
      return TELE.find((x) => x[0] === t)[1] + (n == null ? "" : ` (${plural(n, "lap")})`);
    };
    function toggleSession(s, key) {
      s.sessions = s.sessions || [];
      const i = s.sessions.indexOf(key);
      if (i >= 0) s.sessions.splice(i, 1); else s.sessions.push(key);
    }
    const changes = computed(() => {
      const c = st.preview?.changes;
      return c && pack.exported ? [["New", c.added], ["Updated", c.updated], ["No longer included", c.removed]].filter((x) => x[1].length) : [];
    });

    // saving and exporting
    async function save(quiet) {
      const body = { name: pack.name.trim(), setups: pack.setups, laps: pack.laps, rules: pack.rules, extra: pack.extra, video: pack.video };
      const r = pack.id ? await put("/api/pack-defs/" + enc(pack.id), body) : await post("/api/pack-defs", body);
      pack.id = r.id;
      pack.name = r.name;
      st.saved = snapshot();
      if (!quiet) showToast("Data pack saved.");
    }
    async function saveNow() {
      st.busy = true;
      try { await save(false); } catch (e) { showToast(e.message, 7000); } finally { st.busy = false; }
    }
    async function exportNow() {
      st.busy = true;
      try {
        await save(true);
        const r = await post("/api/datapacks", request());
        const a = document.createElement("a");
        a.href = "/api/datapacks/download/" + r.token;
        a.download = r.name;
        document.body.appendChild(a);
        a.click();
        a.remove();
        pack.exported = new Date().toISOString();
        showToast(`Data pack exported to your Downloads folder: ${r.name} (${bytes(r.bytes)}). Recipients add it with Import data pack (Settings → Data packs).`, 10000);
        refresh();
      } catch (e) { showToast(e.message, 9000); } finally { st.busy = false; }
    }
    async function remove() {
      try { await api("DELETE", "/api/pack-defs/" + enc(pack.id), {}); st.saved = snapshot(); showToast("Data pack deleted. Exported files are not affected."); router.push("/settings?tab=packs"); }
      catch (e) { showToast(e.message, 7000); }
    }
    const noInitials = computed(() => !store.settings?.initials);
    const canExport = computed(() => !empty.value && !!st.preview && !noInitials.value && !!pack.name.trim() && (st.preview.setups.length > 0 || st.preview.laps > 0));
    return { STEPS, TELE, isNew, pack, st, sources, pick, src, cars, car, tracks, lapTracks, hasSetup, toggleSetup, toggleTrack, hasLap, toggleLap, hasRule, toggleRule, fastest, allOfCar, ruleText,
      empty, dirty, info, teleLabel, toggleSession, changes, saveNow, exportNow, remove, noInitials, canExport, plural, dateTime, bytes, kindLabel, when, lapTime };
  },
  template: `
    <main class="page page-wide">
      <Loading v-if="!st.ready" :error="st.error" back="/settings?tab=packs" back-label="Go to Data packs" />
      <template v-else>
        <div class="page-head">
          <div>
            <h1 class="page-title">{{ isNew && !pack.id ? 'Create data pack' : 'Edit data pack' }}</h1>
            <p class="page-sub">Setups, laps and telemetry in one ZIP file for other SetupMan users. The sender is identified by initials only.</p>
          </div>
          <div class="page-actions">
            <button type="button" class="btn" :disabled="st.busy || !pack.name.trim() || !dirty" @click="saveNow">Save data pack</button>
          </div>
        </div>
        <label class="pk-name">Name<input v-model="pack.name" maxlength="60" placeholder="For example: Imola setups for the team"></label>

        <div class="pk-layout">
          <div class="pk-main">
            <div class="segmented" role="radiogroup" aria-label="Step">
              <button v-for="s in STEPS" :key="s[0]" type="button" role="radio" :aria-checked="st.step === s[0]" :class="{ on: st.step === s[0] }" @click="st.step = s[0]">{{ s[1] }}</button>
            </div>

            <template v-if="st.step === 'contents'">
              <section class="panel" aria-labelledby="pk-what">
                <h2 id="pk-what" class="panel-title">Game</h2>
                <div class="segmented" role="radiogroup" aria-label="Game">
                  <button v-for="g in sources" :key="g.game" type="button" role="radio" :aria-checked="pick.game === g.game" :class="{ on: pick.game === g.game }" @click="pick.game = g.game">{{ g.short }}</button>
                </div>
                <label v-if="src && src.telemetry" class="pk-check"><input type="checkbox" :checked="hasRule(fastest)" @change="toggleRule(fastest)"> My fastest lap of every car on every track, updated at every export</label>
              </section>

              <section class="panel" aria-labelledby="pk-setups">
                <h2 id="pk-setups" class="panel-title">Setups</h2>
                <div class="tt-filters">
                  <label class="tt-filter"><span>Car</span><select v-model="pick.car"><option value="">Choose a car…</option><option v-for="c in cars" :key="c.id" :value="c.id">{{ c.name }}</option></select></label>
                  <label v-if="car" class="tt-filter"><span>Find</span><input v-model="pick.q" type="search" placeholder="Setup or track"></label>
                </div>
                <template v-if="car">
                  <label class="pk-check"><input type="checkbox" :checked="hasRule(allOfCar)" @change="toggleRule(allOfCar)"> All my setups for {{ car.name }}, including new ones at every export</label>
                  <div v-for="t in tracks" :key="t.id" class="pk-track">
                    <div class="pk-track-head"><b>{{ t.name }}</b><button type="button" class="btn-link" @click="toggleTrack(t)">{{ t.setups.every(s => hasSetup(s.id)) ? 'Select none' : 'Select all' }}</button></div>
                    <label v-for="s in t.setups" :key="s.id" class="pk-check"><input type="checkbox" :checked="hasSetup(s.id)" @change="toggleSetup(s)"> {{ s.name }}</label>
                  </div>
                  <p v-if="!tracks.length" class="panel-hint">No setups match.</p>
                </template>
                <p v-else class="panel-hint">Choose a car to see its setups.</p>
              </section>

              <section v-if="src && src.telemetry" class="panel" aria-labelledby="pk-laps">
                <h2 id="pk-laps" class="panel-title">Single laps</h2>
                <div class="tt-filters"><label class="tt-filter"><span>Track</span><select v-model="pick.track"><option value="">Choose a track…</option><option v-for="t in lapTracks" :key="t.id" :value="t.id">{{ t.name }}</option></select></label></div>
                <p v-if="pick.track && !pick.laps" class="panel-hint">Reading the laps…</p>
                <p v-else-if="pick.laps && !pick.laps.length" class="panel-hint">No laps with telemetry on this track.</p>
                <div v-else-if="pick.laps" class="pk-laps">
                  <label v-for="l in pick.laps" :key="l.fileId + ':' + l.n" class="pk-check"><input type="checkbox" :checked="hasLap(l)" @change="toggleLap(l)"> <b>{{ lapTime(l.lapMs) }}</b> {{ l.carName }}<span class="muted-small">{{ when(l.startedAt) }}, lap {{ l.lap }}<template v-if="l.setupName">, {{ l.setupName }}</template><template v-if="l.valid === false">, invalid</template></span></label>
                </div>
              </section>
            </template>

            <section v-else-if="st.step === 'options'" class="panel" aria-labelledby="pk-opt">
              <h2 id="pk-opt" class="panel-title">Options per setup</h2>
              <p v-if="!pack.setups.length && !pack.rules.some(r => r.kind === 'car')" class="panel-hint">No setups selected.</p>
              <div v-for="r in pack.rules.filter(r => r.kind === 'car')" :key="'r' + r.game + r.car" class="pack-setup">
                <span class="pack-name">{{ ruleText(r) }}</span>
                <div class="pack-opts">
                  <label class="pack-tele">Telemetry<select v-model="r.telemetry"><option v-for="t in TELE" :key="t[0]" :value="t[0]">{{ t[1] }}</option></select></label>
                  <label><input type="checkbox" v-model="r.lapTimes"> Include lap time summary</label>
                  <label><input type="checkbox" v-model="r.history"> Include version history</label>
                  <label><input type="checkbox" v-model="r.note"> Include notes</label>
                </div>
              </div>
              <div v-for="s in pack.setups" :key="s.id" class="pack-setup">
                <router-link :to="'/setup/' + s.id" class="pack-name">{{ info(s.id)?.name || s.name }}</router-link>
                <span v-if="info(s.id)" class="pack-where">{{ info(s.id).short }} · {{ info(s.id).carName }} · {{ info(s.id).trackName }}</span>
                <div class="pack-opts">
                  <label class="pack-tele">Telemetry<select v-model="s.telemetry">
                    <option v-for="t in TELE" :key="t[0]" :value="t[0]">{{ teleLabel(s, t[0]) }}</option>
                    <option value="chosen">Selected sessions</option>
                  </select></label>
                  <label><input type="checkbox" v-model="s.lapTimes"> Include lap time summary</label>
                  <label><input type="checkbox" v-model="s.history"> Include version history<template v-if="s.history && info(s.id)"> ({{ plural(info(s.id).versions, 'version') }})</template></label>
                  <label><input type="checkbox" v-model="s.note"> Include notes</label>
                </div>
                <div v-if="s.telemetry === 'chosen'" class="pack-sessions">
                  <p v-if="info(s.id) && !info(s.id).sessionList.length" class="pack-where">No sessions with telemetry for this setup.</p>
                  <label v-for="x in (info(s.id)?.sessionList || [])" :key="x.key" class="pack-session">
                    <input type="checkbox" :checked="(s.sessions || []).includes(x.key)" @change="toggleSession(s, x.key)">
                    <span>{{ dateTime(x.started) }}<template v-if="x.kind"> · {{ kindLabel(x.kind) }}</template></span>
                    <span class="pack-where">{{ plural(x.laps, 'lap') }}<template v-if="x.bestMs">, fastest {{ lapTime(x.bestMs) }}</template></span>
                  </label>
                </div>
              </div>
              <label class="pk-check"><input type="checkbox" v-model="pack.extra"> Include the extra telemetry log where recorded (car position, fuel and more)</label>
              <label v-if="pack.video || (st.preview && st.preview.videoLaps)" class="pk-check"><input type="checkbox" v-model="pack.video"> Include lap videos<template v-if="st.preview && st.preview.videoLaps"> ({{ plural(st.preview.videoLaps, 'lap') }} with video, about {{ bytes(st.preview.videoBytes) }} more)</template></label>
            </section>

            <section v-else class="panel" aria-labelledby="pk-exp">
              <h2 id="pk-exp" class="panel-title">Export</h2>
              <p v-if="noInitials" class="notice notice-tight">A data pack identifies its sender by initials. Set your initials in <router-link to="/settings?tab=general">Settings → General</router-link> (Naming standard) first.</p>
              <p v-if="!pack.name.trim()" class="notice notice-tight">Enter a name for this data pack first.</p>
              <p v-if="pack.exported">Last exported {{ dateTime(pack.exported) }}.<template v-if="!changes.length"> Nothing has changed since.</template></p>
              <div v-for="c in changes" :key="c[0]" class="pk-changes"><h3 class="lap-sub">{{ c[0] }} ({{ c[1].length }})</h3><ul><li v-for="x in c[1].slice(0, 50)" :key="x">{{ x }}</li><li v-if="c[1].length > 50">and {{ c[1].length - 50 }} more</li></ul></div>
              <p class="panel-hint">Exporting saves this data pack. Every export uses the newest version of each setup and the current laps. Nothing leaves this PC unless you send the file.</p>
              <div class="row-actions">
                <button type="button" class="btn btn-primary" :disabled="st.busy || !canExport" @click="exportNow">{{ st.busy ? 'Exporting…' : 'Export data pack' }}</button>
                <template v-if="pack.id">
                  <button v-if="!st.asking" type="button" class="btn btn-danger" @click="st.asking = true">Delete data pack</button>
                  <template v-else><span>Delete this saved data pack? Setups, laps and exported files stay.</span><button type="button" class="btn btn-danger" @click="remove">Delete data pack</button><button type="button" class="btn" @click="st.asking = false">Cancel</button></template>
                </template>
              </div>
            </section>
          </div>

          <aside class="panel pk-side" aria-labelledby="pk-in">
            <h2 id="pk-in" class="panel-title">Contents</h2>
            <p v-if="empty" class="panel-hint">Nothing selected yet.</p>
            <template v-else>
              <p v-if="st.preview" class="pack-size"><b>{{ plural(st.preview.setups.length, 'setup') }}</b>, <b>{{ plural(st.preview.laps, 'lap') }}</b> with telemetry, about <b>{{ bytes(st.preview.bytes) }}</b></p>
              <p v-if="st.previewError" class="field-error">{{ st.previewError }}</p>
              <ul v-if="st.preview && st.preview.warnings.length" class="pack-warn"><li v-for="(w, i) in st.preview.warnings" :key="i">{{ w }}</li></ul>
              <ul class="pack-laps">
                <li v-for="r in pack.rules" :key="r.kind + r.game + r.car"><span>{{ ruleText(r) }}</span><button type="button" class="btn btn-sm btn-quiet" :aria-label="'Remove ' + ruleText(r)" @click="toggleRule(r)">Remove</button></li>
                <li v-for="(s, i) in pack.setups" :key="'s' + s.id"><span>{{ info(s.id)?.name || s.name }}<span v-if="info(s.id)" class="pack-where">{{ info(s.id).trackName }}</span></span><button type="button" class="btn btn-sm btn-quiet" :aria-label="'Remove ' + s.name" @click="pack.setups.splice(i, 1)">Remove</button></li>
                <li v-for="(l, i) in pack.laps" :key="l.fileId + ':' + l.n"><span>{{ l.label || 'Lap' }}</span><button type="button" class="btn btn-sm btn-quiet" :aria-label="'Remove ' + (l.label || 'lap')" @click="pack.laps.splice(i, 1)">Remove</button></li>
              </ul>
            </template>
            <button v-if="st.step !== 'export'" type="button" class="btn btn-primary" :disabled="empty" @click="st.step = st.step === 'contents' ? 'options' : 'export'">{{ st.step === 'contents' ? 'Continue to options' : 'Continue to export' }}</button>
          </aside>
        </div>
      </template>
    </main>`,
};
