// Fuel over a session (Q-LT2): the litres in the tank at the end of each lap as a line (refuelling
// shows as a jump) and, below it on the same lap axis, the fuel used per lap as bars, with invalid
// and pit laps marked. Two graphs, because the two have different scales. The lap table on the same
// page has the numbers.
import { computed, ref } from "vue";
import { lapTime } from "./LapTimes.js";

// Round steps for an axis from 0 to max: 1, 2, 5, 10 …
function ticks(max, n) {
  const raw = max / n, mag = Math.pow(10, Math.floor(Math.log10(raw)));
  const step = [1, 2, 5, 10].map((m) => m * mag).find((s) => s >= raw);
  const out = [];
  for (let v = 0; v <= max + step * 0.999; v += step) out.push(Number(v.toFixed(6)));
  return out;
}

export const FuelGraph = {
  props: { laps: Array, stints: Array },
  setup(props) {
    const narrow = typeof window !== "undefined" && window.matchMedia && window.matchMedia("(max-width: 640px)").matches;
    const W = narrow ? 340 : 900, L = 46, R = 14, TOP = 22, TANK = 130, GAP = 44, BARS = 96, BOTTOM = 30;
    const at = ref(-1);
    const g = computed(() => {
      const laps = props.laps || [];
      const n = laps.length;
      const used = laps.map((l) => (l.fuelUsed > 0 && l.fuelUsed < 30 ? l.fuelUsed : 0));
      const tankKnown = laps.filter((l) => l.fuelEnd > 0).length >= 2;
      const barsKnown = used.some((v) => v > 0);
      if (!n || (!tankKnown && !barsKnown)) return null;
      const slot = (W - L - R) / n;
      const x = (i) => L + slot * (i + 0.5); // middle of a lap
      const tankH = tankKnown ? TANK : 0;
      const barTop = TOP + (tankKnown ? tankH + GAP : 0);
      const H = (barsKnown ? barTop + BARS : TOP + tankH) + BOTTOM;
      const tT = tankKnown ? ticks(Math.max(...laps.map((l) => Math.max(l.fuelEnd, l.fuelEnd > 0 ? l.fuelEnd + (l.fuelUsed || 0) : 0))), 4) : [0, 1];
      const ty = (v) => TOP + tankH - (v / tT[tT.length - 1]) * tankH;
      const bT = barsKnown ? ticks(Math.max(...used), 3) : [0, 1];
      const by = (v) => barTop + BARS - (v / bT[bT.length - 1]) * BARS;
      // The line: the tank at the end of each lap, broken where it isn't known. A lap that ends with
      // more fuel than it began with was a refuelling stop: drawn as a jump in the middle of the lap.
      let d = "", prev = null;
      const dots = [];
      laps.forEach((l, i) => {
        if (!(l.fuelEnd > 0)) { prev = null; return; }
        const x1 = L + slot * (i + 1), y1 = ty(l.fuelEnd);
        if (prev === null) d += l.fuelUsed > 0 && l.fuelUsed < 30 ? `M${L + slot * i} ${ty(l.fuelEnd + l.fuelUsed)}L${x1} ${y1}` : `M${x1} ${y1}`;
        else if (used[i] && l.fuelEnd + used[i] > prev + 0.5) d += `L${L + slot * i} ${ty(l.fuelEnd + used[i])}L${x1} ${y1}`; // refuelled before the lap
        else if (l.fuelEnd > prev + 0.5) d += `L${x(i)} ${ty(prev)}L${x(i)} ${y1}L${x1} ${y1}`;
        else d += `L${x1} ${y1}`;
        prev = l.fuelEnd;
        dots.push({ i, cx: x1, cy: y1 });
      });
      const bw = Math.max(2, Math.min(24, slot - 2));
      const bars = laps.map((l, i) => ({ i, x: x(i) - bw / 2, y: by(used[i]), w: bw, h: barTop + BARS - by(used[i]),
        cls: l.kind ? "fg-pit" : l.valid ? "fg-ok" : "fg-bad" })).filter((b) => used[b.i] > 0);
      const every = Math.max(1, Math.ceil(n / (narrow ? 8 : 20)));
      return { H, slot, n, tankKnown, barsKnown, d, dots, bars, barTop, bottom: H - BOTTOM,
        tankTicks: tankKnown ? tT.map((v) => ({ v, y: ty(v) })) : [], barTicks: barsKnown ? bT.map((v) => ({ v, y: by(v) })) : [],
        lapTicks: laps.map((l, i) => ({ n: l.n, x: x(i) })).filter((t, i) => i === 0 || (i + 1) % every === 0),
        anyBad: bars.some((b) => b.cls === "fg-bad"), anyPit: bars.some((b) => b.cls === "fg-pit") };
    });
    const lap = computed(() => (at.value >= 0 ? (props.laps || [])[at.value] : null));
    function move(e) {
      const r = e.currentTarget.getBoundingClientRect();
      const i = Math.floor((((e.clientX - r.left) / r.width) * W - L) / g.value.slot);
      at.value = i >= 0 && i < g.value.n ? i : -1;
    }
    function key(e) {
      if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
      e.preventDefault();
      at.value = Math.max(0, Math.min(g.value.n - 1, at.value + (e.key === "ArrowRight" ? 1 : -1)));
    }
    const withFuel = computed(() => (props.stints || []).filter((s) => s.fuelLaps));
    return { W, L, R, g, at, lap, move, key, lapTime, withFuel };
  },
  template: `
    <div v-if="g" class="fuel-graph">
      <svg :viewBox="'0 0 ' + W + ' ' + g.H" role="img" tabindex="0" aria-label="Fuel over the session, lap by lap. The arrow keys move from lap to lap; the Laps table has the numbers."
        @pointermove="move" @pointerdown="move" @pointerleave="at = -1" @keydown="key" @blur="at = -1">
        <rect v-if="at >= 0" :x="L + g.slot * at" y="18" :width="g.slot" :height="g.bottom - 18" class="fg-at" />
        <template v-if="g.tankKnown">
          <text :x="L" y="12" class="fg-title">In the tank at the end of the lap, litres</text>
          <template v-for="t in g.tankTicks" :key="'t' + t.v"><line :x1="L" :x2="W - R" :y1="t.y" :y2="t.y" class="fg-grid" /><text :x="L - 6" :y="t.y + 4" text-anchor="end" class="fg-label">{{ t.v }}</text></template>
          <path :d="g.d" class="fg-line" />
          <circle v-for="p in g.dots" v-show="p.i === at" :key="'d' + p.i" :cx="p.cx" :cy="p.cy" r="4" class="fg-dot" />
        </template>
        <template v-if="g.barsKnown">
          <text :x="L" :y="g.barTop - 10" class="fg-title">Used per lap, litres</text>
          <template v-for="t in g.barTicks" :key="'b' + t.v"><line :x1="L" :x2="W - R" :y1="t.y" :y2="t.y" class="fg-grid" /><text :x="L - 6" :y="t.y + 4" text-anchor="end" class="fg-label">{{ t.v }}</text></template>
          <rect v-for="b in g.bars" :key="b.i" :x="b.x" :y="b.y" :width="b.w" :height="b.h" rx="2" :class="b.cls" />
        </template>
        <text v-for="t in g.lapTicks" :key="'x' + t.n" :x="t.x" :y="g.bottom + 18" text-anchor="middle" class="fg-label">{{ t.n }}</text>
      </svg>
      <p class="fg-read" aria-live="polite">
        <span v-if="lap"><b>Lap {{ lap.n }}</b> {{ lapTime(lap.lapMs) }}<template v-if="lap.fuelUsed > 0">, used {{ lap.fuelUsed.toFixed(2) }} L</template><template v-if="lap.fuelEnd > 0">, {{ lap.fuelEnd.toFixed(1) }} L left</template><template v-if="lap.kind">, pit lap</template><template v-if="!lap.valid">, invalid</template></span>
        <span v-else>Point at a lap to read its fuel.</span>
        <span v-if="g.anyBad || g.anyPit" class="fg-legend"><i class="fg-ok"></i>Lap<template v-if="g.anyPit"> <i class="fg-pit"></i>Pit lap</template><template v-if="g.anyBad"> <i class="fg-bad"></i>Invalid lap</template></span>
      </p>
      <p v-if="withFuel.length" class="panel-hint">Average per lap (pit laps not counted): <template v-for="(s, i) in withFuel" :key="s.n"><template v-if="withFuel.length > 1">stint {{ s.n }} </template><b>{{ s.fuelPerLap.toFixed(2) }} L</b><template v-if="i < withFuel.length - 1">, </template></template>.</p>
    </div>`,
};
