// Which columns the lap tables show (Q-LT1): one choice for every lap table, kept by SetupMan so it
// is the same on every device, behind a small cog. A table passes the columns it has data for; a
// column without data isn't offered there and hides by itself.
import { reactive, ref, onMounted, onBeforeUnmount } from "vue";
import { get, put } from "../api.js";
import { showToast } from "../store.js";

const COLUMNS = [["gap", "Gap"], ["car", "Car"], ["setup", "Setup"], ["session", "Session"], ["fuel", "Fuel used"], ["tank", "Fuel left"], ["road", "Track temperature"], ["air", "Air temperature"],
  ["pressures", "Tyre pressures"], ["tyretemps", "Tyre temperatures"], ["version", "Setup version"], ["flags", "Invalid and pit laps"], ["note", "Notes"], ["reference", "Reference lap"]];
// Hidden until chosen: columns the tables did not have before.
const state = reactive({ hidden: ["tank", "tyretemps"], loaded: false });
let loading = null;
function load() {
  loading = loading || get("/api/lap-columns").then((r) => { if (r.hidden) state.hidden = r.hidden; state.loaded = true; }).catch(() => { loading = null; });
  return loading;
}
export const colOn = (id) => !state.hidden.includes(id);

export const LapColumns = {
  props: { has: { type: Array, required: true } }, // the ids this table has data for
  setup(props) {
    const open = ref(false);
    const root = ref(null);
    load();
    async function toggle(id) {
      const before = state.hidden;
      state.hidden = colOn(id) ? [...before, id] : before.filter((x) => x !== id);
      try { await load(); await put("/api/lap-columns", { hidden: state.hidden }); } catch (e) { state.hidden = before; showToast(e.message); }
    }
    const list = () => COLUMNS.filter(([id]) => props.has.includes(id));
    const outside = (e) => { if (open.value && root.value && !root.value.contains(e.target)) open.value = false; };
    onMounted(() => document.addEventListener("pointerdown", outside));
    onBeforeUnmount(() => document.removeEventListener("pointerdown", outside));
    return { open, root, toggle, list, colOn, state };
  },
  template: `
    <div ref="root" class="lap-cols" @keydown.esc="open = false">
      <button type="button" class="lap-cols-btn" :aria-expanded="open" aria-label="Choose columns" title="Choose columns" @click="open = !open">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 15.5a3.5 3.5 0 1 1 0-7 3.5 3.5 0 0 1 0 7Zm7.4-2.5a7.6 7.6 0 0 0 0-2l2-1.6-2-3.4-2.4 1a7.6 7.6 0 0 0-1.7-1L15 3.5h-4l-.4 2.5a7.6 7.6 0 0 0-1.7 1l-2.4-1-2 3.4L6.6 11a7.6 7.6 0 0 0 0 2l-2 1.6 2 3.4 2.4-1a7.6 7.6 0 0 0 1.7 1l.4 2.5h4l.4-2.5a7.6 7.6 0 0 0 1.7-1l2.4 1 2-3.4-2-1.6Z"/></svg>
      </button>
      <fieldset v-if="open" class="lap-cols-menu">
        <legend>Columns</legend>
        <label v-for="[id, label] in list()" :key="id"><input type="checkbox" :checked="colOn(id)" @change="toggle(id)"> {{ label }}</label>
      </fieldset>
    </div>`,
};
