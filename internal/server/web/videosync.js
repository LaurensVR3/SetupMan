// Video auto sync (D-306): finds how far a recording is off against its telemetry from the game's own lap timer on
// the picture. The user marks the timer (per game and car). At the true start and end of a lap the timer shows it:
// it jumps back to zero (a circuit lap: a sudden big change of the timer area), or the clock starts (a rally stage:
// the area stands still on the start line and changes from then on). The finish of a stage is not used: rally
// timers are on the dashboard, and under braking the cockpit camera moves them out of the marked area.
// SetupMan's placement is within a few seconds, so the frames a few seconds either side of each lap's start and end
// are read, in a small video nobody sees, and the offset that puts the start and the end of every lap on such a
// moment wins. It answers only when that offset is clearly better than any other.
// Checked on the owner's recordings (2026-12-08): ACC within one frame of reading the timer by eye, AC Rally within
// one frame of the timer's first change.

export const WINDOW_S = 4;     // looked for this far either side of where SetupMan placed the lap's start and end
const RATE = 2;                // the frames are read while the hidden video plays this fast
const SLOW = 1;                // … read again this fast when the browser dropped too many frames
const MAX_DROPPED = 0.15;      // more than this share of frames missing: read the window again more slowly
const MAX_SIDE = 320;          // a larger timer area is read scaled down to this
const RIVAL_S = 0.15;          // another answer is at least this far from the best one
const MIN_LEAD = 0.35;         // the best answer beats every other by this much (each window counts at most 1)

// readWindow plays video (hidden, muted) from `from` to `to` (s) and returns each frame's time and how much the
// timer area (box in video pixels) changed from the frame before (mean grey difference, 0 … 255).
export function readWindow(video, box, from, to, rate = RATE) {
  const scale = Math.min(1, MAX_SIDE / Math.max(box.w, box.h));
  const w = Math.max(8, Math.round(box.w * scale)), h = Math.max(4, Math.round(box.h * scale));
  const cv = document.createElement("canvas");
  cv.width = w; cv.height = h;
  const g = cv.getContext("2d", { willReadFrequently: true });
  const n = w * h, frames = [];
  let prev = null;
  return new Promise((resolve, reject) => {
    let done = false;
    const finish = (err) => {
      if (done) return;
      done = true;
      video.pause();
      clearTimeout(timer);
      if (err) reject(err); else resolve(frames);
    };
    // a stuck video (slow disk, decoder) must not keep the page busy
    const timer = setTimeout(() => finish(frames.length > 10 ? null : new Error("the video did not play")), ((to - from) / rate + 8) * 1000);
    const step = (_now, md) => {
      if (done) return;
      g.drawImage(video, box.x, box.y, box.w, box.h, 0, 0, w, h);
      const px = g.getImageData(0, 0, w, h).data;
      const grey = new Uint8Array(n);
      for (let i = 0, j = 0; i < n; i++, j += 4) grey[i] = (px[j] * 77 + px[j + 1] * 150 + px[j + 2] * 29) >> 8;
      let d = null;
      if (prev) {
        d = 0;
        for (let i = 0; i < n; i++) d += Math.abs(grey[i] - prev[i]);
        d /= n;
      }
      frames.push({ t: md.mediaTime, d });
      prev = grey;
      if (md.mediaTime >= to || video.ended) finish(); else video.requestVideoFrameCallback(step);
    };
    const go = () => {
      video.playbackRate = rate;
      video.requestVideoFrameCallback(step);
      video.play().catch(finish);
    };
    video.addEventListener("seeked", go, { once: true });
    video.currentTime = Math.max(0, from);
  });
}

const median = (a) => { const s = Float64Array.from(a).sort(); return s.length ? s[s.length >> 1] : 0; };
const quantile = (a, q) => { const s = Float64Array.from(a).sort(); return s.length ? s[Math.min(s.length - 1, Math.floor(q * s.length))] : 0; };

