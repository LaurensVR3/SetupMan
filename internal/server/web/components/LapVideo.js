// Video in Lap analysis (D-287; a Track view next to 2D and 3D, D-294): the OBS recording of each lap, kept in step with the graphs.
// Paused, the videos follow the cursor (point at a graph or the map). Playing, the first video leads:
// its lap time moves the cursor, and the other videos keep to the same track position (or the same
// lap time), nudging their speed to stay in step. The overlay is drawn by SetupMan, not burned in.
import { ref, reactive, computed, watch, onMounted, onBeforeUnmount, nextTick } from "vue";
import { showToast, store } from "../store.js";
import { signed } from "../telemetry.js";
import { put } from "../api.js";
import { syncFile } from "../videosync.js";

const PREF_KEY = "setupman.video.view";
// what the telemetry on the picture shows (D-295), each switchable
const HUD = [["clock", "Lap time"], ["gap", "Gap"], ["speed", "Speed"], ["gear", "Gear"], ["pedals", "Pedals"], ["steer", "Steering"]];
const readPrefs = () => {
  const hud = Object.fromEntries(HUD.map((h) => [h[0], true]));
  const def = { mode: "side", sync: "position", overlay: true, ghost: 0.5, blend: "normal", split: 0.5, rate: 1, size: "fit", sound: 0, hud };
  try {
    const st = JSON.parse(localStorage.getItem(PREF_KEY)) || {};
    const out = { ...def, ...st, hud: { ...hud, ...(st.hud || {}) } };
    if (out.blend !== "split") out.blend = "normal"; // Difference was replaced by Split (D-306)
    return out;
  } catch { return def; }
};
const PRE = 1.5; // seconds shown before the line, so the lap's start can be seen coming

