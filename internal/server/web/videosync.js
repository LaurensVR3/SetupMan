// Video auto sync (D-296): finds how far a recording's picture is off against its telemetry.
// 1. The game's own lap timer: at every line crossing the timer on the screen jumps back to zero, so
//    a small part of the picture changes a lot at the same moment of every lap. The offset is the same
//    for the whole recording, so the change has to line up at every lap at once; the timer's place on
//    the screen is found by itself (no need to mark it).
// 2. Fallback, the car's motion (like OpenLap's video motion against the data logger): the picture
//    turns sideways when the car turns and dips when it brakes; that is matched with steering × speed
//    and the change of speed from the telemetry.
// Both answer only when one offset is clearly better than every other (OpenLap's margin rule: a
// confidently wrong offset is worse than none). The analysis functions are plain math on grey
// frames, so they also run outside a browser (tests feed them frames decoded by ffmpeg).

export const SYNC_W = 384, SYNC_H = 216; // frames are looked at in this size
export const CELL = 16;                  // the picture in 16 × 16 px squares (24 × 13 of them)
export const SEARCH_S = 1.0;             // the lap timer is looked for this far either side
const MOTION_SEARCH_S = 1.5;
const MIN_MARGIN = 1.25;                 // best offset against the best other one (OpenLap, measured)
const RIVAL_S = 0.15;                    // "another" offset is at least this far away

// rgba (canvas) to grey
export function grey(rgba, w, h) {
  const g = new Uint8Array(w * h);
  for (let i = 0, j = 0; i < g.length; i++, j += 4) g[i] = (rgba[j] * 77 + rgba[j + 1] * 150 + rgba[j + 2] * 29) >> 8;
  return g;
}

// cellChanges: how much each square changed from the previous frame, minus the typical change of the
// whole picture (so moving scenery counts less than one square that suddenly changes).
export function cellChanges(prev, cur, w = SYNC_W, h = SYNC_H) {
  const cx = Math.floor(w / CELL), cy = Math.floor(h / CELL);
  const out = new Float32Array(cx * cy);
  for (let y = 0; y < cy * CELL; y++) {
    const row = y * w, c0 = Math.floor(y / CELL) * cx;
    for (let x = 0; x < cx * CELL; x++) {
      const d = cur[row + x] - prev[row + x];
      out[c0 + Math.floor(x / CELL)] += d < 0 ? -d : d;
    }
  }
  const sorted = Float32Array.from(out).sort();
  const med = sorted[sorted.length >> 1];
  for (let i = 0; i < out.length; i++) out[i] = Math.max(0, out[i] - med) / (CELL * CELL);
  return out;
}

// timerOffset: windows = [{ start, frames: [{ t, c }] }], one per lap: start = the lap's start in the
// video by the current sync (s), t = each frame's video time (s), c = its cellChanges (the first frame
// of a window has none). Returns { offset (s, to add to the lap starts), laps, hits, score, margin } or
// null when the timer is not clearly found.
export function timerOffset(windows) {
  const r = timerScan(windows);
  return r && r.ok ? r : null;
}

