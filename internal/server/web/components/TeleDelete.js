// Delete the telemetry files of a session (issue #5, Q-DEL1): shows every file that goes to the Recycle
// Bin and the laps that can be kept; nothing happens until it is confirmed. Kept laps become small files
// in SetupMan's own folder. Recorded lap times stay.
import { ref, reactive, computed } from "vue";
import { get, post } from "../api.js";
import { showToast } from "../store.js";
import { plural } from "../format.js";
import { bytes, kindLabel } from "../telemetry.js";
import { lapTime } from "./LapTimes.js";

export const TeleDelete = {
  emits: ["done"],
  setup(props, { expose, emit }) {
    const dlg = ref(null);
    const st = reactive({ id: 0, title: "", plan: null, keep: {}, busy: false, error: "" });
    const key = (l) => l.fileId + ":" + l.n;
    async function open(f, title) {
      Object.assign(st, { id: f.id, title, plan: null, keep: {}, busy: false, error: "" });
      dlg.value.showModal();
      try {
        st.plan = await get(`/api/telemetry/files/${f.id}/delete`);
        // the reference lap and laps with a note are kept unless unticked
        if (st.plan.canKeep) for (const l of st.plan.laps) if (l.reference || l.note) st.keep[key(l)] = true;
      } catch (e) { st.error = e.message; }
    }
    expose({ open });
    const kept = computed(() => (st.plan?.laps || []).filter((l) => st.keep[key(l)]));
    const best = computed(() => Math.min(...(st.plan?.laps || []).filter((l) => l.valid).map((l) => l.lapMs)));
    const kinds = computed(() => (st.plan?.sessions || []).map((k) => kindLabel(k).toLowerCase()).join(", "));
    async function run() {
      st.busy = true; st.error = "";
      try {
        const r = await post(`/api/telemetry/files/${st.id}/delete`, { files: st.plan.files.map((f) => f.name), keep: kept.value.map((l) => ({ fileId: l.fileId, n: l.n })) });
        showToast(`${plural(st.plan.files.length, "telemetry file")} moved to the Recycle Bin.` + (r.kept ? ` ${plural(r.kept, "lap")} kept.` : ""), 6000);
        dlg.value.close();
        emit("done");
      } catch (e) { st.error = e.message; } finally { st.busy = false; }
    }
    return { dlg, st, key, open, kept, best, kinds, run, plural, bytes, lapTime, kindLabel };
  },
  template: `
    <dialog ref="dlg" class="confirm dup-dialog">
      <h2>Delete telemetry: {{ st.title }}</h2>
      <p v-if="!st.plan && !st.error" class="panel-hint">Reading the session…</p>
      <template v-if="st.plan">
        <p>{{ plural(st.plan.files.length, 'file') }} ({{ bytes(st.plan.bytes) }}) will move to the Recycle Bin of the PC SetupMan runs on. Lap times and session reports stay in SetupMan; lap analysis of these laps is no longer possible.</p>
        <p v-if="st.plan.sessions.length > 1" class="notice notice-error">These files hold {{ plural(st.plan.sessions.length, 'recorded session') }} ({{ kinds }}). All of them are deleted.</p>
        <details class="fuel-steps"><summary>Files</summary><ul><li v-for="f in st.plan.files" :key="f.name">{{ f.name }} ({{ bytes(f.size) }})</li></ul></details>
        <template v-if="st.plan.canKeep && st.plan.laps.length">
          <div class="tidy-tools"><b>Laps to keep</b><span>{{ kept.length }} of {{ plural(st.plan.laps.length, 'lap') }} selected, about 1 to 2 MB each</span></div>
          <div class="dup-sets">
            <label v-for="l in st.plan.laps" :key="key(l)" class="tidy-row">
              <input type="checkbox" :checked="!!st.keep[key(l)]" @change="st.keep[key(l)] = $event.target.checked">
              <span class="tidy-from">Lap {{ l.lap }}<template v-if="l.kind">, {{ kindLabel(l.kind).toLowerCase() }}</template></span>
              <span class="tidy-to" :class="{ 'is-best': l.lapMs === best }">{{ lapTime(l.lapMs) }}<template v-if="!l.valid"> (invalid)</template><template v-if="l.reference"> ★</template> {{ l.note }}</span>
            </label>
          </div>
        </template>
        <p v-else-if="!st.plan.canKeep" class="panel-hint">Single laps of this game's files cannot be kept.</p>
      </template>
      <p v-if="st.error" class="field-error" role="alert">{{ st.error }}</p>
      <div class="picker-actions">
        <button type="button" class="btn" @click="dlg.close()">Cancel</button>
        <button type="button" class="btn btn-primary" :disabled="st.busy || !st.plan" @click="run">{{ st.busy ? 'Moving…' : 'Move to Recycle Bin' }}</button>
      </div>
    </dialog>`,
};
