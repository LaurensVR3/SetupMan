// Video in Lap analysis (D-287; a Track view next to 2D and 3D, D-294): the OBS recording of each lap, kept in step with the graphs.
// Paused, the videos follow the cursor (point at a graph or the map). Playing, the first video leads:
// its lap time moves the cursor, and the other videos keep to the same track position (or the same
// lap time), nudging their speed to stay in step. The overlay is drawn by SetupMan, not burned in.
import { ref, reactive, computed, watch, onMounted, onBeforeUnmount, nextTick } from "vue";
import { showToast } from "../store.js";
import { signed } from "../telemetry.js";

const PREF_KEY = "setupman.video.view";
// what the telemetry on the picture shows (D-295), each switchable
const HUD = [["clock", "Lap time"], ["gap", "Gap"], ["speed", "Speed"], ["gear", "Gear"], ["pedals", "Pedals"], ["steer", "Steering"]];
const readPrefs = () => {
  const hud = Object.fromEntries(HUD.map((h) => [h[0], true]));
  const def = { mode: "side", sync: "position", overlay: true, ghost: 0.5, blend: "normal", rate: 1, size: "fit", hud };
  try {
    const st = JSON.parse(localStorage.getItem(PREF_KEY)) || {};
    return { ...def, ...st, hud: { ...hud, ...(st.hud || {}) } };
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
    const stageStyle = computed(() => ({ "--ghost": prefs.ghost, ...(mode.value === "side" ? { gridTemplateColumns: `repeat(${fit.value.cols}, auto)` } : {}) }));
    const videoStyle = computed(() => (box.w ? { width: fit.value.w + "px", height: fit.value.h + "px", maxWidth: "100%", maxHeight: "none" } : {}));
    function toggleFullscreen() {
      if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
      else if (card.value && card.value.requestFullscreen) card.value.requestFullscreen().catch((e) => showToast("Full screen is not possible here: " + e.message));
    }
    const canFullscreen = !!document.fullscreenEnabled;
    const url = (l) => `/api/video/files/${l.video.fileId}`;
    const start = (l) => l.video.startMs / 1000; // video time of the lap's start line crossing

    // where each video should be for the cursor (paused) or the leading video's lap time (playing)
    const lapTimeAt = (l, x) => Math.max(-PRE, Math.min(l.lapS + 1, l.timeAt(x)));
    function targets(x, tLead) {
      return shown.value.map((l, i) => {
        if (i === 0 || prefs.sync === "position") return start(l) + (i === 0 && tLead !== undefined ? tLead : lapTimeAt(l, x));
        return start(l) + (tLead !== undefined ? tLead : lapTimeAt(shown.value[0], x));
      });
    }

    // paused: follow the cursor, one seek at a time per video (the newest target wins)
    const pending = new Map();
    function seek(v, t) {
      if (!v || !isFinite(t)) return;
      if (v.seeking) { pending.set(v, t); return; }
      if (Math.abs(v.currentTime - t) > 0.02) v.currentTime = Math.max(0, t);
    }
    const onSeeked = (ev) => { const v = ev.target, t = pending.get(v); if (t !== undefined) { pending.delete(v); seek(v, t); } };
    watch(() => props.view.cursor, (x) => {
      if (playing.value || x === null) return;
      targets(x).forEach((t, i) => seek(els.value[i], t));
    });
    // when the laps or the mode change, show the cursor's place again
    watch(() => shown.value.map((l) => l.key + l.video.startMs).join() + mode.value + prefs.sync, async () => {
      pause();
      await nextTick();
      const x = props.view.cursor ?? 0;
      targets(x).forEach((t, i) => seek(els.value[i], t));
    });

    // playing: the first video leads
    let raf = 0;
    const jumped = new WeakMap(); // video -> when it was last made to jump while playing
    let holding = false;          // a video is still loading: the others wait for it
    const loadingNow = (v) => v.seeking || v.readyState < 3;
    function frame() {
      const lead = els.value[0], l0 = shown.value[0];
      if (!lead || !l0 || !playing.value) return;
      const vs = els.value.slice(0, shown.value.length).filter(Boolean);
      // Keep together (D-299): while any video loads (after a jump, or a slow network or decoder), the
      // others pause. A recording with keyframes seconds apart takes a while to show a new place, and
      // jumping again before it got there kept the second lap frozen.
      if (vs.some(loadingNow)) {
        if (!holding) { holding = true; for (const v of vs) if (!loadingNow(v) && !v.paused) v.pause(); }
        raf = requestAnimationFrame(frame);
        return;
      }
      if (holding) { holding = false; for (const v of vs) if (v.paused && !v.ended) v.play().catch(() => {}); }
      const t = lead.currentTime - start(l0);
      if (t > l0.lapS + 1 || lead.ended) { pause(); return; }
      const x = l0.refAt(Math.max(0, Math.min(l0.lapS, t)));
      props.view.cursor = x;
      const tg = targets(x, t);
      const now = performance.now();
      for (let i = 1; i < shown.value.length; i++) {
        const v = els.value[i];
        if (!v) continue;
        if (v.paused && !v.ended) v.play().catch(() => {});
        const diff = tg[i] - v.currentTime;
        // far off (more than 3 s): one jump, then wait for it; otherwise catch up by playing faster or slower
        if (Math.abs(diff) > 3 * Math.max(1, prefs.rate) && now - (jumped.get(v) || 0) > 4000) {
          jumped.set(v, now);
          v.currentTime = tg[i];
          v.playbackRate = prefs.rate;
        } else v.playbackRate = prefs.rate * Math.min(1.4, Math.max(0.7, 1 + diff * 1.5));
      }
      raf = requestAnimationFrame(frame);
    }
    async function play() {
      const vs = els.value.slice(0, shown.value.length).filter(Boolean);
      if (!vs.length) return;
      const l0 = shown.value[0];
      const t = vs[0].currentTime - start(l0);
      if (t >= l0.lapS - 0.05 || t < -PRE - 0.5) { // at the end (or nowhere): from the start
        targets(l0.refAt(0), -PRE).forEach((tt, i) => { if (vs[i]) vs[i].currentTime = Math.max(0, tt); });
      }
      vs.forEach((v) => { v.playbackRate = prefs.rate; });
      try { await Promise.all(vs.map((v) => v.play())); } catch (e) { showToast("The video can't be played: " + e.message); return; }
      playing.value = true;
      raf = requestAnimationFrame(frame);
    }
    function pause() {
      playing.value = false;
      holding = false;
      cancelAnimationFrame(raf);
      for (const v of els.value) if (v && !v.paused) v.pause();
    }
    const toggle = () => (playing.value ? pause() : play());
    function step(frames) { // paused: move by whole frames (60 fps assumed)
      pause();
      const lead = els.value[0], l0 = shown.value[0];
      if (!lead || !l0) return;
      const t = lead.currentTime - start(l0) + frames / 60;
      props.view.cursor = l0.refAt(Math.max(0, Math.min(l0.lapS, t)));
    }
    function setRate(r) { prefs.rate = r; for (const v of els.value) if (v) v.playbackRate = r; }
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
        ? "This browser can't play the video. Either the file was removed or moved, or this device can't decode OBS's picture format (often the case on phones and tablets). Settings → Video telemetry shows how to record so every device can play it."
        : "The video file can't be played (removed, moved, or a format the browser can't play).";
    };
    const recordingNow = computed(() => props.laps.filter((l) => !l.video.ready).map((l) => l.label));
    return { prefs, els, playing, failed, single, ready, shown, mode, url, toggle, step, setRate, onKey, onSeeked, at, clock, gearText, pct, steerStyle, onError, recordingNow, signed, HUD,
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
        <div v-if="mode === 'ghost'" class="lv-group">
          <span class="lv-label">Overlay</span>
          <input type="range" class="lv-range" min="0.15" max="0.85" step="0.05" v-model.number="prefs.ghost" aria-label="See-through amount of the second lap">
          <div class="segmented seg-sm lv-seg" role="radiogroup" aria-label="Overlay blend">
            <button type="button" role="radio" :aria-checked="prefs.blend !== 'difference'" :class="{ on: prefs.blend !== 'difference' }" @click="prefs.blend = 'normal'">See-through</button>
            <button type="button" role="radio" :aria-checked="prefs.blend === 'difference'" :class="{ on: prefs.blend === 'difference' }" @click="prefs.blend = 'difference'" title="Only what differs between the two pictures stays visible">Difference</button>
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
        <p v-if="recordingNow.length && !ready.length" class="panel-hint">{{ recordingNow.join(', ') }}: still being recorded. The video can be watched once the recording stops.</p>
        <div v-if="shown.length" class="lv-stage" :class="'lv-' + mode" :style="stageStyle">
          <figure v-for="(l, i) in shown" :key="l.key" class="lv-frame" :class="{ 'lv-top': mode === 'ghost' && i === 1, 'lv-diff': mode === 'ghost' && i === 1 && prefs.blend === 'difference' }" :style="{ '--c': l.color }">
            <video :ref="(el) => { els[i] = el; }" :src="url(l)" preload="auto" playsinline :muted="i > 0" :style="videoStyle" @loadedmetadata="onMeta($event, i)" @seeked="onSeeked" @error="onError(l, $event)" @click="toggle"></video>
            <p v-if="failed[l.key]" class="lv-failed">{{ failed[l.key] }}</p>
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
