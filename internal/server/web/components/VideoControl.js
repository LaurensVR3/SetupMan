// Video telemetry (D-287, D-288, D-294) in the top bar: shows whether OBS records and starts or stops the
// recording by hand. Works the same from a phone on the network (the PC records, not the phone).
import { computed, ref, onUnmounted, watch } from "vue";
import { post } from "../api.js";
import { store, showToast } from "../store.js";

export const VideoControl = {
  setup() {
    const v = computed(() => store.video);
    // only while a game runs (D-299: no game, nothing to record), or while OBS records
    const on = computed(() => !!store.settings?.video?.enabled && !!v.value && (!!store.liveGame || !!v.value.recording));
    const busy = ref(false);
    // recording time, counted in the browser (one-second ticks only while recording)
    const now = ref(Date.now());
    let timer = null;
    watch(() => v.value?.recording, (rec) => {
      clearInterval(timer);
      timer = rec ? setInterval(() => (now.value = Date.now()), 1000) : null;
    }, { immediate: true });
    onUnmounted(() => clearInterval(timer));
    const elapsed = computed(() => {
      const since = Date.parse(v.value?.since || "");
      if (!v.value?.recording || !since) return "";
      const s = Math.max(0, Math.floor((now.value - since) / 1000));
      const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60;
      return (h ? h + ":" + String(m).padStart(2, "0") : m) + ":" + String(sec).padStart(2, "0");
    });
    async function toggle() {
      if (busy.value) return;
      const start = !v.value.recording;
      busy.value = true;
      try {
        store.video = await post("/api/video/record", { on: start });
        showToast(start ? "Recording started in OBS." : "Recording stopped. The videos are ready in Lap analysis.");
      } catch (e) { showToast(e.message + " Details stay in Settings → Telemetry → Video.", 10000); }
      finally { busy.value = false; }
    }
    const title = computed(() => {
      const s = v.value;
      if (!s) return "";
      if (!s.connected) return "OBS is not connected" + (s.error ? ": " + s.error : "") + ". Settings → Telemetry → Video.";
      if (s.recording && !s.owned) return "OBS records (started in OBS). Laps are placed in this recording; stop it in OBS.";
      if (s.error && !s.recording) return "Last problem: " + s.error + ". Details in Settings → Telemetry → Video.";
      if (s.recording) return "OBS records" + (s.laps ? ", " + s.laps + (s.laps === 1 ? " lap" : " laps") + " placed" : "") + ". Click to stop the recording.";
      return s.mode === "auto" ? "OBS is ready. Recording starts when you leave the pits; click to start it now." : "OBS is ready. Click to start recording.";
    });
    return { v, on, busy, elapsed, toggle, title };
  },
  template: `
    <template v-if="on">
      <router-link v-if="!v.connected" to="/settings?tab=telemetry&sub=video" class="live video-off" :title="title"><i></i><span class="live-text">OBS offline</span></router-link>
      <button v-else type="button" class="live video-btn" :class="{ 'is-rec': v.recording, 'is-theirs': v.recording && !v.owned, 'is-problem': v.error && !v.recording }" :disabled="busy || (v.recording && !v.owned)" :title="title" :aria-pressed="v.recording" @click="toggle">
        <i></i><span class="live-text">{{ v.recording ? 'REC ' + elapsed : v.error ? 'Record video ⚠' : 'Record video' }}</span>
      </button>
    </template>`,
};