// moments scores every frame of a window as the moment the timer showed a lap's start or end: mode "reset" = the
// timer jumps back to zero (circuits), "go" = a clock standing still starts (rally stages). [{ t0, t1, s }], the
// moment lying between frame times t0 and t1, s from 0 to 1 (1 = the clearest in the window).
export function moments(frames, mode) {
  const fr = frames.filter((f) => f.d !== null);
  if (fr.length < 12) return [];
  const ds = fr.map((f) => f.d);
  const top = quantile(ds, 0.9) || 1;
  const raw = new Float64Array(fr.length);
  if (mode === "go") {
    // still for a third of a second before (only picture noise), changing from this frame on
    for (let k = 10; k < fr.length - 4; k++) {
      const pre = ds.slice(k - 10, k), before = median(pre), after = median(ds.slice(k, k + 5));
      if (quantile(pre, 0.8) < 0.15 * top && before < 0.08 * top) raw[k] = Math.max(0, (after - before) / top);
    }
  } else {
    // a timer that runs all the time: the jump back to zero changes more of it than any frame around
    const med = median(ds), mad = median(ds.map((d) => Math.abs(d - med))) || 1;
    for (let k = 0; k < fr.length; k++) raw[k] = Math.max(0, (ds[k] - med) / mad);
  }
  const best = Math.max(...raw);
  if (!(best > 0)) return [];
  const all = frames;
  const out = [];
  for (let k = 0; k < fr.length; k++) {
    const i = all.indexOf(fr[k]);
    if (i < 1) continue;
    out.push({ t0: all[i - 1].t, t1: fr[k].t, s: raw[k] / best });
  }
  return out;
}

// offset combines the windows: [{ at, ms }] with at = where SetupMan placed the moment (video s) and ms = its
// moments. Returns { offset (s, to add to the lap starts), score, lead, windows } or null when not clearly found.
export function offset(windows) {
  const ws = windows.filter((w) => w.ms.length);
  if (!ws.length) return null;
  const step = 0.005, n = Math.round((2 * WINDOW_S) / step) + 1;
  const total = new Float64Array(n);
  for (const w of ws) {
    for (const m of w.ms) {
      // the moment showed first in the frame at t1: it happened after t0 and up to t1
      const a = Math.max(0, Math.ceil((m.t0 - w.at + WINDOW_S) / step)), b = Math.min(n - 1, Math.floor((m.t1 - w.at + WINDOW_S) / step));
      for (let i = a; i <= b; i++) total[i] += m.s;
    }
  }
  let bi = 0;
  for (let i = 1; i < n; i++) if (total[i] > total[bi]) bi = i;
  // the middle of the best stretch (the frames leave a range of equally good offsets)
  let lo = bi, hi = bi;
  while (lo > 0 && total[lo - 1] === total[bi]) lo--;
  while (hi < n - 1 && total[hi + 1] === total[bi]) hi++;
  const best = (lo + hi) / 2;
  let rival = 0;
  for (let i = 0; i < n; i++) if (Math.abs(i - best) * step > RIVAL_S) rival = Math.max(rival, total[i]);
  const score = total[bi], lead = score - rival;
  const ok = score >= 0.75 * ws.length && lead >= MIN_LEAD;
  return ok ? { offset: best * step - WINDOW_S, score, lead, windows: ws.length } : null;
}

// syncFile finds the offset of one recording: laps = [{ startS, lapS }] (where SetupMan places them now, video s),
// box = the timer area in video pixels, stage = rally stages (only their start is used). onProgress(0 … 1) while it
// reads. Returns offset() or null.
export async function syncFile(video, box, laps, stage, onProgress) {
  const plan = [];
  for (const l of laps.slice(0, 2)) {
    plan.push({ at: l.startS, mode: stage ? "go" : "reset" });
    if (!stage) plan.push({ at: l.startS + l.lapS, mode: "reset" });
  }
  const dur = video.duration || Infinity;
  const todo = plan.filter((p) => p.at - WINDOW_S > 0 && p.at + WINDOW_S < dur);
  // a short clip (a kept lap, a data pack video) leaves no room around the lap's start and end: nothing to read
  if (!todo.length) return { short: true };
  const windows = [];
  for (let i = 0; i < todo.length; i++) {
    const p = todo[i], from = p.at - WINDOW_S - 0.2, to = p.at + WINDOW_S + 0.2;
    let frames = await readWindow(video, box, from, to);
    // a busy browser skips frames while the video plays fast: the moment then hides between two frames read
    if (dropped(frames) > MAX_DROPPED) frames = await readWindow(video, box, from, to, SLOW);
    windows.push({ at: p.at, ms: moments(frames, p.mode) });
    if (onProgress) onProgress((i + 1) / todo.length);
  }
  return offset(windows);
}

// dropped: the share of frames the reading skipped (gaps longer than one and a half frames)
export function dropped(frames) {
  const gaps = [];
  for (let i = 1; i < frames.length; i++) gaps.push(frames[i].t - frames[i - 1].t);
  if (gaps.length < 10) return 1;
  const frame = quantile(gaps.filter((g) => g > 0), 0.2) || 1 / 60;
  return gaps.filter((g) => g > 1.6 * frame).length / gaps.length;
}