// timerScan: as timerOffset, also when not sure (with ok false), to see why.
export function timerScan(windows) {
  const ws = windows.filter((w) => w.frames.length > 2);
  if (ws.length < 2) return null;
  const n = ws[0].frames[1].c.length;
  // each square's usual change, to compare squares that change often with ones that rarely do
  const mean = new Float64Array(n), sq = new Float64Array(n);
  let count = 0;
  for (const w of ws) for (const f of w.frames) if (f.c) { count++; for (let i = 0; i < n; i++) { mean[i] += f.c[i]; sq[i] += f.c[i] * f.c[i]; } }
  const sd = new Float64Array(n);
  for (let i = 0; i < n; i++) { mean[i] /= count; sd[i] = Math.max(0.5, Math.sqrt(Math.max(0, sq[i] / count - mean[i] * mean[i]))); }
  // score per square and offset (1 ms steps): the change of the first frame that could show the reset
  const steps = Math.round(SEARCH_S * 1000) * 2 + 1;
  const sum = new Float32Array(steps * n);
  const z = (f, i) => (f.c[i] - mean[i]) / sd[i];
  for (const w of ws) {
    const fr = w.frames;
    for (let k = 1; k < fr.length; k++) {
      if (!fr[k].c) continue;
      // the reset shows first in frame k when it happened after frame k-1 and up to frame k
      const a = Math.max(0, Math.ceil((fr[k - 1].t - w.start + SEARCH_S) * 1000 + 1e-6));
      const b = Math.min(steps - 1, Math.floor((fr[k].t - w.start + SEARCH_S) * 1000 + 1e-6));
      for (let s = a; s <= b; s++) {
        const o = s * n;
        for (let i = 0; i < n; i++) sum[o + i] += z(fr[k], i);
      }
    }
  }
  // all squares that jump together count: at the reset the minutes, the tens and the seconds change
  // (and often a last-lap box), one second later only the seconds; that tells the two apart
  const score = new Float32Array(steps), cellOf = new Int32Array(steps);
  for (let s = 0; s < steps; s++) {
    let best = -Infinity, bi = 0, tot = 0;
    for (let i = 0; i < n; i++) {
      const v = sum[s * n + i] / ws.length; // the square's average jump over the laps, in standard deviations
      if (v > 1.5) tot += v - 1.5;           // only clear jumps count, not the noise of all the others
      if (v > best) { best = v; bi = i; }
    }
    score[s] = tot; cellOf[s] = bi;
  }
  const res = pickPeak(score, 0.001, -SEARCH_S);
  if (!res) return null;
  // the timer square must jump at (nearly) every lap, not at one lap by a lot
  const cell = cellOf[res.index];
  let hits = 0;
  for (const w of ws) {
    // the first frame that can show the reset (frames may have been skipped while looking)
    const at = w.start + res.offset;
    const k = w.frames.findIndex((f, j) => j > 0 && w.frames[j - 1].t < at && f.t >= at - 1e-6);
    if (k > 0 && w.frames[k].c && z(w.frames[k], cell) >= 2) hits++;
  }
  const ok = res.peak >= 3 && res.margin >= MIN_MARGIN && hits >= Math.max(2, Math.ceil(ws.length * 0.6));
  return { ok, offset: res.offset, laps: ws.length, hits, score: res.peak, margin: res.margin, cell };
}

// pickPeak: the best offset of a score curve (step in s, first value at from s) and how much it beats
// the best other candidate: the highest point outside the peak's own slope (where the curve stops
// falling away from the peak), as OpenLap does. A flat top (all offsets inside one frame) gives its
// middle. drop = how far the curve falls 0.25 s either side, relative to the peak (a broad hump has no
// clear offset).
function pickPeak(score, step, from) {
  let bi = 0;
  for (let s = 1; s < score.length; s++) if (score[s] > score[bi]) bi = s;
  const peak = score[bi];
  if (!(peak > 0)) return null;
  let lo = bi, hi = bi;
  while (lo > 0 && score[lo - 1] >= peak - 1e-6) lo--;
  while (hi < score.length - 1 && score[hi + 1] >= peak - 1e-6) hi++;
  const mid = (lo + hi) / 2;
  let a = lo, b = hi; // the peak's own slopes
  while (a > 0 && score[a - 1] <= score[a]) a--;
  while (b < score.length - 1 && score[b + 1] <= score[b]) b++;
  const away = Math.round(RIVAL_S / step);
  a = Math.min(a, lo - away); b = Math.max(b, hi + away);
  let rival = 0;
  for (let s = 0; s < score.length; s++) if (s < a || s > b) rival = Math.max(rival, score[s]);
  const q = Math.round(0.25 / step);
  const side = Math.max(score[Math.max(0, lo - q)], score[Math.min(score.length - 1, hi + q)]);
  return { index: Math.round(mid), offset: from + mid * step, peak, margin: rival > 0 ? peak / rival : Infinity, drop: 1 - side / peak };
}