export const LapVideo = {
  props: { laps: { type: Array, required: true }, view: { type: Object, required: true } },
  setup(props) {
    const prefs = reactive(readPrefs());
    watch(prefs, () => { try { localStorage.setItem(PREF_KEY, JSON.stringify({ ...prefs })); } catch { /* private window */ } });
    const els = ref([]);           // <video> per shown lap
    const playing = ref(false);
    const failed = reactive({});   // lap key -> message
    const single = ref(0);         // shown lap in single mode
    const ready = computed(() => props.laps.filter((l) => l.video.ready));
    const shown = computed(() => {
      const list = ready.value;
      if (!list.length) return [];
      if (prefs.mode === "single" || list.length === 1) return [list[Math.min(single.value, list.length - 1)]];
      return list.slice(0, prefs.mode === "ghost" ? 2 : 4);
    });
    const mode = computed(() => (shown.value.length < 2 ? "single" : prefs.mode));

    // Size (D-299): the pictures as large as the space allows. Side by side, above each other or
    // 2 × 2, whichever gives the biggest pictures; Normal keeps the graphs in view below (half the
    // window height on large screens), Large uses the whole window height, Full screen the screen.
    const card = ref(null), main = ref(null), controls = ref(null);
    const box = reactive({ w: 0, ctl: 0, vh: window.innerHeight, vw: window.innerWidth });
    const aspect = ref(16 / 9); // of the first video, once known
    const fullscreen = ref(false);
    let ro = null;
    const onResize = () => { box.vh = window.innerHeight; box.vw = window.innerWidth; };
    const onFs = () => { fullscreen.value = !!card.value && document.fullscreenElement === card.value; };
    onMounted(() => {
      window.addEventListener("resize", onResize);
      document.addEventListener("fullscreenchange", onFs);
      if (window.ResizeObserver) {
        ro = new ResizeObserver((es) => {
          for (const e of es) {
            if (e.target === main.value) box.w = e.contentRect.width;
            else box.ctl = e.target.offsetHeight;
          }
        });
        if (main.value) ro.observe(main.value);
        if (controls.value) ro.observe(controls.value);
      } else if (main.value) box.w = main.value.clientWidth;
    });
    onBeforeUnmount(() => {
      window.removeEventListener("resize", onResize);
      document.removeEventListener("fullscreenchange", onFs);
      if (ro) ro.disconnect();
    });
    const onMeta = (ev, i) => { const v = ev.target; if (i === 0 && v.videoWidth && v.videoHeight) aspect.value = v.videoWidth / v.videoHeight; };
    const fit = computed(() => {
      const n = mode.value === "side" ? shown.value.length : 1;
      const big = box.vw >= 1181 && box.vh >= 600; // the card stays in view above the graphs (style.css)
      // Large and full screen: the controls are a row above the videos (style.css), so their height counts
      const budget = fullscreen.value ? box.vh - 40 - box.ctl : prefs.size === "large" ? box.vh - 100 - box.ctl : big ? box.vh * 0.5 : box.vh * 0.72;
      const W = Math.max(0, box.w - 12), H = Math.max(120, budget - 12), a = aspect.value, g = 6;
      let best = { cols: 1, h: 0 };
      for (let c = 1; c <= n; c++) {
        const r = Math.ceil(n / c);
        const h = Math.min((H - (r - 1) * g) / r, (W - (c - 1) * g) / c / a);
        if (h > best.h + 0.5) best = { cols: c, h };
      }
      return { cols: best.cols, h: Math.max(60, Math.floor(best.h)), w: Math.max(60, Math.floor(best.h * a)) };
    });
    const stageStyle = computed(() => ({ "--ghost": prefs.ghost, "--split": prefs.split, ...(mode.value === "side" ? { gridTemplateColumns: `repeat(${fit.value.cols}, auto)` } : {}) }));
    const videoStyle = computed(() => (box.w ? { width: fit.value.w + "px", height: fit.value.h + "px", maxWidth: "100%", maxHeight: "none" } : {}));
    function toggleFullscreen() {
      if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
      else if (card.value && card.value.requestFullscreen) card.value.requestFullscreen().catch((e) => showToast("Full screen is not possible here: " + e.message));
    }
    const canFullscreen = !!document.fullscreenEnabled;
    const url = (l) => `/api/video/files/${l.video.fileId}`;
    const start = (l) => l.video.startMs / 1000; // video time of the lap's start line crossing

    // Pieces (D-316): a lap plays from one recording; a realistic best lap made for watching plays piece by piece,
    // each from its own lap's recording. segments: from lap time `at` on, recording fileId at video time start + t.
    // A lap with pieces has a second <video>: the hidden one waits at the next piece, so a join is a swap, not a
    // seek (a recording with keyframes seconds apart takes a while to show a new place).
    const segsOf = (l) => l.segments || [{ at: -Infinity, fileId: l.video.fileId, start: start(l) }];
    const segAt = (l, t) => { const s = segsOf(l); let k = 0; while (k + 1 < s.length && s[k + 1].at <= t) k++; return k; };
    const alts = ref([]);        // the second <video> of each shown lap with pieces
    const act = reactive({});    // lap key -> 1 when the second one is on screen
    const holds = new WeakMap(); // <video> -> the piece it is set up for
    const elOf = (i) => { const l = shown.value[i]; return l && l.segments && act[l.key] ? alts.value[i] : els.value[i]; };
    const otherOf = (i) => { const l = shown.value[i]; return l && l.segments ? (act[l.key] ? els.value[i] : alts.value[i]) : null; };
    const swap = (l) => { act[l.key] = !act[l.key]; };
    const shownEls = () => shown.value.map((_, i) => elOf(i));
    // sets a video up for piece k of lap l; returns the video time of lap time t in it
    function setUp(v, l, k, t) {
      const s = segsOf(l)[k], u = `/api/video/files/${s.fileId}`;
      holds.set(v, k);
      if (v.getAttribute("src") !== u) v.setAttribute("src", u);
      return s.start + t;
    }
    // the lap time lap i's video shows
    function lapT(i) {
      const l = shown.value[i], v = elOf(i);
      if (!l || !v) return NaN;
      return v.currentTime - segsOf(l)[holds.get(v) || 0].start;
    }
    // the video that shows lap time t of lap i, set up for it (the waiting one when it already is)
    function videoFor(i, t) {
      const l = shown.value[i];
      if (!l) return [null, NaN];
      if (!l.segments) return [els.value[i], start(l) + t];
      const k = segAt(l, t), o = otherOf(i);
      if (o && holds.get(o) === k && holds.get(elOf(i)) !== k) swap(l);
      const v = elOf(i);
      return v ? [v, setUp(v, l, k, t)] : [null, NaN];
    }
    // playing: the hidden video of lap i waits at the start of the next piece
    function prepare(i) {
      const l = shown.value[i], o = otherOf(i);
      if (!o) return;
      const segs = segsOf(l), k = (holds.get(elOf(i)) || 0) + 1;
      if (k >= segs.length || holds.get(o) === k) return;
      if (!o.paused) o.pause();
      o.currentTime = Math.max(0, setUp(o, l, k, segs[k].at));
    }
    // playing: at a join the waiting video takes over
    function joinStep(i, t) {
      const l = shown.value[i];
      if (!l || !l.segments) return;
      const segs = segsOf(l), v = elOf(i), k = holds.get(v) || 0;
      if (k + 1 >= segs.length || t < segs[k + 1].at) { prepare(i); return; }
      const o = otherOf(i);
      if (!o) return;
      const vt = setUp(o, l, k + 1, t);
      if (Math.abs(o.currentTime - vt) > 0.15) o.currentTime = Math.max(0, vt); // it was not ready in time
      o.playbackRate = v.playbackRate;
      o.play().catch(() => {});
      v.pause();
      swap(l);
      prepare(i);
    }
    // playing: lap i jumps to lap time t
    function jumpTo(i, t) {
      const [v, vt] = videoFor(i, t);
      if (!v || !isFinite(vt)) return null;
      v.currentTime = Math.max(0, vt);
      if (playing.value && v.paused) v.play().catch(() => {});
      const o = otherOf(i);
      if (o && !o.paused) o.pause();
      return v;
    }

    // the lap time each video should show for the cursor (paused) or the leading video's lap time (playing)
    const lapTimeAt = (l, x) => Math.max(-PRE, Math.min(l.lapS + 1, l.timeAt(x)));
    function targets(x, tLead) {
      return shown.value.map((l, i) => {
        if (i === 0 || prefs.sync === "position") return i === 0 && tLead !== undefined ? tLead : lapTimeAt(l, x);
        return tLead !== undefined ? tLead : lapTimeAt(shown.value[0], x);
      });
    }

    // paused: follow the cursor, one seek at a time per video (the newest target wins)
    const pending = new Map();
    function seek(v, t) {
      if (!v || !isFinite(t)) return;
      if (v.seeking) { pending.set(v, t); return; }
      if (Math.abs(v.currentTime - t) > 0.02) v.currentTime = Math.max(0, t);
    }
    const seekLap = (i, t) => { if (isFinite(t)) { const [v, vt] = videoFor(i, t); seek(v, vt); } };
    const onSeeked = (ev) => { const v = ev.target, t = pending.get(v); if (t !== undefined) { pending.delete(v); seek(v, t); } };
    watch(() => props.view.cursor, (x) => {
      if (playing.value || x === null) return;
      targets(x).forEach((t, i) => seekLap(i, t));
    });
    // a click in a graph: a playing video goes on from there (paused, the cursor watch above moves it)
    watch(() => props.view.jump, (j) => {
      followOn = true;
      if (!j || !playing.value) return;
      targets(j.x).forEach((t, i) => { if (isFinite(t)) { const v = jumpTo(i, t); if (v) jumped.set(v, performance.now()); } });
    });
    watch(playing, (p) => { props.view.playing = p; });
    onBeforeUnmount(() => { props.view.playing = false; });
    // playing, zoomed in: the graphs scroll along with the video while its place is in view. Dragged elsewhere by the
    // user, they stay there until a click in a graph or Play brings the video's place back.
    let followOn = true;
    function follow(x) {
      const v = props.view, span = v.to - v.from;
      if (span >= v.total - 1) return;
      const inside = x >= v.from && x <= v.to;
      if (!inside && followOn) {
        const a = Math.max(0, Math.min(v.total - span, x - span * 0.1));
        v.from = a; v.to = a + span;
        return;
      }
      followOn = inside;
    }
    watch(() => props.view.pannedAt, () => { const v = props.view, x = v.cursor; followOn = x !== null && x >= v.from && x <= v.to; });
    // when the laps or the mode change, show the cursor's place again
    watch(() => shown.value.map((l) => l.key + l.video.startMs).join() + mode.value + prefs.sync, async () => {
      await nextTick(); // first: run straight away, the playing state below is not set up yet
      pause();
      const x = props.view.cursor ?? 0;
      targets(x).forEach((t, i) => seekLap(i, t));
    }, { immediate: true }); // also when the video opens: at the cursor (a lap with pieces has no recording until then)

    // playing: the first video leads
    let raf = 0;
    const jumped = new WeakMap(); // video -> when it was last made to jump while playing
    let holding = false;          // a video is still loading: the others wait for it
    // an ended or broken video is not loading: it would hold the others for ever (cloud review 2026-12-08)
    const loadingNow = (v) => !v.ended && !v.error && (v.seeking || v.readyState < 3);
    function frame() {
      const lead = elOf(0), l0 = shown.value[0];
      if (!lead || !l0 || !playing.value) return;
      const vs = shownEls().filter(Boolean);
      const t = lapT(0);
      if (t > l0.lapS + 1 || lead.ended) { pause(); return; }
      // Keep together (D-299): while any video loads (after a jump, or a slow network or decoder), the
      // others pause. A recording with keyframes seconds apart takes a while to show a new place, and
      // jumping again before it got there kept the second lap frozen.
      if (vs.some(loadingNow)) {
        if (!holding) { holding = true; for (const v of vs) if (!loadingNow(v) && !v.paused) v.pause(); }
        raf = requestAnimationFrame(frame);
        return;
      }
      if (holding) { holding = false; for (const v of vs) if (v.paused && !v.ended) v.play().catch(() => {}); }
      const x = l0.refAt(Math.max(0, Math.min(l0.lapS, t)));
      props.view.cursor = x;
      follow(x);
      const tg = targets(x, t);
      const now = performance.now();
      joinStep(0, t);
      for (let i = 1; i < shown.value.length; i++) {
        joinStep(i, lapT(i));
        const v = elOf(i);
        if (!v) continue;
        if (v.paused && !v.ended) v.play().catch(() => {});
        const diff = tg[i] - lapT(i);
        // far off (more than 3 s): one jump, then wait for it; otherwise catch up by playing faster or slower
        if (Math.abs(diff) > 3 * Math.max(1, prefs.rate) && now - (jumped.get(v) || 0) > 4000) {
          const w = jumpTo(i, tg[i]);
          if (w) { jumped.set(w, now); w.playbackRate = prefs.rate; }
        } else v.playbackRate = prefs.rate * Math.min(1.4, Math.max(0.7, 1 + diff * 1.5));
      }
      raf = requestAnimationFrame(frame);
    }
    async function play() {
      if (!shownEls().filter(Boolean).length) return;
      const l0 = shown.value[0];
      const t = lapT(0);
      if (!(t < l0.lapS - 0.05) || t < -PRE - 0.5) { // at the end (or nowhere): from the start
        targets(l0.refAt(0), -PRE).forEach((tt, i) => { const [v, vt] = videoFor(i, tt); if (v && isFinite(vt)) v.currentTime = Math.max(0, vt); });
      }
      shown.value.forEach((_, i) => { const o = otherOf(i); if (o && !o.paused) o.pause(); prepare(i); });
      const vs = shownEls().filter(Boolean);
      vs.forEach((v) => { v.playbackRate = prefs.rate; });
      try { await Promise.all(vs.map((v) => v.play())); } catch (e) { showToast("The video can't be played: " + e.message); return; }
      playing.value = true;
      followOn = true;
      raf = requestAnimationFrame(frame);
    }
    function pause() {
      playing.value = false;
      holding = false;
      cancelAnimationFrame(raf);
      for (const v of [...els.value, ...alts.value]) if (v && !v.paused) v.pause();
    }
    const toggle = () => (playing.value ? pause() : play());
    function step(frames) { // paused: move by whole frames (60 fps assumed)
      pause();
      const lead = elOf(0), l0 = shown.value[0];
      if (!lead || !l0) return;
      const t = lapT(0) + frames / 60;
      props.view.cursor = l0.refAt(Math.max(0, Math.min(l0.lapS, t)));
    }
    function setRate(r) { prefs.rate = r; for (const v of [...els.value, ...alts.value]) if (v) v.playbackRate = r; }
    onBeforeUnmount(() => cancelAnimationFrame(raf));
    function onKey(ev) {
      if (ev.key === " " || ev.key === "k") { ev.preventDefault(); toggle(); }
      else if (ev.key === "ArrowRight" || ev.key === ".") { ev.preventDefault(); step(1); }
      else if (ev.key === "ArrowLeft" || ev.key === ",") { ev.preventDefault(); step(-1); }
    }

    // read-outs on the picture
    const at = computed(() => {
      const x = props.view.cursor ?? 0;
      return shown.value.map((l, i) => {
        const xi = i === 0 || prefs.sync === "position" ? x : (() => {
          const t0 = lapTimeAt(shown.value[0], x);
          return l.refAt(Math.max(0, Math.min(l.lapS, t0)));
        })();
        const t = lapTimeAt(l, xi);
        const sp = l.value("SPEED", xi), th = l.value("THROTTLE", xi), br = l.value("BRAKE", xi);
        const gear = l.value("GEAR", xi);
        const steer = l.value("STEERANGLE", xi) ?? l.value("STEER", xi);
        const gap = i > 0 ? l.timeAt(xi) - shown.value[0].timeAt(xi) : null;
        return { t, sp, th, br, gear, steer, gap };
      });
    });
    const clock = (t) => {
      if (t === null || t === undefined || !isFinite(t)) return "";
      if (t < 0) return "−" + Math.abs(t).toFixed(1);
      const m = Math.floor(t / 60), s = t - m * 60;
      return m ? `${m}:${s.toFixed(2).padStart(5, "0")}` : s.toFixed(2);
    };
    const gearText = (g) => (g === null || g === undefined ? "" : g <= 0 ? (g < 0 ? "R" : "N") : String(Math.round(g)));
    const pct = (v) => Math.max(0, Math.min(100, v || 0)) + "%";
    const steerStyle = (s) => {
      if (s === null || s === undefined) return null;
      const deg = Math.max(-1, Math.min(1, s / 450)) * 90; // shown as a turned bar; a quarter turn at 450°
      return { transform: `rotate(${deg}deg)` };
    };

    const onError = (l, ev) => {
      const code = ev && ev.target && ev.target.error ? ev.target.error.code : 0;
      failed[l.key] = code === 3 || code === 4
        ? "This browser can't play the video. Either the file was removed or moved, or this device can't decode OBS's picture format (often the case on phones and tablets). Settings → Telemetry → Video shows how to record so every device can play it."
        : "The video file can't be played (removed, moved, or a format the browser can't play).";
    };
    const recordingNow = computed(() => props.laps.filter((l) => !l.video.ready).map((l) => l.label));
    // whose sound plays (owner 2026-12-08: "a toggle/mute so I can choose which audio track I hear"): one video at a
    // time, -1 = none; a choice past the laps shown falls back to the first
    const soundOf = computed(() => (prefs.sound === -1 ? -1 : prefs.sound < shown.value.length ? prefs.sound : 0));

    // Auto sync (D-306): the game's lap timer on the picture, marked by the user per game and car (a HUD can be anywhere,
    // a dashboard display differs per car), puts each recording in step
    // with its telemetry. It runs by itself for a recording that was never synced, in a small video nobody sees.
    const sync = reactive({ busy: "", progress: 0, marking: false, rect: null, note: "", ask: null });
    const scanEl = ref(null), scanSrc = ref("");
    // each lap's own game and car (Lap analysis may compare two cars; cloud review 2026-12-08)
    const timers = () => store.settings?.video?.timers || {};
    const ownOf = (l) => (l ? timers()[(l.game || "") + "/" + (l.car || "")] || null : null);
    // this car's area, else the game's: only a timer marked as on the HUD is in the same place for every car.
    // A box on one car's dashboard read on another car's picture gives a confident wrong answer (rig test 2026-12-08, D-312)
    const hudOf = (l) => { const a = l ? timers()[l.game || ""] : null; return a && a.hud ? a : null; };
    const areaOf = (l) => (l ? ownOf(l) || hudOf(l) : null);
    // the marking is done on the first video shown: its lap's car
    const ownArea = computed(() => ownOf(shown.value[0]));
    const area = computed(() => ready.value.some((l) => areaOf(l)));
    const markArea = computed(() => areaOf(shown.value[0])); // the box to show while marking the first video
    const loaded = (el) => new Promise((ok, fail) => {
      if (el.readyState >= 1) return ok();
      el.addEventListener("loadedmetadata", () => ok(), { once: true });
      el.addEventListener("error", () => fail(new Error("the video can't be read")), { once: true });
    });
    async function runSync(again) {
      if (sync.busy || sync.marking) return;
      const files = new Map(); // each recording with its laps shown here
      for (const l of ready.value) {
        if (l.segments) continue; // a realistic best lap: its pieces' recordings are synced as their own laps
        if (!files.has(l.video.fileId)) files.set(l.video.fileId, []);
        files.get(l.video.fileId).push(l);
      }
      const notes = [];
      let changed = false;
      for (const [fileId, ls] of files) {
        const v0 = ls[0].video, names = ls.map((l) => l.label).join(", ");
        if (!again && (v0.sync || v0.delayMs)) continue; // synced before, or set by hand
        const a = areaOf(ls[0]), own = !!ownOf(ls[0]);
        if (!a) continue; // no lap timer marked in this game yet
        sync.busy = names; sync.progress = 0;
        try {
          scanSrc.value = "/api/video/files/" + fileId;
          await nextTick();
          const el = scanEl.value;
          await loaded(el);
          const vw = el.videoWidth, vh = el.videoHeight;
          if (!vw || !vh) throw new Error("the video has no picture");
          if (Math.abs(a.aspect - vw / vh) > 0.02) {
            notes.push(names + ": this recording has another picture shape than the one the lap timer was marked on. Mark it again on this one.");
            continue;
          }
          const box = { x: Math.round(a.x * vw), y: Math.round(a.y * vh), w: Math.max(4, Math.round(a.w * vw)), h: Math.max(4, Math.round(a.h * vh)) };
          // searched around where the lap was before any correction of this recording: Sync again gives the same
          // answer as the first time (a correction moved the search window onto the countdown before a stage start)
          const before = v0.delayMs || 0;
          const res = await syncFile(el, box, ls.map((l) => ({ startS: (l.video.startMs - before) / 1000, lapS: l.lapS })), !!ls[0].stage, (p) => { sync.progress = p; });
          const ms = res && !res.short ? Math.round(res.offset * 1000) : before;
          if (res?.short) {
            notes.push(names + ": this video is too short around the lap to read the lap timer. Set the sync by hand on the lap card if it is off.");
            continue; // nothing was read: nothing to remember
          }
          if (res && Math.abs(ms) <= 5000) {
            await put("/api/video/files/" + fileId + "/delay", { ms, how: "auto" });
            notes.push(names + ": in step with the game's lap timer" + (Math.abs(ms - before) >= 10 ? " (moved " + signed((ms - before) / 1000) + " s)." : "."));
          } else if (own) {
            await put("/api/video/files/" + fileId + "/delay", { ms: before, how: "none" });
            notes.push(names + ": the lap timer was not found clearly enough. Check where it is marked, or set the sync by hand on the lap card.");
          } else {
            // the area of another car: not remembered as failed, so marking this car's timer tries it again
            notes.push(names + ": no lap timer where it was marked on the HUD of another car. Mark the lap timer for this car.");
            continue;
          }
          changed = true;
        } catch (e) {
          notes.push(names + ": auto sync could not read the video (" + e.message + ").");
        }
      }
      sync.busy = ""; scanSrc.value = "";
      if (notes.length) sync.note = notes.join(" ");
      if (changed) store.videoVersion++; // the lap cards and videos take the new place
    }
    watch(() => ready.value.map((l) => l.video.fileId + ":" + l.video.sync + ":" + l.video.delayMs).join() + "|" + JSON.stringify(timers()), () => runSync(false), { immediate: true });
    // marking: drag a box around the timer on the first video
    let dragFrom = null;
    const markAt = (ev) => {
      const r = ev.currentTarget.getBoundingClientRect();
      return { x: Math.min(1, Math.max(0, (ev.clientX - r.left) / r.width)), y: Math.min(1, Math.max(0, (ev.clientY - r.top) / r.height)) };
    };
    function startMark() { pause(); sync.note = ""; sync.rect = null; sync.ask = null; sync.marking = true; }
    function markDown(ev) {
      ev.preventDefault();
      sync.ask = null; // drawing again
      if (ev.currentTarget.setPointerCapture) ev.currentTarget.setPointerCapture(ev.pointerId);
      dragFrom = markAt(ev);
      sync.rect = { x: dragFrom.x, y: dragFrom.y, w: 0, h: 0 };
    }
    function markMove(ev) {
      if (!dragFrom) return;
      const p = markAt(ev);
      sync.rect = { x: Math.min(p.x, dragFrom.x), y: Math.min(p.y, dragFrom.y), w: Math.abs(p.x - dragFrom.x), h: Math.abs(p.y - dragFrom.y) };
    }
    async function markUp() {
      if (!dragFrom) return;
      dragFrom = null;
      const r = sync.rect, el = elOf(0), l = shown.value[0];
      if (!r || r.w < 0.004 || r.h < 0.004 || !el || !el.videoWidth || !l) return; // a click, not a box
      // then: where is it? On the HUD it serves every car of the game, on the dashboard only this car (D-312)
      sync.ask = { x: r.x, y: r.y, w: r.w, h: r.h, aspect: el.videoWidth / el.videoHeight };
    }
    async function saveMark(hud) {
      const marked = sync.ask, l = shown.value[0];
      if (!marked || !l) return;
      const next = JSON.parse(JSON.stringify(store.settings));
      const g = l.game || "", t = { ...(next.video.timers || {}), [g + "/" + (l.car || "")]: marked };
      if (hud) t[g] = { ...marked, hud: true };
      next.video.timers = t;
      try {
        store.settings = await put("/api/settings", next);
        sync.marking = false; sync.ask = null; sync.rect = null;
        runSync(true);
      } catch (e) { showToast(e.message); }
    }
    const markStyle = (r) => (r ? { left: r.x * 100 + "%", top: r.y * 100 + "%", width: r.w * 100 + "%", height: r.h * 100 + "%" } : null);
    return { prefs, els, alts, act, playing, failed, single, ready, shown, mode, url, toggle, step, setRate, onKey, onSeeked, at, clock, gearText, pct, steerStyle, onError, recordingNow, signed, HUD,
      soundOf, sync, scanEl, scanSrc, area, markArea, ownArea, runSync, startMark, markDown, markMove, markUp, saveMark, markStyle,
      card, main, controls, onMeta, stageStyle, videoStyle, fullscreen, toggleFullscreen, canFullscreen };
  },
  template: `
    <section ref="card" class="ta-card lv-card" :class="{ 'lv-large': prefs.size === 'large', 'lv-fs': fullscreen }" aria-label="Video" tabindex="-1" @keydown="onKey">
      <div ref="controls" class="lv-controls">
        <div class="lv-lead"><slot name="lead"><h2 class="ta-card-title">Video</h2></slot></div>
        <div v-if="ready.length > 1" class="lv-group">
          <span class="lv-label">Layout</span>
          <div class="segmented seg-sm lv-seg" role="radiogroup" aria-label="Video layout">
            <button v-for="m in [['side', 'Side by side'], ['ghost', 'Overlay'], ['single', 'One lap']]" :key="m[0]" type="button" role="radio" :aria-checked="mode === m[0]" :class="{ on: mode === m[0] }" @click="prefs.mode = m[0]">{{ m[1] }}</button>
          </div>
          <div v-if="mode === 'single'" class="segmented seg-sm lv-seg" role="radiogroup" aria-label="Lap shown">
            <button v-for="(l, i) in ready" :key="l.key" type="button" role="radio" :aria-checked="single === i" :class="{ on: single === i }" @click="single = i"><i class="lap-dot" :style="{ background: l.color }"></i>{{ l.label }}</button>
          </div>
        </div>
        <div v-if="shown.length > 1" class="lv-group">
          <span class="lv-label">Keep the videos at</span>
          <div class="segmented seg-sm lv-seg" role="radiogroup" aria-label="Keep the videos at">
            <button type="button" role="radio" :aria-checked="prefs.sync === 'position'" :class="{ on: prefs.sync === 'position' }" @click="prefs.sync = 'position'" title="Every video shows the same point of the track">Same position</button>
            <button type="button" role="radio" :aria-checked="prefs.sync === 'time'" :class="{ on: prefs.sync === 'time' }" @click="prefs.sync = 'time'" title="Every video shows the same lap time: the gap grows as you watch">Same lap time</button>
          </div>
        </div>
        <div v-if="shown.length" class="lv-group">
          <span class="lv-label">Sound</span>
          <div class="segmented seg-sm lv-seg" role="radiogroup" aria-label="Whose sound you hear">
            <button v-for="(l, i) in shown" :key="l.key" type="button" role="radio" :aria-checked="soundOf === i" :class="{ on: soundOf === i }" @click="prefs.sound = i" :title="'Hear the sound of ' + l.label"><i class="lv-dot" :style="{ background: l.color }"></i>{{ shown.length > 1 ? l.label : 'On' }}</button>
            <button type="button" role="radio" :aria-checked="soundOf === -1" :class="{ on: soundOf === -1 }" @click="prefs.sound = -1" title="No sound">Off</button>
          </div>
        </div>
        <div v-if="mode === 'ghost'" class="lv-group">
          <span class="lv-label">Overlay</span>
          <input v-if="prefs.blend === 'split'" type="range" class="lv-range" min="0" max="1" step="0.01" v-model.number="prefs.split" aria-label="Where the picture changes from the first lap to the second">
          <input v-else type="range" class="lv-range" min="0.15" max="0.85" step="0.05" v-model.number="prefs.ghost" aria-label="See-through amount of the second lap">
          <div class="segmented seg-sm lv-seg" role="radiogroup" aria-label="Overlay blend">
            <button type="button" role="radio" :aria-checked="prefs.blend !== 'split'" :class="{ on: prefs.blend !== 'split' }" @click="prefs.blend = 'normal'" title="The second lap see-through over the first">See-through</button>
            <button type="button" role="radio" :aria-checked="prefs.blend === 'split'" :class="{ on: prefs.blend === 'split' }" @click="prefs.blend = 'split'" title="The first lap on the left, the second on the right; the slider moves the line">Split</button>
          </div>
        </div>
        <div v-if="shown.length" class="lv-group">
          <span class="lv-label">Auto sync</span>
          <div class="lv-buttons">
            <span v-if="sync.busy" class="lv-sync-busy" role="status">Reading the lap timer… {{ Math.round(sync.progress * 100) }}%</span>
            <template v-else-if="!sync.marking">
              <button type="button" class="btn btn-sm" :class="{ 'btn-primary': !ownArea }" @click="startMark" title="Show SetupMan where the game's lap timer is on the picture (once per car, or once per game for a timer on the HUD)">{{ ownArea ? 'Mark the lap timer again' : 'Mark the lap timer' }}</button>
              <button v-if="area" type="button" class="btn btn-sm" @click="runSync(true)" title="Read the lap timer again for the recordings shown">Sync again</button>
            </template>
            <div v-else-if="sync.ask" class="lv-ask-box" role="group" aria-label="Where is this timer?">
              <span class="lv-ask">Where is this timer?</span>
              <button type="button" class="btn btn-sm btn-primary" @click="saveMark(true)" title="The game's HUD: in the same place for every car of this game">On the HUD (every car)</button>
              <button type="button" class="btn btn-sm" @click="saveMark(false)" title="This car's dashboard or display: used for this car only">On this car's dashboard</button>
              <button type="button" class="btn btn-sm" @click="sync.ask = null; sync.rect = null">Draw again</button>
              <button type="button" class="btn btn-sm" @click="sync.marking = false; sync.ask = null">Cancel</button>
            </div>
            <button v-else type="button" class="btn btn-sm" @click="sync.marking = false">Cancel</button>
          </div>
        </div>
        <div class="lv-group">
          <label class="lv-check"><input type="checkbox" v-model="prefs.overlay"> Telemetry on the picture</label>
          <div v-if="prefs.overlay" class="lv-chips" role="group" aria-label="Shown on the picture">
            <button v-for="h in HUD" :key="h[0]" type="button" class="lv-chip" :class="{ on: prefs.hud[h[0]] }" :aria-pressed="!!prefs.hud[h[0]]" @click="prefs.hud[h[0]] = !prefs.hud[h[0]]">{{ h[1] }}</button>
          </div>
        </div>
        <div v-if="shown.length" class="lv-group">
          <span class="lv-label">Size</span>
          <div class="lv-buttons">
            <div class="segmented seg-sm lv-seg" role="radiogroup" aria-label="Video size">
              <button type="button" role="radio" :aria-checked="prefs.size !== 'large'" :class="{ on: prefs.size !== 'large' }" @click="prefs.size = 'fit'" title="The graphs stay in view below the video">Normal</button>
              <button type="button" role="radio" :aria-checked="prefs.size === 'large'" :class="{ on: prefs.size === 'large' }" @click="prefs.size = 'large'" title="The video uses the whole window height; scroll down for the graphs">Large</button>
            </div>
            <button v-if="canFullscreen" type="button" class="btn btn-sm" @click="toggleFullscreen" :title="fullscreen ? 'Back to the page (Esc)' : 'The videos and their controls on the whole screen (Esc to leave)'">{{ fullscreen ? 'Exit full screen' : 'Full screen' }}</button>
          </div>
        </div>
        <div v-if="shown.length" class="lv-group lv-transport">
          <span class="lv-label">Playback</span>
          <div class="lv-buttons">
            <button type="button" class="btn btn-sm btn-primary lv-play" @click="toggle" :aria-label="playing ? 'Pause' : 'Play'" title="Space plays and pauses. Paused, the video follows the cursor in the graphs.">{{ playing ? 'Pause' : 'Play' }}</button>
            <button type="button" class="btn btn-sm" @click="step(-1)" title="One frame back (←)" aria-label="One frame back">‹</button>
            <button type="button" class="btn btn-sm" @click="step(1)" title="One frame on (→)" aria-label="One frame on">›</button>
          </div>
          <div class="segmented seg-sm lv-seg" role="radiogroup" aria-label="Playback speed">
            <button v-for="r in [0.25, 0.5, 1, 2, 4]" :key="r" type="button" role="radio" :aria-checked="prefs.rate === r" :class="{ on: prefs.rate === r }" @click="setRate(r)">{{ r + '×' }}</button>
          </div>
        </div>
      </div>

      <div ref="main" class="lv-main">
        <p v-if="sync.marking" class="panel-hint lv-sync-hint" role="status">Drag a box around the game's lap timer on the {{ shown.length > 1 ? 'first ' : '' }}video: the running time of the current lap (or stage), as tight around the digits as you can. A timer fixed on the screen (the game's HUD) works best; one on the car's dashboard moves with the camera. Then say where it is: on the HUD it is used for every car of this game, on the dashboard for this car only.</p>
        <p v-else-if="sync.note" class="panel-hint lv-sync-hint" role="status">{{ sync.note }} <button type="button" class="btn-link" @click="sync.note = ''">Hide</button></p>
        <video v-if="scanSrc" ref="scanEl" :src="scanSrc" class="lv-scan" muted playsinline preload="auto" aria-hidden="true" tabindex="-1"></video>
        <p v-if="recordingNow.length && !ready.length" class="panel-hint">{{ recordingNow.join(', ') }}: still being recorded. The video can be watched once the recording stops.</p>
        <div v-if="shown.length" class="lv-stage" :class="'lv-' + mode" :style="stageStyle">
          <figure v-for="(l, i) in shown" :key="l.key" class="lv-frame" :class="{ 'lv-top': mode === 'ghost' && i === 1, 'lv-split': mode === 'ghost' && i === 1 && prefs.blend === 'split' }" :style="{ '--c': l.color }">
            <video :ref="(el) => { els[i] = el; }" :src="l.segments ? null : url(l)" preload="auto" playsinline :muted="soundOf !== i || !!(l.segments && act[l.key])" :class="{ 'lv-off': l.segments && act[l.key] }" :style="videoStyle" @loadedmetadata="onMeta($event, i)" @seeked="onSeeked" @error="onError(l, $event)" @click="toggle"></video>
            <video v-if="l.segments" :ref="(el) => { alts[i] = el; }" class="lv-alt" :class="{ 'lv-off': !act[l.key] }" preload="auto" playsinline :muted="soundOf !== i || !act[l.key]" :style="videoStyle" @seeked="onSeeked" @error="onError(l, $event)" @click="toggle"></video>
            <p v-if="failed[l.key]" class="lv-failed">{{ failed[l.key] }}</p>
            <div v-if="sync.marking && i === 0" class="lv-mark" @pointerdown="markDown" @pointermove="markMove" @pointerup="markUp" @pointercancel="markUp">
              <i v-if="markArea && !sync.rect" class="lv-mark-old" :style="markStyle(markArea)"></i>
              <i v-if="sync.rect" :style="markStyle(sync.rect)"></i>
            </div>
            <figcaption v-if="prefs.overlay && at[i] && !(mode === 'ghost' && i === 1)" class="lv-hud">
              <span class="lv-tag"><i :style="{ background: l.color }"></i>{{ l.label }}</span>
              <span v-if="prefs.hud.clock" class="lv-clock">{{ clock(at[i].t) }}</span>
              <span v-if="prefs.hud.gap && at[i].gap !== null && at[i].gap !== undefined" class="lv-gap" :class="at[i].gap > 0.005 ? 'is-loss' : at[i].gap < -0.005 ? 'is-gain' : ''">{{ signed(at[i].gap) }}</span>
              <span v-if="prefs.hud.speed || prefs.hud.gear || prefs.hud.pedals || prefs.hud.steer" class="lv-gauges">
                <span v-if="prefs.hud.speed" class="lv-speed"><b>{{ at[i].sp !== null ? Math.round(at[i].sp) : '' }}</b><small>km/h</small></span>
                <span v-if="prefs.hud.gear && at[i].gear !== null" class="lv-gear">{{ gearText(at[i].gear) }}</span>
                <span v-if="prefs.hud.pedals" class="lv-pedals" aria-hidden="true"><span class="lv-pedal lv-br"><i :style="{ height: pct(at[i].br) }"></i></span><span class="lv-pedal lv-th"><i :style="{ height: pct(at[i].th) }"></i></span></span>
                <span v-if="prefs.hud.steer && steerStyle(at[i].steer)" class="lv-wheel" aria-hidden="true"><i :style="steerStyle(at[i].steer)"></i></span>
              </span>
            </figcaption>
          </figure>
          <div v-if="mode === 'ghost' && prefs.blend === 'split'" class="lv-split-line" aria-hidden="true"></div>
          <div v-if="prefs.overlay && mode === 'ghost' && shown[1] && at[1]" class="lv-ghost-hud">
            <div class="lv-hud lv-hud-ghost">
              <span class="lv-tag"><i :style="{ background: shown[1].color }"></i>{{ shown[1].label }}</span>
              <span v-if="prefs.hud.gap && at[1].gap !== null && at[1].gap !== undefined" class="lv-gap" :class="at[1].gap > 0.005 ? 'is-loss' : at[1].gap < -0.005 ? 'is-gain' : ''">{{ signed(at[1].gap) }}</span>
            </div>
          </div>
        </div>
      </div>
    </section>`,
};
