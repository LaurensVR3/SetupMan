// Data packs (spec D-201): opening a pack someone sent shows what is in it first. Packs are made on
// pages/PackPage.js (Q-DP5).
import { reactive, ref, watch, computed } from "vue";
import { useRouter } from "vue-router";
import { post, needPin } from "../api.js";
import { showToast } from "../store.js";
import { plural, sentence, dateTime } from "../format.js";
import { kindLabel } from "../telemetry.js";
import { lapTime } from "./LapTimes.js";

export const packState = reactive({ imp: null });

// openPackFile(file): opens a data pack someone sent. Returns false when the file is no data pack
// (a ZIP of setup files), so the page can import it the usual way.
export async function openPackFile(file) {
  let resp;
  try {
    resp = await fetch("/api/datapacks/inspect", { method: "POST", headers: { "X-SetupMan-Upload": "1", "Content-Type": "application/zip" }, body: file });
  } catch {
    showToast("SetupMan isn't running. Start SetupMan.exe again.", 7000);
    return true;
  }
  const data = await resp.json().catch(() => ({}));
  if (resp.status === 415) return false;
  if (resp.status === 401 && data.needPin) { needPin.value = true; return true; }
  if (!resp.ok) { showToast(sentence(data.error || resp.statusText), 8000); return true; }
  packState.imp = { token: data.token, pack: data.pack, stage: false, busy: false, result: null };
  return true;
}

// ExtBadge: the External badge with the sender's initials.
export const ExtBadge = {
  props: { by: String },
  template: `<span v-if="by" class="ext-badge" :title="'From ' + by + '\\'s data pack: shown and comparable, never counted as your own'">External · {{ by }}</span>`,
};

const RESULT = { new: "New", update: "New versions", present: "Already in your library", skip: "Skipped" };

export const PackImportDialog = {
  components: { ExtBadge },
  setup() {
    const dlg = ref(null);
    const router = useRouter();
    watch(() => packState.imp, (v) => {
      if (v && !dlg.value?.open) dlg.value?.showModal();
      if (!v && dlg.value?.open) dlg.value.close();
    });
    const newSetups = computed(() => (packState.imp?.pack.setups || []).filter((s) => s.result === "new" || s.result === "update").length);
    async function run() {
      const imp = packState.imp;
      imp.busy = true;
      try {
        imp.result = await post("/api/datapacks/import", { token: imp.token, stage: imp.stage });
      } catch (e) { showToast(e.message, 8000); } finally { imp.busy = false; }
    }
    function go(to) { packState.imp = null; router.push(to); }
    const close = () => { packState.imp = null; };
    return { dlg, packState, RESULT, newSetups, run, go, close, dateTime, plural, lapTime, kindLabel };
  },
  template: `
    <dialog ref="dlg" class="confirm pack-dialog" @close="close" aria-labelledby="imp-title">
      <template v-if="packState.imp">
        <template v-if="!packState.imp.result">
          <h2 id="imp-title">Data pack from {{ packState.imp.pack.by }} <ExtBadge :by="packState.imp.pack.by" /></h2>
          <p class="panel-hint">Made {{ dateTime(packState.imp.pack.created) }}<template v-if="packState.imp.pack.app"> with SetupMan {{ packState.imp.pack.app }}</template>. Everything is added to SetupMan with the External badge. Their laps can be compared with yours and used as a reference lap, but never count as your own (best laps, averages, Race prep, fuel).</p>
          <p v-if="packState.imp.pack.known" class="notice notice-tight">This data pack has already been imported (Settings → Data packs).</p>
          <section v-if="packState.imp.pack.setups.length" class="pack-section">
            <h3>Setups</h3>
            <table class="pack-table">
              <tr v-for="(s, i) in packState.imp.pack.setups" :key="i">
                <td><b>{{ s.name }}</b><span class="pack-where">{{ s.short }} · {{ s.carName }} · {{ s.trackName }}<template v-if="s.versions > 1"> · {{ plural(s.versions, 'version') }}</template></span></td>
                <td class="pack-res" :class="'res-' + s.result">{{ RESULT[s.result] }}<span v-if="s.reason" class="pack-where">{{ s.reason }}</span></td>
              </tr>
            </table>
          </section>
          <section v-if="packState.imp.pack.sessions.length" class="pack-section">
            <h3>Laps</h3>
            <table class="pack-table">
              <tr v-for="(s, i) in packState.imp.pack.sessions" :key="i">
                <td><b>{{ s.carName }}</b><span class="pack-where">{{ s.trackName }} · {{ kindLabel(s.kind) }} · {{ dateTime(s.started) }}</span></td>
                <td class="pack-res">{{ plural(s.laps, 'lap') }}<template v-if="s.bestMs">, fastest {{ lapTime(s.bestMs) }}</template><span class="pack-where">{{ s.telemetry ? (s.extra ? 'telemetry and extra log' : 'telemetry') : 'lap times only' }}<template v-if="s.videos">, {{ plural(s.videos, 'lap video') }}</template></span></td>
              </tr>
            </table>
          </section>
          <ul v-if="packState.imp.pack.problems.length" class="pack-warn"><li v-for="(p, i) in packState.imp.pack.problems" :key="i">{{ p }}</li></ul>
          <label v-if="packState.imp.pack.canStage && newSetups" class="pack-stage"><input type="checkbox" v-model="packState.imp.stage"> Also put the new setups in the game folder (a folder backup is made first)</label>
          <div class="picker-actions">
            <button type="button" class="btn" @click="close">Cancel</button>
            <button type="button" class="btn btn-primary" :disabled="packState.imp.busy || packState.imp.pack.known" @click="run">{{ packState.imp.busy ? 'Importing…' : 'Import' }}</button>
          </div>
        </template>
        <template v-else>
          <h2 id="imp-title">Data pack imported</h2>
          <p>{{ plural(packState.imp.result.setups, 'new setup') }}<template v-if="packState.imp.result.updated">, {{ plural(packState.imp.result.updated, 'setup') }} with new versions</template><template v-if="packState.imp.result.present">, {{ packState.imp.result.present }} already in your library</template>; {{ plural(packState.imp.result.laps, 'lap') }}.<template v-if="packState.imp.result.staged"> {{ plural(packState.imp.result.staged, 'setup') }} put in the game folder.</template></p>
          <ul class="pack-laps">
            <li v-for="(it, k) in packState.imp.result.items" :key="k"><a v-if="it.setupId" href="#" @click.prevent="go('/setup/' + it.setupId)">{{ it.name }}</a><template v-else>{{ it.name }}</template><span v-if="it.reason" class="pack-where">{{ it.reason }}</span></li>
          </ul>
          <ul v-if="packState.imp.result.messages.length" class="pack-warn"><li v-for="(m, i) in packState.imp.result.messages" :key="i">{{ m }}</li></ul>
          <div class="picker-actions">
            <button v-if="packState.imp.result.track" type="button" class="btn" @click="go('/telemetry/' + packState.imp.result.track.game + '/' + encodeURIComponent(packState.imp.result.track.track))">View laps</button>
            <button type="button" class="btn btn-primary" @click="close">Done</button>
          </div>
        </template>
      </template>
    </dialog>`,
};