// shift: how far the picture moved between two grey frames, sideways (dx) and up/down (dy), in pixels,
// from the column and row brightness profiles of the upper two thirds (the dashboard and HUD at the
// bottom move with the camera and would hide the turning).
export function shift(prev, cur, w = SYNC_W, h = SYNC_H) {
  const rows = Math.floor(h * 2 / 3);
  const colA = new Float32Array(w), colB = new Float32Array(w), rowA = new Float32Array(rows), rowB = new Float32Array(rows);
  for (let y = 0; y < rows; y++) {
    const o = y * w;
    for (let x = 0; x < w; x++) { colA[x] += prev[o + x]; colB[x] += cur[o + x]; rowA[y] += prev[o + x]; rowB[y] += cur[o + x]; }
  }
  return { dx: bestShift(colA, colB, 12), dy: bestShift(rowA, rowB, 8) };
}

function bestShift(a, b, max) {
  const m = (v) => v.reduce((s, x) => s + x, 0) / v.length;
  const ma = m(a), mb = m(b);
  const cost = [];
  for (let s = -max; s <= max; s++) {
    let c = 0, k = 0;
    for (let i = max; i < a.length - max; i++) { const d = (a[i] - ma) - (b[i + s] - mb); c += d < 0 ? -d : d; k++; }
    cost.push(c / k);
  }
  let bi = 0;
  for (let i = 1; i < cost.length; i++) if (cost[i] < cost[bi]) bi = i;
  let off = bi;
  if (bi > 0 && bi < cost.length - 1) { // between pixels
    const y0 = cost[bi - 1], y1 = cost[bi], y2 = cost[bi + 1], den = y0 - 2 * y1 + y2;
    if (den > 1e-9) off = bi + 0.5 * (y0 - y2) / den;
  }
  return off - max;
}

// motionOffset: frames = [{ t, dx, dy }] of one lap (video time, s), start = the lap's start in the video
// by the current sync, tele(lapTime) = { yaw, acc } (steering × speed, change of speed) or null.
// Returns { offset, score, margin } or null.
export function motionOffset(frames, start, tele) {
  const r = motionScan(frames, start, tele);
  return r && r.ok ? r : null;
}

// motionScan: as motionOffset, also when not sure (ok false).
export function motionScan(frames, start, tele) {
  if (frames.length < 60) return null;
  const step = 0.01, steps = Math.round(MOTION_SEARCH_S / step) * 2 + 1;
  const dx = frames.map((f) => f.dx), dy = frames.map((f) => f.dy);
  const score = new Float32Array(steps);
  for (let s = 0; s < steps; s++) {
    const off = -MOTION_SEARCH_S + s * step;
    const yaw = [], acc = [], vx = [], vy = [];
    for (let i = 0; i < frames.length; i++) {
      const v = tele(frames[i].t - start - off);
      if (!v || !isFinite(v.yaw) || !isFinite(v.acc)) continue;
      yaw.push(v.yaw); acc.push(v.acc); vx.push(dx[i]); vy.push(dy[i]);
    }
    if (yaw.length < 60) continue;
    // the sign depends on the game's camera: either direction counts
    score[s] = Math.abs(corr(vx, yaw)) + Math.abs(corr(vy, acc));
  }
  const res = pickPeak(score, step, -MOTION_SEARCH_S);
  if (!res) return null;
  return { ok: res.peak >= 0.35 && res.margin >= MIN_MARGIN && res.drop >= 0.04, offset: res.offset, score: res.peak, margin: res.margin, drop: res.drop };
}

function corr(a, b) {
  const n = a.length;
  let ma = 0, mb = 0;
  for (let i = 0; i < n; i++) { ma += a[i]; mb += b[i]; }
  ma /= n; mb /= n;
  let sab = 0, saa = 0, sbb = 0;
  for (let i = 0; i < n; i++) { const x = a[i] - ma, y = b[i] - mb; sab += x * y; saa += x * x; sbb += y * y; }
  return saa > 0 && sbb > 0 ? sab / Math.sqrt(saa * sbb) : 0;
}

