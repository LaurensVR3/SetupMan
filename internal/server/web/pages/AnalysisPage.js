// Lap analysis (spec D-159): up to four laps on top of each other along the distance, with the
// time difference to the first lap, any channel, the track map, the car view and a corner table.
// Only the channels on screen are loaded, and each only once.
import { ref, reactive, computed, watch, watchEffect, markRaw, onBeforeUnmount } from "vue";
import { useRoute, useRouter } from "vue-router";
import { get, put, enc } from "../api.js";
import { Loading, setCrumbs } from "../components/common.js";
import { TeleChart } from "../components/TeleChart.js";
import { TeleMap } from "../components/TeleMap.js";
import { TeleCar } from "../components/TeleCar.js";
import { Tele3D, PEDALS, LAPCOL } from "../components/Tele3D.js";
import { lapTime } from "../components/LapTimes.js";
import { when, kindLabel } from "../telemetry.js";
import { lapTrack, series, delta, valueAt, signed, lapColors, parseLaps, lapKey, aligner, sameLap, PRESETS, CAR_FAMILIES, WHEELS } from "../telemetry.js";
import { showToast, store } from "../store.js";
import { LapVideo } from "../components/LapVideo.js";
import { ExtBadge } from "../components/DataPack.js";

const ALWAYS = ["SPEED", "THROTTLE", "BRAKE"]; // corner table
const CAR = CAR_FAMILIES.flatMap((f) => WHEELS.map(([, ld]) => f.base + "_" + ld));
// the single Custom set this browser kept before presets could be added (issue #6); becomes the first preset
const CUSTOM_KEY = "setupman.telemetry.custom";
const readCustom = () => { try { return JSON.parse(localStorage.getItem(CUSTOM_KEY)) || []; } catch { return []; } };
// 3D view (D-190): 2D or 3D map and the wall's channels, remembered per browser
const MAP3D_KEY = "setupman.telemetry.map3d";
const readMap3D = () => {
  const def = { v: 2, mode: "2d", h: "SPEED", c: LAPCOL };
  try {
    const st = JSON.parse(localStorage.getItem(MAP3D_KEY)) || {};
    if (st.v !== 2) { delete st.c; delete st.size; } // from before: the wall colour now starts as the lap colour
    return { ...def, ...st, v: 2 };
  } catch { return def; }
};
const saveMap3D = (v) => { try { localStorage.setItem(MAP3D_KEY, JSON.stringify(v)); } catch { /* private window */ } };

// corners: speed minima that drop and rise by at least 12 km/h; each corner runs from the speed
// peak before it to the peak after it.
function findCorners(s, total) {
  const H = 12;
  const out = [];
  if (!s || s.x.length < 10) return out;
  let state = 0, maxV = s.y[0], maxX = s.x[0], minV = 0, minX = 0, start = 0;
  for (let i = 0; i < s.x.length; i++) {
    const v = s.y[i], x = s.x[i];
    if (state === 0) {
      if (v > maxV) { maxV = v; maxX = x; }
      if (v < maxV - H) { state = 1; minV = v; minX = x; }
    } else {
      if (v < minV) { minV = v; minX = x; }
      if (v > minV + H) {
        out.push({ start, apex: minX, entry: maxX, min: minV });
        state = 0; maxV = v; maxX = x;
      }
    }
    if (state === 0 && out.length && out[out.length - 1].end === undefined && v >= maxV) out[out.length - 1].peak = x;
  }
  for (let i = 0; i < out.length; i++) {
    const end = i + 1 < out.length ? (out[i].peak ?? (out[i].apex + out[i + 1].apex) / 2) : total;
    out[i].end = end;
    if (i + 1 < out.length) out[i + 1].start = end;
  }
  return out;
}

// turnsFrom: the track's turns ({ n, at, name }: official numbers where SetupMan has them, D-171,
// else its own count, D-167) on the first lap: each turn runs from the fastest point before it to
// the fastest point after it.
function turnsFrom(turns, s, total) {
  if (!s || s.x.length < 10) return [];
  const apex = turns.map((t) => t.at * total);
  const peak = (a, b) => { // the fastest point between a and b
    let best = -Infinity, at = (a + b) / 2;
    for (let i = 0; i < s.x.length; i++) if (s.x[i] > a && s.x[i] < b && s.y[i] > best) { best = s.y[i]; at = s.x[i]; }
    return at;
  };
  return apex.map((x, i) => ({
    label: turns[i].n, name: turns[i].name || "",
    apex: x,
    start: i === 0 ? 0 : peak(apex[i - 1], x),
    end: i === apex.length - 1 ? total : peak(x, apex[i + 1]),
  }));
}

function minIn(s, a, b) {
  let m = Infinity;
  for (let i = 0; i < s.x.length; i++) if (s.x[i] >= a && s.x[i] <= b && s.y[i] < m) m = s.y[i];
  return isFinite(m) ? m : null;
}
function maxIn(s, a, b) {
  let m = -Infinity;
  for (let i = 0; i < s.x.length; i++) if (s.x[i] >= a && s.x[i] <= b && s.y[i] > m) m = s.y[i];
  return isFinite(m) ? m : null;
}
// brakePoint: where the braking for a turn began, found back from its apex (up to 500 m before
// it): the start of the last stretch with the brake above 10 %. Not from the turn's start, which
// is where the first lap brakes: a lap braking earlier would otherwise never show it.
function brakePoint(s, a, apex) {
  if (!s || !s.x.length) return null;
  let i = s.x.length - 1;
  while (i > 0 && s.x[i] > apex) i--;
  while (i > 0 && s.x[i] >= apex - 500 && s.y[i] <= 10) i--; // to the braking nearest the apex
  if (s.y[i] <= 10 || s.x[i] < apex - 500) return null;
  // back to where that braking began; a short release (under 50 m, e.g. a dab before the apex)
  // is part of the same braking
  for (;;) {
    while (i > 0 && s.y[i - 1] > 10) i--;
    let j = i - 1;
    while (j > 0 && s.y[j] <= 10 && s.x[i] - s.x[j] < 50) j--;
    if (j > 0 && s.y[j] > 10 && s.x[j] >= apex - 500) i = j;
    else break;
  }
  return s.x[i];
}

