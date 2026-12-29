import { computed, onMounted, onBeforeUnmount, ref } from 'vue';
import type { RuntimeState } from '../types';

// Backend timestamps are Unix milliseconds. The clock is independent from
// backend polling and UI navigation; the session start remains authoritative.
export function useConnectionElapsed(state: () => RuntimeState | undefined) {
  const now = ref(Date.now());
  let timer: ReturnType<typeof setInterval> | undefined;
  onMounted(() => { now.value = Date.now(); timer = setInterval(() => { now.value = Date.now(); }, 1000); });
  onBeforeUnmount(() => { if (timer !== undefined) clearInterval(timer); });
  return computed(() => {
    const s = state();
    if (!s?.running || !s.startedAtUnix) return '—';
    const start = s.startedAtUnix > 1e12 ? s.startedAtUnix : s.startedAtUnix * 1000;
    const seconds = Math.max(0, Math.floor((now.value - start) / 1000));
    return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60].map(n => String(n).padStart(2, '0')).join(':');
  });
}