// capture plays parts of a recording in a hidden video and hands each frame (grey, SYNC_W × SYNC_H)
// to onFrame(part, t, grey). parts = [{ from, to }] in s. Browser only.
export async function capture(url, parts, onFrame, { rate = 1, onProgress, signal } = {}) {
  const v = document.createElement("video");
  v.muted = true; v.playsInline = true; v.preload = "auto"; v.src = url;
  v.setAttribute("aria-hidden", "true");
  v.style.cssText = "position:fixed;left:0;top:0;width:16px;height:9px;opacity:.01;pointer-events:none;z-index:-1";
  document.body.append(v);
  const cv = document.createElement("canvas");
  cv.width = SYNC_W; cv.height = SYNC_H;
  const ctx = cv.getContext("2d"); // on the graphics card: it scales the frame down, only the small picture is read back
  const once = (ev) => new Promise((res, rej) => {
    const ok = () => { v.removeEventListener("error", bad); res(); };
    const bad = () => { v.removeEventListener(ev, ok); rej(new Error("the video can't be read")); };
    v.addEventListener(ev, ok, { once: true }); v.addEventListener("error", bad, { once: true });
  });
  try {
    if (!("requestVideoFrameCallback" in v)) throw new Error("this browser can't look at single video frames");
    await once("loadedmetadata");
    const total = parts.reduce((s, p) => s + (p.to - p.from), 0);
    let done = 0, shown = -1;
    for (const p of parts) {
      if (signal?.aborted) throw new Error("stopped");
      v.currentTime = Math.max(0, p.from);
      await once("seeked");
      v.playbackRate = rate;
      await new Promise((res, rej) => {
        const cb = (_now, meta) => {
          if (signal?.aborted) { v.pause(); rej(new Error("stopped")); return; }
          const t = meta.mediaTime;
          ctx.drawImage(v, 0, 0, SYNC_W, SYNC_H);
          onFrame(p, t, grey(ctx.getImageData(0, 0, SYNC_W, SYNC_H).data, SYNC_W, SYNC_H));
          const pr = Math.floor(100 * (done + Math.min(p.to - p.from, Math.max(0, t - p.from))) / total) / 100;
          if (pr !== shown) { shown = pr; onProgress?.(pr); } // whole percents: fewer page updates, fewer skipped frames
          if (t >= p.to || v.ended) { v.pause(); res(); return; }
          v.requestVideoFrameCallback(cb);
        };
        v.requestVideoFrameCallback(cb);
        v.addEventListener("ended", () => res(), { once: true });
        v.play().catch(rej);
      });
      done += p.to - p.from;
    }
  } finally {
    v.pause(); v.removeAttribute("src"); v.load(); v.remove();
  }
}

// autoSync runs the whole check for one recording. laps = every lap in it ({ startMs, lapMs }),
// motion = optional { start (s), lapS, tele } for the motion fallback. Returns { offsetMs, how, detail }
// or null.
export async function autoSync(url, laps, motion, { onProgress, signal } = {}) {
  // up to 8 laps spread over the recording, each looked at 1.2 s either side of its start
  const usable = laps.filter((l) => l.startMs >= 1300);
  const pick = usable.length <= 8 ? usable : Array.from({ length: 8 }, (_, i) => usable[Math.round(i * (usable.length - 1) / 7)]);
  if (pick.length >= 2) {
    const windows = pick.map((l) => ({ start: l.startMs / 1000, from: l.startMs / 1000 - SEARCH_S - 0.2, to: l.startMs / 1000 + SEARCH_S + 0.2, frames: [], prev: null }));
    await capture(url, windows, (w, t, g) => { w.frames.push({ t, c: w.prev ? cellChanges(w.prev, g) : null }); w.prev = g; },
      { onProgress: (p) => onProgress?.(motion ? p * 0.5 : p), signal });
    const r = timerOffset(windows);
    if (r) return { offsetMs: Math.round(r.offset * 1000), how: "timer", detail: r };
  }
  if (!motion) return null;
  const frames = [];
  let prev = null;
  const span = Math.min(motion.lapS, 90);
  let prevT = 0;
  await capture(url, [{ from: motion.start, to: motion.start + span }], (_p, t, g) => {
    if (prev && t > prevT) { const m = shift(prev, g), dt = t - prevT; frames.push({ t, dx: m.dx / dt, dy: m.dy / dt }); } // pixels per second
    prev = g; prevT = t;
  },
    { rate: 2, onProgress: (p) => onProgress?.(pick.length >= 2 ? 0.5 + p * 0.5 : p), signal });
  const r = motionOffset(frames, motion.start, motion.tele);
  return r ? { offsetMs: Math.round(r.offset * 1000), how: "motion", detail: r } : null;
}