export const AnalysisPage = {
  components: { Loading, TeleChart, TeleMap, TeleCar, Tele3D, ExtBadge, LapVideo },
  setup() {
    const route = useRoute(), router = useRouter();
    const req = ref(parseLaps(route.query.laps));
    const files = reactive({}); // fileId → file detail
    const error = ref("");
    const ver = ref(0);         // goes up when lap data arrives
    const cache = markRaw({});  // lapKey → { base, track, ch: { name: channel }, map }
    const memo = markRaw({});   // series per lap, channel and scale
    const colors = ref(lapColors());
    const mo = new MutationObserver(() => (colors.value = lapColors()));
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    onBeforeUnmount(() => mo.disconnect());

    // realistic best laps (D-314): lapKey → what it is made of; asked for with the lap it belongs to
    const bests = reactive({});
    // a lap of req (best: "session" or "all") or of laps (best: its summary, scope in it)
    const bestAll = (l) => (typeof l.best === "object" ? l.best.scope : l.best) === "all";
    const bestQuery = (l) => (bestAll(l) ? "all=1&" : "") + (l.video ? "video=1&" : "");
    const bestUrl = (l, rest) => `/api/telemetry/files/${l.fileId}/laps/${l.n}/best?${bestQuery(l)}${rest}`;
    async function loadFiles() {
      try {
        for (const l of req.value) if (!files[l.fileId]) files[l.fileId] = await get(`/api/telemetry/files/${l.fileId}`);
        for (const l of req.value) {
          const k = lapKey(l);
          if (!l.best || bests[k]) continue;
          let r;
          try { r = await get(bestUrl(l, "")); }
          catch (e) { // too few laps: say so and show the other laps
            showToast(e.message);
            setLaps(req.value.filter((x) => lapKey(x) !== k));
            return;
          }
          const c = cache[k] || (cache[k] = { base: null, track: null, ch: {}, map: null });
          c.base = markRaw({ dist: r.lap.dist, distHz: r.lap.distHz, distT0: r.lap.distT0, lapMs: r.lap.lapMs, resets: [] });
          c.track = markRaw(lapTrack(c.base));
          bests[k] = r.best;
        }
        error.value = "";
      } catch (e) { error.value = e.message; }
    }
    watch(req, loadFiles, { immediate: true, deep: true });

    // names that tell laps apart: the car when the cars differ; then "Lap 12" within one session,
    // the setup when comparing setups, else the day ("12 Oct"), with the time or lap number added
    // only when needed
    const sessionOf = (x) => x.file.keptBy || x.fileId; // the saves of one session are one session (D-167)
    function lapName(l, all) {
      const cars = new Set(all.map((x) => x.file.car)).size > 1;
      if (l.best) {
        return cars ? `${l.file.carName}, realistic best` : "Realistic best"; // its card says which sessions (and whether only laps with video)
      }
      const sameCar = all.filter((x) => x.file.car === l.file.car);
      let name;
      if (new Set(sameCar.map(sessionOf)).size === 1) name = `Lap ${l.meta.lap}`;
      else {
        const setups = sameCar.map((x) => x.setupName || "");
        if (setups.every((s) => s) && new Set(setups).size === sameCar.length) name = l.setupName;
        else {
          const day = (x) => new Date(x.file.startedAt).toLocaleDateString(undefined, { day: "numeric", month: "short" });
          const time = (x) => new Date(x.file.startedAt).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
          name = day(l);
          if (sameCar.filter((x) => day(x) === name && sessionOf(x) !== sessionOf(l)).length) name += " " + time(l);
          if (sameCar.filter((x) => sessionOf(x) === sessionOf(l)).length > 1) name += ", lap " + l.meta.lap;
        }
      }
      if (!cars) return name;
      return sameCar.length === 1 ? l.file.carName : `${l.file.carName}, ${name.startsWith("Lap ") ? "lap " + name.slice(4) : name}`;
    }
    const laps = computed(() => req.value.map((l, i) => {
      const f = files[l.fileId];
      const own = f?.laps.find((x) => x.fileId === l.fileId && x.n === l.n);
      const best = l.best ? bests[lapKey(l)] : null; // a realistic best lap: made from laps of own's session
      if (l.best && !best) return null;
      const meta = best && own ? { ...own, lapMs: best.lapMs, lapId: 0, reference: !!best.reference, note: "" } : own;
      const setupName = best?.setupName || meta?.lapSetupName || f?.file.setupName || ""; // the lap's own stint setup (D-177)
      return f && meta ? { ...l, key: lapKey(l), file: f.file, meta, best, color: colors.value[i], label: `Lap ${meta.lap}`, setupName,
        setup: setupName || "Setup not known", when: when(f.file.startedAt), kind: f.file.kind } : null;
    }).filter(Boolean).map((l, i, all) => ({ ...l, label: lapName(l, all) })));
    // the laps a realistic best lap is made of: short for the card ("laps 12, 15, 21" or "pieces of
    // 9 laps"), in full per session for its tooltip
    function bestLaps(b) {
      const seen = new Set(), out = [];
      for (const p of b.pieces) {
        const k = p.fileId + ":" + p.n;
        if (!seen.has(k)) { seen.add(k); out.push(p); }
      }
      out.sort((a, c) => (a.startedAt < c.startedAt ? -1 : a.startedAt > c.startedAt ? 1 : a.lap - c.lap));
      const groups = [];
      for (const p of out) {
        const w = when(p.startedAt), g = groups[groups.length - 1];
        if (g && g.w === w) g.laps.push(p.lap); else groups.push({ w, laps: [p.lap] });
      }
      const full = groups.map((g) => `${g.w}: ${g.laps.length > 1 ? "laps" : "lap"} ${g.laps.join(", ")}`).join("\n");
      const short = out.length === 1 ? `lap ${out[0].lap}` : groups.length === 1 && out.length <= 8 ? `laps ${out.map((p) => p.lap).join(", ")}` : `pieces of ${out.length} laps`;
      return { short, full };
    }
    function addBest(l) { setLaps([...req.value, { fileId: l.fileId, n: l.n, best: "session" }]); }
    function bestScope(i, scope) { setLaps(req.value.map((x, j) => (j === i ? { ...x, best: scope } : x))); }
    // the realistic best lap made only of laps with a recording, to be watched (Q-OL3, D-316), or of every lap
    function bestVideo(i, on) { setLaps(req.value.map((x, j) => (j === i ? { ...x, video: on || undefined } : x))); }
    // a lap's session already has its realistic best lap on the page
    const hasBest = (l) => laps.value.some((x) => x.best && sessionOf(x) === sessionOf(l) && (x.meta.sessionId || 0) === (l.meta.sessionId || 0));
    const ready = computed(() => laps.value.length === req.value.length && laps.value.length > 0 && !badLap.value);
    // a lap the page can't show: not in its session, or without data (ACC keeps the data of its last
    // laps only, D-167)
    const badLap = computed(() => {
      for (const l of req.value) {
        const f = files[l.fileId];
        if (!f) continue;
        const meta = f.laps.find((x) => x.fileId === l.fileId && x.n === l.n);
        if (!meta) return req.value.length === 1 ? "This lap isn't in SetupMan's telemetry (the link may be out of date). Choose the lap again." : "One of these laps isn't in SetupMan's telemetry (the link may be out of date). Choose the laps again.";
        if (meta.distM < 100) {
          const own = f.laps.filter((x) => x.fileId === l.fileId);
          if (!meta.complete && own[own.length - 1] === meta) return `Lap ${meta.lap} is the unfinished last lap of its session: there is no data for it. Choose another lap.`;
          return `Lap ${meta.lap} has no telemetry data: ACC kept only its lap time. Choose another lap.`;
        }
      }
      const tracks = new Set(req.value.map((l) => files[l.fileId]?.file.track.toLowerCase()).filter(Boolean));
      if (tracks.size > 1) return "These laps are on different tracks. Choose laps of one track to compare them.";
      return "";
    });
    const sameTrack = computed(() => new Set(laps.value.map((l) => l.file.track.toLowerCase())).size <= 1);
    const sameCar = computed(() => new Set(laps.value.map((l) => l.file.car)).size <= 1);


    // channels: what the files hold, the preset's, and the custom set
    const available = computed(() => {
      const m = new Map();
      for (const l of laps.value) for (const c of files[l.fileId].channels) if (!m.has(c.name)) m.set(c.name, c);
      return m;
    });
    // Own presets (issue #6) are kept by SetupMan, shared by every browser and device.
    const own = ref([]); // [{ id, name, channels }]
    const ownReady = ref(false);
    const preset = ref(String(route.query.view || "driver"));
    const ownPreset = computed(() => own.value.find((p) => p.id === preset.value) || null);
    const current = computed(() => ownPreset.value || PRESETS.find((p) => p.id === preset.value) || PRESETS[0]);
    const currentId = computed(() => current.value.id);
    const shownChannels = computed(() => current.value.channels.filter((n) => available.value.has(n)));
    get("/api/telemetry/presets").then((r) => {
      if (r.presets) own.value = r.presets;
      else if (readCustom().length) own.value = [{ id: "custom", name: "Custom", channels: readCustom() }];
      ownReady.value = true;
    }).catch((e) => showToast(e.message));
    let saving = Promise.resolve();
    function saveOwn(list) {
      const before = own.value;
      own.value = list;
      // one after the other, so a quick second change never arrives before the first
      saving = saving.then(() => put("/api/telemetry/presets", { presets: list })).catch((e) => {
        showToast(e.message);
        if (own.value === list) own.value = before;
      });
    }
    const presetEdit = reactive({ mode: "", name: "" }); // "" | "rename" | "delete"
    function freeName(base) {
      const used = new Set([...PRESETS.map((p) => p.label), ...own.value.map((p) => p.name)].map((n) => n.toLowerCase()));
      for (let i = 1; ; i++) { const n = i === 1 ? base : `${base} ${i}`; if (!used.has(n.toLowerCase())) return n; }
    }
    function newPreset(channels) {
      if (!ownReady.value) return;
      const p = { id: "p" + Date.now().toString(36) + Math.random().toString(36).slice(2, 6), name: freeName("Custom"), channels: [...channels] };
      saveOwn([...own.value, p]);
      setPreset(p.id);
    }
    function addPreset() { newPreset(current.value.channels); if (ownPreset.value) startRename(); }
    function startRename() { presetEdit.mode = "rename"; presetEdit.name = ownPreset.value.name; }
    function renamePreset() {
      const name = presetEdit.name.trim(), p = ownPreset.value;
      if (!p || !name) return;
      const same = (n) => n.toLowerCase() === name.toLowerCase();
      if (PRESETS.some((x) => same(x.label)) || own.value.some((x) => x.id !== p.id && same(x.name))) { showToast(`There is already a preset named ${name}.`); return; }
      saveOwn(own.value.map((x) => (x.id === p.id ? { ...x, name } : x)));
      presetEdit.mode = "";
    }
    function deletePreset() {
      const id = ownPreset.value?.id;
      setPreset("driver");
      if (id) saveOwn(own.value.filter((x) => x.id !== id));
    }
    // the page stays when only the address changes (back button, links): follow it
    watch(() => route.query.laps, (q) => { const next = parseLaps(q); if (next.map(lapKey).join() !== req.value.map(lapKey).join()) req.value = next; });
    watch(() => route.query.view, (v) => {
      const next = String(v || "driver");
      if (next !== preset.value) { preset.value = next; presetEdit.mode = ""; }
    });
    function setPreset(id) {
      preset.value = id;
      presetEdit.mode = "";
      router.replace({ query: { ...route.query, view: id === "driver" ? undefined : id } });
    }
    // Changing the channels changes the own preset; on a ready-made set it makes a new own preset.
    // Channels these laps don't have (another game) stay in the preset.
    function changeChannels(list) {
      const p = ownPreset.value;
      if (p) saveOwn(own.value.map((x) => (x.id === p.id ? { ...x, channels: list } : x)));
      else newPreset(list);
    }
    const removeChart = (name) => changeChannels(current.value.channels.filter((n) => n !== name));
    function toggleChannel(name) {
      const cur = current.value.channels;
      changeChannels(cur.includes(name) ? cur.filter((n) => n !== name) : [...cur, name]);
    }
    const picker = ref(false);
    const pickQ = ref("");
    const groups = computed(() => {
      const q = pickQ.value.trim().toLowerCase();
      const out = [];
      for (const c of available.value.values()) {
        if (q && !(c.label + " " + c.name).toLowerCase().includes(q)) continue;
        let g = out.find((x) => x.name === c.group);
        if (!g) out.push((g = { name: c.group, items: [] }));
        g.items.push(c);
      }
      return out;
    });

    // 3D map (D-190): the wall's channels are loaded like the graphs'
    const map3d = reactive(readMap3D());
    watch(map3d, () => saveMap3D({ ...map3d }), { deep: true });
    const wallChannels = computed(() => (map3d.mode === "3d" ? [map3d.h, map3d.c].filter((n) => n && n !== PEDALS && n !== LAPCOL) : []));

    // lap video (D-287): the OBS recording of each lap that has one
    // the recorded laps whose video may be shown: each lap's own, and the pieces of a realistic best lap made for
    // watching (D-316)
    const videoIds = () => [...new Set(laps.value.flatMap((l) => (l.best ? (l.best.video ? l.best.pieces.map((p) => p.lapId) : []) : [l.meta.lapId])).filter(Boolean))];
    const videos = ref({}); // lap id -> its video
    async function loadVideos() {
      const ids = videoIds();
      if (!ids.length) { videos.value = {}; return; }
      try {
        const d = await get(`/api/video/laps?ids=${ids.join(",")}`);
        videos.value = Object.fromEntries((d.laps || []).map((v) => [v.lapId, v]));
      } catch { videos.value = {}; }
    }
    watch([() => videoIds().join(), () => store.videoVersion], loadVideos, { immediate: true });
    // sync correction per recording and keeping per lap, on the lap cards (D-295)
    async function nudgeVideo(v, ms) {
      const next = (v.delayMs || 0) + ms;
      try {
        await put(`/api/video/files/${v.fileId}/delay`, { ms: next });
        for (const o of Object.values(videos.value)) if (o.fileId === v.fileId) { o.startMs += ms; o.delayMs = next; }
      } catch (e) { showToast(e.message); }
    }
    // the correction typed in (D-299): the value in ms, not a step
    function setVideoOffset(v, ev) {
      const want = Math.round(Number(String(ev.target.value).replace(",", ".").replace("−", "-")));
      if (!isFinite(want) || want < -5000 || want > 5000) {
        showToast("The video sync must be between −5000 and +5000 ms.");
        ev.target.value = v.delayMs || 0;
        return;
      }
      if (want !== (v.delayMs || 0)) nudgeVideo(v, want - (v.delayMs || 0));
    }
    async function starVideo(l, v) {
      const on = !v.starred;
      try { await put(`/api/video/laps/${v.lapId}/star`, { on }); v.starred = on; showToast(on ? `${l.label}: video kept for good` : `${l.label}: video follows the keep rules again`); }
      catch (e) { showToast(e.message); }
    }
    // the sync correction is folded away (D-303): open per recording, or shown when it is not 0
    const syncOpen = reactive({}); // file id -> true
    const videoChannels = computed(() => (Object.keys(videos.value).length ? ["SPEED", "GEAR", "STEERANGLE", "STEER"] : []));

    // loading: only the channels that are missing, per lap
    let loading = false, failed = false; // failed: stop asking again until the laps or channels change
    async function fetchMissing() {
      if (!ready.value || loading) return;
      loading = true;
      try {
        const wanted = [...new Set([...ALWAYS, ...CAR, ...shownChannels.value, ...wallChannels.value, ...videoChannels.value])].filter((n) => available.value.has(n));
        for (let i = 0; i < laps.value.length; i++) {
          const l = laps.value[i];
          const c = cache[l.key] || (cache[l.key] = { base: null, track: null, ch: {}, map: null });
          const missing = wanted.filter((n) => !(n in c.ch));
          const needMap = i === 0 && !c.map;
          if (!missing.length && c.base && !needMap) continue;
          const rest = `ch=${missing.map(enc).join(",")}${needMap ? "&map=1" : ""}`;
          const d = l.best ? (await get(bestUrl(l, rest))).lap : await get(`/api/telemetry/files/${l.fileId}/laps/${l.n}?${rest}`);
          if (!c.base) { c.base = markRaw({ dist: d.dist, distHz: d.distHz, distT0: d.distT0, lapMs: d.lapMs, resets: d.resets || [] }); c.track = markRaw(lapTrack(c.base)); }
          for (const cd of d.channels) c.ch[cd.name] = markRaw(cd);
          for (const n of missing) if (!(n in c.ch)) c.ch[n] = null; // not in this lap (e.g. no extra log)
          if (d.map) c.map = markRaw(d.map);
          ver.value++;
        }
      } catch (e) { failed = true; showToast(e.message); }
      finally { loading = false; }
      // the set may have changed while loading
      if (!failed && laps.value.some((l) => !cache[l.key] || [...shownChannels.value, ...wallChannels.value, ...videoChannels.value].some((n) => available.value.has(n) && !(n in cache[l.key].ch)))) fetchMissing();
    }
    watch([ready, shownChannels, wallChannels, videoChannels, () => laps.value.map((l) => l.key).join()], () => { failed = false; fetchMissing(); }, { immediate: true });

    // the shared view of all graphs and the map
    // playing: a lap video plays (it moves the cursor); jump: a click in a graph ({ x }); pannedAt: when the user last dragged a graph along the lap
    const view = reactive({ from: 0, to: 1, total: 1, cursor: null, sel: null, playing: false, jump: null, pannedAt: 0 });
    const ref0 = computed(() => { ver.value; const l = laps.value[0]; return l && cache[l.key]?.track; });
    watch(() => ref0.value?.total, (t) => { if (t) { view.total = t; view.from = 0; view.to = t; } }, { immediate: true });
    // every lap is stretched to the length of the first one (telemetry.js, aligner)
    function alignOf(l) {
      const r = laps.value[0];
      const c = cache[l.key], rc = r && cache[r.key];
      if (!c?.track || !rc?.track) return null;
      return l.key === r.key ? sameLap : aligner(rc.track, c.track);
    }
    function seriesOf(l, name) {
      const c = cache[l.key];
      const al = alignOf(l);
      if (!c || !c.ch[name] || !c.track || !al) return null;
      const k = l.key + "|" + name + "|" + laps.value[0].key;
      return memo[k] || (memo[k] = markRaw(series(c.ch[name], c.track, al.toRef)));
    }
    const deltas = computed(() => {
      ver.value;
      if (!ref0.value || laps.value.length < 2) return [];
      return laps.value.slice(1).map((l) => {
        const c = cache[l.key], al = alignOf(l);
        return c?.track && al ? { s: markRaw(delta(ref0.value, c.track, al)), color: l.color, name: l.label } : null;
      }).filter(Boolean);
    });
    const charts = computed(() => {
      ver.value;
      return shownChannels.value.map((name) => {
        const info = available.value.get(name);
        const lines = laps.value.map((l) => { const s = seriesOf(l, name); return s ? { s, color: l.color, name: l.label } : null; }).filter(Boolean);
        return { name, info, lines, wheel: !!info.wheel };
      });
    });
    const carLaps = computed(() => {
      ver.value;
      return laps.value.map((l) => ({ color: l.color, label: l.label, series: Object.fromEntries(CAR.map((n) => [n, seriesOf(l, n)]).filter(([, s]) => s)) }));
    });
    // resets to the track (rally stages, D-244) of every lap, on the first lap's distance
    const resetText = (r) => `Reset to the track at ${clock(r.t)}, ${(r.dist / 1000).toFixed(2)} km.` + (r.moved >= 20 ? ` The car was moved ${Math.round(r.moved)} m.` : "") + ` ${r.lost.toFixed(1)} s until it passed this point.`;
    const resetsOf = (l) => { ver.value; const al = alignOf(l); return al ? (cache[l.key]?.base?.resets || []).map((r) => ({ ...r, at: al.toRef(r.dist) })) : []; };
    const resetMarks = computed(() => laps.value.flatMap((l) => resetsOf(l).map((r, i) => ({ key: l.key + "r" + i, x: r.at, dist: r.dist, lap: l.key, color: l.color, text: (laps.value.length > 1 ? l.label + ": " : "") + resetText(r) }))));
    // where a realistic best lap changes from one lap to the next (D-314); filled = checked with the car position
    const lapOf = (b, p) => (b.sessions > 1 ? `${when(p.startedAt)} lap ${p.lap}` : `lap ${p.lap}`);
    const joinMarks = computed(() => {
      ver.value;
      return laps.value.flatMap((l) => {
        const al = alignOf(l);
        if (!l.best || !al) return [];
        const ps = l.best.pieces;
        return ps.slice(1).map((p, i) => ({ key: l.key + "j" + i, kind: "join", certain: p.certain, x: al.toRef(p.from), dist: p.from, lap: l.key, color: l.color,
          text: `${l.label}: ${lapOf(l.best, ps[i])} → ${lapOf(l.best, p)} at ${(p.from / 1000).toFixed(2)} km` + (p.certain ? "" : " (less accurate: no car position on one of them)") }));
      });
    });
    const marks = computed(() => [...resetMarks.value, ...joinMarks.value]);
    const map = computed(() => { ver.value; const l = laps.value[0]; return l && cache[l.key]?.map; });
    const laps3d = computed(() => {
      ver.value;
      return laps.value.map((l) => {
        const al = alignOf(l);
        return { key: l.key, fileId: l.fileId, n: l.n, path: l.best ? `/api/telemetry/files/${l.fileId}/laps/${l.n}/best/path?${bestQuery(l)}` : "", color: l.color, label: l.label, fromRef: al ? al.fromRef : (v) => v,
          h: seriesOf(l, map3d.h), c: map3d.c === PEDALS || map3d.c === LAPCOL ? null : seriesOf(l, map3d.c), th: seriesOf(l, "THROTTLE"), br: seriesOf(l, "BRAKE") };
      });
    });
    const channels3d = computed(() => [...available.value.values()].map((c) => ({ name: c.name, label: c.label, unit: c.unit })));

    // the laps with a video, with what the video panel needs: lap time ↔ distance on the first lap
    const videoLaps = computed(() => {
      ver.value;
      return laps.value.map((l) => {
        const c = cache[l.key], al = alignOf(l);
        let v = videos.value[l.meta.lapId], segments = null;
        if (l.best) {
          // a realistic best lap made of laps with a recording (D-316): each piece plays from its own lap's video,
          // from its lap time t0 on. start: the video time of the best lap's time 0 in that recording.
          if (!l.best.video) return null;
          segments = l.best.pieces.map((p) => {
            const pv = videos.value[p.lapId];
            return pv ? { at: p.at, fileId: pv.fileId, start: pv.startMs / 1000 + p.t0 - p.at, ready: pv.ready, format: pv.format } : null;
          });
          if (!segments.length || segments.some((s) => !s)) return null;
          v = { lapId: 0, fileId: segments[0].fileId, startMs: Math.round(segments[0].start * 1000), ready: segments.every((s) => s.ready), sync: "pieces", delayMs: 0, format: segments[0].format };
        }
        if (!v || !c?.track || !al) return null;
        return { key: l.key, label: l.label, color: l.color, lapId: l.meta.lapId, video: v, segments, lapS: c.track.lapS, game: l.file.game, car: l.file.car, stage: l.kind === "stage",
          timeAt: (x) => c.track.timeAt(al.fromRef(x)),
          refAt: (t) => al.toRef(c.track.distAt(t)),
          value: (name, x) => { const sr = seriesOf(l, name); return sr ? valueAt(sr, x, name === "GEAR") : null; } };
      }).filter(Boolean);
    });
    // Track view (D-190, D-294): 2D, 3D, or Video when a compared lap has one; a remembered Video
    // falls back to 2D for laps without video
    const trackView = computed(() => (map3d.mode === "video" && !videoLaps.value.length ? "2d" : map3d.mode));
    const trackViews = computed(() => [["2d", "2D"], ["3d", "3D"], ...(videoLaps.value.length ? [["video", "Video"]] : [])]);

    // cursor read-out: distance and lap time at the cursor
    const atCursor = computed(() => {
      ver.value;
      if (view.cursor === null) return null;
      return { km: (view.cursor / 1000).toFixed(3), times: laps.value.map((l) => {
        const t = cache[l.key]?.track;
        const al = alignOf(l);
        return { color: l.color, t: t && al ? t.timeAt(al.fromRef(view.cursor)) : null };
      }) };
    });

    // corner table (with two laps or more)
    const corners = computed(() => {
      ver.value;
      if (laps.value.length < 2 || !ref0.value) return [];
      const refSpeed = seriesOf(laps.value[0], "SPEED");
      const stored = sameTrack.value ? files[laps.value[0].fileId]?.turns : null;
      const list = stored && stored.length ? turnsFrom(stored, refSpeed, ref0.value.total) : findCorners(refSpeed, ref0.value.total);
      return list.map((c, k) => {
        const refMin = minIn(refSpeed, c.start, c.end), refTop = maxIn(refSpeed, c.apex, c.end);
        const refBrake = brakePoint(seriesOf(laps.value[0], "BRAKE"), c.start, c.apex);
        const cmp = laps.value.slice(1).map((l, i) => {
          const d = deltas.value[i]?.s;
          const dt = d ? valueAt(d, c.end) - valueAt(d, c.start) : null;
          const sp = seriesOf(l, "SPEED");
          const mn = sp ? minIn(sp, c.start, c.end) : null, top = sp ? maxIn(sp, c.apex, c.end) : null;
          const br = brakePoint(seriesOf(l, "BRAKE"), c.start, c.apex);
          // reasons that explain the result: only those pointing the same way as the time (a lap that
          // lost time braked earlier, was slower at the apex or slower out of the turn)
          const why = [];
          const lost = dt !== null && dt > 0;
          if (dt !== null && Math.abs(dt) >= 0.01) {
            if (br !== null && refBrake !== null && Math.abs(br - refBrake) >= 8 && (br < refBrake) === lost) why.push(`Braking ${Math.round(Math.abs(br - refBrake))} m ${br > refBrake ? "later" : "earlier"}`);
            if (mn !== null && Math.abs(mn - refMin) >= 2 && (mn < refMin) === lost) why.push(`Minimum speed ${mn > refMin ? "+" : "−"}${Math.abs(mn - refMin).toFixed(0)} km/h`);
            if (top !== null && refTop !== null && Math.abs(top - refTop) >= 3 && (top < refTop) === lost) why.push(`Exit speed ${top > refTop ? "+" : "−"}${Math.abs(top - refTop).toFixed(0)} km/h`);
          }
          return { color: l.color, dt, why: why.length ? why.slice(0, 2).join(" · ") : dt !== null && Math.abs(dt) >= 0.05 ? "No single cause: see the graphs" : "" };
        });
        return { n: c.label || String(k + 1), ...c, refMin, cmp };
      });
    });
    const zoomTo = (a, b) => { view.from = Math.max(0, a); view.to = Math.min(view.total, b); };
    const wholeLap = () => zoomTo(0, view.total);

    function makeFirst(i) {
      const list = [...req.value];
      const [l] = list.splice(i, 1);
      list.unshift(l);
      setLaps(list);
    }
    // reference lap: one per car on a track; set or cleared straight from a lap card
    // A realistic best lap can be the reference too (D-314): kept as "the realistic best of these laps".
    async function toggleRef(l) {
      const on = !l.meta.reference;
      const same = (f) => f && f.file.car === l.file.car && f.file.track.toLowerCase() === l.file.track.toLowerCase();
      try {
        await put(`/api/telemetry/files/${l.fileId}/laps/${l.n}/reference`, l.best ? { on, best: l.best.scope } : { on });
        if (on) { // the car's earlier reference
          for (const f of Object.values(files)) if (same(f)) for (const m of f.laps) m.reference = false;
          for (const [k, b] of Object.entries(bests)) if (b && same(files[k.split(":")[0]])) b.reference = false;
        }
        if (l.best) bests[l.key].reference = on;
        else l.meta.reference = on;
        const what = l.best ? "The realistic best lap is now the reference" : "Reference lap";
        showToast(on ? `${what} for the ${l.file.carName} at ${l.file.trackName}` : "Reference lap cleared");
      } catch (e) { showToast(e.message); }
    }
    const removeLap = (i) => setLaps(req.value.filter((_, j) => j !== i));
    function setLaps(list) {
      req.value = list;
      router.replace({ query: { ...route.query, laps: list.map(lapKey).join(",") } });
    }
    const finalDelta = (i) => {
      if (i === 0 || !laps.value[0]) return "";
      return signed((laps.value[i].meta.lapMs - laps.value[0].meta.lapMs) / 1000);
    };
    const backTo = computed(() => {
      const f = laps.value[0]?.file;
      if (!f) return "/telemetry";
      const cars = [...new Set(laps.value.map((l) => l.file.car))];
      return `/telemetry/${f.game}/${enc(f.track)}?car=${cars.map(enc).join(",")}&sel=${req.value.filter((l) => !l.best).map(lapKey).join(",")}`;
    });
    watchEffect(() => {
      const f = laps.value[0]?.file;
      setCrumbs([{ label: "Telemetry", to: "/telemetry" },
        ...(f ? [{ label: f.trackName, to: backTo.value }] : []),
        { label: "Lap analysis" }]);
    });

    // result strip: what a driver wants to know first
    function share(s, test) {
      if (!s || !s.y.length) return null;
      let n = 0;
      for (let i = 0; i < s.y.length; i++) if (test(s.y[i])) n++;
      return (n / s.y.length) * 100;
    }
    const facts = computed(() => {
      ver.value;
      return laps.value.map((l) => {
        const sp = seriesOf(l, "SPEED"), th = seriesOf(l, "THROTTLE"), br = seriesOf(l, "BRAKE");
        let top = null;
        if (sp) for (let i = 0; i < sp.y.length; i++) if (top === null || sp.y[i] > top) top = sp.y[i];
        return { color: l.color, top, full: share(th, (v) => v >= 98), brake: share(br, (v) => v > 5) };
      });
    });
    const extremes = computed(() => {
      const list = corners.value.filter((c) => c.cmp[0] && c.cmp[0].dt !== null);
      if (!list.length) return null;
      const loss = list.reduce((a, b) => (b.cmp[0].dt > a.cmp[0].dt ? b : a));
      const gain = list.reduce((a, b) => (b.cmp[0].dt < a.cmp[0].dt ? b : a));
      return { loss: loss.cmp[0].dt >= 0.05 ? loss : null, gain: gain.cmp[0].dt <= -0.05 ? gain : null };
    });
    const total = computed(() => (laps.value.length > 1 ? (laps.value[1].meta.lapMs - laps.value[0].meta.lapMs) / 1000 : null));
    const barMax = computed(() => Math.max(0.05, ...corners.value.flatMap((c) => c.cmp.map((x) => Math.abs(x.dt || 0)))));
    const bar = (dt) => ({ width: Math.min(100, (Math.abs(dt || 0) / barMax.value) * 100) + "%" });
    const mapCorners = computed(() => corners.value.map((c) => ({ n: c.n, dist: c.apex, name: c.name })));
    const officialTurns = computed(() => !!(sameTrack.value && files[laps.value[0]?.fileId]?.officialTurns));
    // a time on the lap clock: "38.28 s", or "1:05.43" from a minute on
    const clock = (t) => { const m = Math.floor(t / 60); return m > 0 ? `${m}:${(t - m * 60).toFixed(2).padStart(5, "0")}` : t.toFixed(2) + " s"; };
    const pct = (v) => (v === null ? "–" : v.toFixed(0) + "%");
    const kmh = (v) => (v === null ? "–" : v.toFixed(0));
    // data packs (D-201): this lap with its telemetry

    return { resetText, resetsOf, marks, resetMarks, bestLaps, addBest, bestScope, bestVideo, hasBest, req, laps, ready, badLap, sameTrack, sameCar, error, colors, view, charts, deltas, carLaps, map, atCursor, corners, PRESETS, own, ownPreset, ownReady, currentId, presetEdit, addPreset, startRename, renamePreset, deletePreset, setPreset,
      picker, pickQ, groups, shownChannels, toggleChannel, removeChart, zoomTo, wholeLap, makeFirst, removeLap, finalDelta, backTo,
      facts, extremes, total, bar, mapCorners, toggleRef, officialTurns, pct, kmh, lapTime, signed, clock, kindLabel, map3d, laps3d, channels3d, videoLaps, trackView, trackViews, videos, nudgeVideo, setVideoOffset, starVideo, syncOpen };
  },
  template: `
    <main class="page page-wide ta-page">
      <div v-if="!req.length" class="empty">
        <h2>No laps selected</h2>
        <div class="empty-body"><p>Choose laps on a track's page in <router-link to="/telemetry">Telemetry</router-link>.</p></div>
      </div>
      <Loading v-else-if="!ready" :error="error || badLap" back="/telemetry" back-label="Back to Telemetry" :text="req.some((l) => l.best) ? 'Loading… working out the realistic best lap can take a few seconds.' : 'Loading…'" />
      <template v-else>
        <header class="page-head">
          <div>
            <h1 class="page-title">{{ laps[0].file.trackName }}</h1>
            <p class="page-sub">{{ sameCar ? laps[0].file.carName : laps.map(l => l.file.carName).filter((c, i, a) => a.indexOf(c) === i).join(' · ') }}<span v-if="map && map.source === 'position'" class="tag tag-ok" title="Track map from the car position in SetupMan's extra log">Map from car position</span></p>
          </div>
          <div class="page-actions"><router-link :to="backTo" class="btn">{{ laps.length < 4 ? 'Add or change laps' : 'Change laps' }}</router-link></div>
        </header>
        <p v-if="!sameTrack" class="notice">These laps are not all on the same track; the comparison lines them up by distance only.</p>

        <ol class="ta-laps">
          <li v-for="(l, i) in laps" :key="l.key" class="ta-lap" :style="{ '--c': l.color }">
            <span class="ta-lap-top">
              <span class="ta-lap-name">{{ l.label }}</span>
              <ExtBadge :by="l.file.ext" />
              <span v-if="i === 0 && laps.length > 1" class="ta-lap-role">compared against</span>
            </span>
            <span class="ta-lap-time">{{ lapTime(l.meta.lapMs) }}</span>
            <span v-if="l.label !== l.setup" class="ta-lap-setup">{{ l.setup }}</span>
            <template v-if="l.best">
              <span class="ta-lap-when" :title="bestLaps(l.best).full + '\\n\\nPieced together from these laps, joined only where the car was in the same state on both: same speed, gear and pedals, little cornering and, where SetupMan has the car position, the same place on the track heading the same way. An early apex and a late apex are never joined.'">
                {{ l.best.scope === 'all' ? l.best.sessions + ' sessions' : l.when }}, {{ bestLaps(l.best).short }}
              </span>
              <span class="ta-lap-best">
                <span>{{ l.best.pieces.length - 1 }} {{ l.best.pieces.length === 2 ? 'join' : 'joins' }}<template v-if="l.best.uncertain">, {{ l.best.uncertain }} less accurate</template> · {{ l.best.laps }} laps used<template v-if="l.best.video">, all with video</template></span>
                <span>Best real lap {{ lapTime(l.best.bestMs) }}</span>
                <span title="Each sector's fastest time from any of these laps, added up. Data loggers call this the theoretical lap; no driver can drive it, because the sectors don't fit together.">Best sectors added up {{ lapTime(l.best.sumMs) }} (not drivable)</span>
              </span>
              <span v-if="l.best.uncertain" class="ta-lap-note" title="Some of these laps have no car position (older ACC laps, before SetupMan's extra log). They are lined up by their speed trace, which can be a few metres off. Joins on them are marked with an open dot.">Open dots: joins without car position</span>
            </template>
            <span v-else class="ta-lap-when">{{ l.when }}<template v-if="!l.label.startsWith('Lap ') && !l.label.includes(', lap ')">, lap {{ l.meta.lap }}</template><template v-if="l.kind">, {{ kindLabel(l.kind).toLowerCase() }}</template></span>
            <span v-if="i" class="ta-lap-delta" :class="l.meta.lapMs > laps[0].meta.lapMs ? 'is-loss' : l.meta.lapMs < laps[0].meta.lapMs ? 'is-gain' : ''">{{ finalDelta(i) }}</span>
            <span v-if="resetsOf(l).length" class="ta-lap-resets">
              <button v-for="(r, k) in resetsOf(l)" :key="k" type="button" class="ta-reset" :title="resetText(r) + ' Click to zoom in.'" @click="zoomTo(r.at - 150, r.at + 150); view.cursor = r.at">
                <svg viewBox="0 0 16 16" width="13" height="13" aria-hidden="true"><path d="M13 8a5 5 0 1 1-1.6-3.7M13 1.5V5H9.5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>Reset {{ clock(r.t) }}, {{ r.lost.toFixed(0) }} s lost</button>
            </span>
            <span v-if="trackView === 'video'" class="ta-lap-video">
              <template v-if="videos[l.meta.lapId]">
                <span v-if="syncOpen[videos[l.meta.lapId].fileId] || videos[l.meta.lapId].delayMs" class="ta-lap-sync" title="Moves this recording against its telemetry when the picture is early or late. To set it by hand: pause where the game's own lap timer is easy to read on the picture and compare it with SetupMan's lap time on the picture. If the game's timer is ahead (shows more), lower the value by the difference; if it is behind, raise it. Positive values show the picture later.">Sync
                  <button type="button" class="btn btn-sm btn-quiet" @click="nudgeVideo(videos[l.meta.lapId], -50)" :aria-label="'Picture 50 ms earlier, ' + l.label">−50</button>
                  <input type="number" class="ta-sync-ms" step="10" min="-5000" max="5000" :value="videos[l.meta.lapId].delayMs || 0" @change="setVideoOffset(videos[l.meta.lapId], $event)" @keydown.enter="$event.target.blur()" :aria-label="'Video sync in milliseconds, ' + l.label">
                  <span class="ta-sync-unit">ms</span>
                  <button type="button" class="btn btn-sm btn-quiet" @click="nudgeVideo(videos[l.meta.lapId], 50)" :aria-label="'Picture 50 ms later, ' + l.label">+50</button>
                </span>
                <button v-else type="button" class="btn-link ta-keep" @click="syncOpen[videos[l.meta.lapId].fileId] = true" title="Only needed when the picture is early or late against the telemetry">Adjust sync</button>
                <button type="button" class="btn-link ta-keep" :class="{ on: videos[l.meta.lapId].starred }" :aria-pressed="!!videos[l.meta.lapId].starred" @click="starVideo(l, videos[l.meta.lapId])"
                  title="Kept videos are never removed by the disk limit">{{ videos[l.meta.lapId].starred ? '★ Video kept' : '☆ Keep video' }}</button>
              </template>
              <span v-else-if="l.best && l.best.video" class="ta-lap-novideo">Each piece plays from its own lap's video</span>
              <span v-else-if="l.best && l.best.canVideo" class="ta-lap-novideo">Choose <b>Only laps with video</b> to watch it</span>
              <span v-else class="ta-lap-novideo">No video for this lap</span>
            </span>
            <span class="ta-lap-tools">
              <button v-if="i" type="button" class="btn-link" @click="makeFirst(i)" title="Compare the other laps with this one">Compare against this</button>
              <button v-if="!l.best && laps.length < 4 && !hasBest(l)" type="button" class="btn-link" @click="addBest(l)"
                title="The fastest lap that can be pieced together from this session's laps with the same setup version, joined only where the car was in the same state">Add realistic best</button>
              <template v-if="l.best && l.best.canAll">
                <button v-if="l.best.scope !== 'all'" type="button" class="btn-link" @click="bestScope(i, 'all')" title="Use the laps of every session driven with this setup version (track conditions may differ)">Use all sessions</button>
                <button v-else type="button" class="btn-link" @click="bestScope(i, 'session')" title="Use only the laps of this session (same track conditions)">This session only</button>
              </template>
              <template v-if="l.best && (l.best.canVideo || l.best.video)">
                <button v-if="!l.best.video" type="button" class="btn-link" @click="bestVideo(i, true)" title="Piece it together only from laps with a recording, so it can be watched in the Video view (may be slower)">Only laps with video</button>
                <button v-else type="button" class="btn-link" @click="bestVideo(i, false)" title="Use every lap again, with or without a recording">All laps</button>
              </template>
              <button v-if="l.meta.complete && !l.best || l.best && !l.best.video" type="button" class="btn-link ta-ref" :class="{ on: l.meta.reference }" @click="toggleRef(l)" :aria-pressed="!!l.meta.reference"
                :title="l.meta.reference ? 'Reference lap for the ' + l.file.carName + ' on this track. Click to clear.' : 'Make this ' + (l.best ? 'realistic best lap' : 'lap') + ' the reference lap for the ' + l.file.carName + ' on this track (one per car)' + (l.best && l.best.scope === 'all' ? '. It grows with new sessions driven with this setup version.' : '')">{{ l.meta.reference ? '★ Reference lap' : '☆ Make reference' }}</button>
              <button v-if="laps.length > 1" type="button" class="btn-link" @click="removeLap(i)">Remove</button>
            </span>
          </li>
        </ol>

        <section class="ta-results" aria-label="Result">
          <div v-if="total !== null" class="ta-result ta-hero" :class="total > 0 ? 'is-loss' : total < 0 ? 'is-gain' : ''">
            <span class="ta-result-label">{{ laps[1].label }} against {{ laps[0].label }}</span>
            <b class="ta-hero-value">{{ signed(total) }} s</b>
            <span class="ta-result-sub">{{ total > 0 ? 'slower' : total < 0 ? 'faster' : 'equal' }} over the lap</span>
          </div>
          <button v-if="extremes && extremes.loss" type="button" class="ta-result ta-click is-loss" @click="zoomTo(extremes.loss.start - 50, extremes.loss.end + 50)">
            <span class="ta-result-label">Most time lost<template v-if="laps.length > 2">, {{ laps[1].label }}</template></span>
            <b class="ta-result-big">{{ signed(extremes.loss.cmp[0].dt) }} s</b>
            <span class="ta-result-sub" :title="extremes.loss.name || null">T{{ extremes.loss.n }}{{ extremes.loss.cmp[0].why ? ': ' + extremes.loss.cmp[0].why.toLowerCase() : '' }}</span>
          </button>
          <button v-if="extremes && extremes.gain" type="button" class="ta-result ta-click is-gain" @click="zoomTo(extremes.gain.start - 50, extremes.gain.end + 50)">
            <span class="ta-result-label">Most time gained<template v-if="laps.length > 2">, {{ laps[1].label }}</template></span>
            <b class="ta-result-big">{{ signed(extremes.gain.cmp[0].dt) }} s</b>
            <span class="ta-result-sub" :title="extremes.gain.name || null">T{{ extremes.gain.n }}{{ extremes.gain.cmp[0].why ? ': ' + extremes.gain.cmp[0].why.toLowerCase() : '' }}</span>
          </button>
          <div class="ta-result">
            <span class="ta-result-label">Top speed, km/h</span>
            <span class="ta-multi"><b v-for="(f, i) in facts" :key="i" :style="{ color: f.color }">{{ kmh(f.top) }}</b></span>
          </div>
          <div class="ta-result">
            <span class="ta-result-label">Full throttle</span>
            <span class="ta-multi"><b v-for="(f, i) in facts" :key="i" :style="{ color: f.color }">{{ pct(f.full) }}</b></span>
          </div>
          <div class="ta-result">
            <span class="ta-result-label">On the brakes</span>
            <span class="ta-multi"><b v-for="(f, i) in facts" :key="i" :style="{ color: f.color }">{{ pct(f.brake) }}</b></span>
          </div>
        </section>

        <LapVideo v-if="trackView === 'video'" class="ta-video-card" :laps="videoLaps" :view="view">
          <template #lead>
            <h2 class="ta-card-title">Track</h2>
            <div class="segmented seg-sm" role="radiogroup" aria-label="Track view">
                <button v-for="tv in trackViews" :key="tv[0]" type="button" role="radio" :aria-checked="trackView === tv[0]" :class="{ on: trackView === tv[0] }" @click="map3d.mode = tv[0]">{{ tv[1] }}</button>
              </div>
          </template>
        </LapVideo>

        <section v-if="trackView === '3d'" class="ta-card ta-3d-card">
          <Tele3D :game="laps[0].file.game" :track="laps[0].file.track" :view="view" :laps="laps3d" :channels="channels3d" :wall="map3d" :corners="mapCorners" :marks="marks">
            <template #lead>
              <h2 class="ta-card-title">Track</h2>
              <div class="segmented seg-sm" role="radiogroup" aria-label="Track view">
                <button v-for="tv in trackViews" :key="tv[0]" type="button" role="radio" :aria-checked="trackView === tv[0]" :class="{ on: trackView === tv[0] }" @click="map3d.mode = tv[0]">{{ tv[1] }}</button>
              </div>
            </template>
          </Tele3D>
        </section>

        <div class="ta-bench" :class="{ 'is-3d': trackView === '3d' }">
          <aside class="ta-side">
            <section v-if="trackView !== '3d'" class="ta-card ta-map-card">
              <div class="ta-card-head">
                <h2 class="ta-card-title">{{ trackView === 'video' ? 'Track map' : 'Track' }}</h2>
                <div v-if="trackView === '2d'" class="segmented seg-sm" role="radiogroup" aria-label="Track view">
                  <button v-for="tv in trackViews" :key="tv[0]" type="button" role="radio" :aria-checked="trackView === tv[0]" :class="{ on: trackView === tv[0] }" @click="map3d.mode = tv[0]">{{ tv[1] }}</button>
                </div>
                <button type="button" class="btn btn-sm" @click="wholeLap" :disabled="view.from <= 0.5 && view.to >= view.total - 0.5">Whole lap</button>
              </div>
              <TeleMap v-if="map" :map="map" :view="view" :gain="deltas[0] ? deltas[0].s : null" :corners="mapCorners" :marks="marks" />
              <p v-else class="panel-hint">Loading the map…</p>
              <p v-if="deltas.length" class="ta-legend"><i class="lg-gain"></i>{{ laps[1].label }} faster <i class="lg-loss"></i>{{ laps[1].label }} slower</p>
            </section>
            <section class="ta-card">
              <div class="ta-card-head"><h2 class="ta-card-title">Car</h2></div>
              <TeleCar :laps="carLaps" :view="view" />
            </section>
          </aside>

          <section class="ta-card ta-charts">
            <div class="ta-toolbar">
              <div class="segmented" role="radiogroup" aria-label="Graphs">
                <button v-for="p in PRESETS" :key="p.id" type="button" role="radio" :aria-checked="currentId === p.id" :class="{ on: currentId === p.id }" @click="setPreset(p.id)">{{ p.label }}</button>
                <button v-for="p in own" :key="p.id" type="button" role="radio" :aria-checked="currentId === p.id" :class="{ on: currentId === p.id }" @click="setPreset(p.id)">{{ p.name }}</button>
              </div>
              <form v-if="presetEdit.mode === 'rename' && ownPreset" class="ta-preset-edit" @submit.prevent="renamePreset">
                <input v-model="presetEdit.name" maxlength="30" aria-label="Preset name" v-focus @keydown.esc="presetEdit.mode = ''">
                <button type="submit" class="btn btn-sm btn-primary" :disabled="!presetEdit.name.trim()">Save name</button>
                <button type="button" class="btn btn-sm" @click="presetEdit.mode = ''">Cancel</button>
              </form>
              <span v-else-if="presetEdit.mode === 'delete' && ownPreset" class="ta-preset-edit">
                <span>Delete preset {{ ownPreset.name }}?</span>
                <button type="button" class="btn btn-sm" @click="deletePreset">Delete preset</button>
                <button type="button" class="btn btn-sm" @click="presetEdit.mode = ''">Cancel</button>
              </span>
              <span v-else class="ta-preset-edit">
                <button type="button" class="btn btn-sm" :disabled="!ownReady || own.length >= 20" @click="addPreset">Add preset</button>
                <template v-if="ownPreset">
                  <button type="button" class="btn btn-sm" @click="startRename">Rename</button>
                  <button type="button" class="btn btn-sm" @click="presetEdit.mode = 'delete'">Delete</button>
                </template>
              </span>
              <button type="button" class="btn btn-sm" @click="picker = !picker" :aria-expanded="picker">Channels</button>
              <span class="ta-cursor">
                <template v-if="atCursor"><b>{{ atCursor.km }} km</b><span v-for="(t, i) in atCursor.times" :key="i" :style="{ color: t.color }">{{ t.t !== null ? clock(t.t) : '' }}</span></template>
                <span v-else class="ta-hint">Point at a graph or the map; drag to move along the lap, Shift + drag or Ctrl + wheel to zoom, double-click for the whole lap; click a graph to play the video from there</span>
              </span>
            </div>
            <div v-if="picker" class="ta-picker">
              <div class="ta-picker-head">
                <input v-model="pickQ" type="search" class="search" placeholder="Find a channel" aria-label="Find a channel" v-focus>
                <span class="ta-picker-note">Ticked channels are shown as graphs. {{ ownPreset ? 'Changes are saved in ' + ownPreset.name + '.' : 'Changing them creates a preset of your own.' }}</span>
                <button type="button" class="btn btn-sm" @click="picker = false">Done</button>
              </div>
              <div class="ta-picker-groups">
                <fieldset v-for="g in groups" :key="g.name" class="ta-group">
                  <legend>{{ g.name }}</legend>
                  <label v-for="c in g.items" :key="c.name" class="ta-chan">
                    <input type="checkbox" :checked="shownChannels.includes(c.name)" @change="toggleChannel(c.name)">
                    <span>{{ c.label }}</span><span v-if="c.source === 'extra'" class="tag tag-ok">extra</span>
                  </label>
                </fieldset>
              </div>
            </div>
            <TeleChart v-if="deltas.length" label="Time difference" :unit="'s, against ' + laps[0].label" :lines="deltas" :marks="marks" :view="view" :height="130" is-delta fixed class="tc-delta" />
            <TeleChart v-for="(c, i) in charts" :key="c.name" :label="c.info.label" :unit="c.info.unit" :lines="c.lines" :marks="marks" :view="view"
              :step="c.info.step" :height="c.wheel ? 96 : 132" :axis="i === charts.length - 1" @remove="removeChart(c.name)" />
            <p v-if="!charts.length" class="panel-hint">No graphs shown. Select Channels to choose some.</p>
          </section>
        </div>

        <section v-if="corners.length" class="ta-card ta-corners">
          <div class="ta-card-head">
            <h2 class="ta-card-title">Turns</h2>
            <span class="ta-card-note">Time gained or lost per turn against {{ laps[0].label }}. Click a turn to zoom in. <template v-if="officialTurns">Official turn numbers; point at one for its name where known.</template><template v-else>Turns are SetupMan's own count of the track's slow points (no official numbers for this track yet).</template></span>
          </div>
          <div class="table-scroll">
            <table class="tt-table ta-corner-table">
              <thead><tr><th>Turn</th><th class="tt-num">At</th><th class="tt-num">Min. speed ({{ laps[0].label }})</th>
                <th v-for="(l, i) in laps.slice(1)" :key="i" class="ta-bar-head"><i class="lap-dot" :style="{ background: l.color }"></i>{{ l.label }}</th>
                <th>Why ({{ laps[1].label }})</th></tr></thead>
              <tbody>
                <tr v-for="c in corners" :key="c.n" class="ta-corner" tabindex="0" @click="zoomTo(c.start - 50, c.end + 50)" @keyup.enter="zoomTo(c.start - 50, c.end + 50)">
                  <td><span class="ta-corner-n" :title="c.name || null">T{{ c.n }}</span></td>
                  <td class="tt-num">{{ (c.apex / 1000).toFixed(2) }} km</td>
                  <td class="tt-num">{{ c.refMin !== null ? c.refMin.toFixed(0) + ' km/h' : '' }}</td>
                  <td v-for="(x, i) in c.cmp" :key="i" class="ta-bar-cell"><span class="ta-bar-wrap">
                    <span class="ta-divbar">
                      <span class="ta-divbar-half left"><i v-if="x.dt <= -0.01" class="is-gain" :style="bar(x.dt)"></i></span>
                      <span class="ta-divbar-zero"></span>
                      <span class="ta-divbar-half right"><i v-if="x.dt >= 0.01" class="is-loss" :style="bar(x.dt)"></i></span>
                    </span>
                    <b class="ta-dt" :class="x.dt >= 0.01 ? 'is-loss' : x.dt <= -0.01 ? 'is-gain' : ''">{{ signed(x.dt) }}</b></span>
                  </td>
                  <td class="ta-why">{{ c.cmp[0].why }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </template>
    </main>`,
};
