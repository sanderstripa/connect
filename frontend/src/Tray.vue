<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref, computed } from 'vue';
import { Events, Window } from '@wailsio/runtime';
import { ChevronRight, ArrowLeft, ShieldCheck, Settings2, LogOut, AppWindow } from 'lucide-vue-next';
import { backendApi as api } from './api';
import { useTransientError } from './composables/useTransientError';
import type { AppConfig, RuntimeState } from './types';
const config = ref<AppConfig>(), state = ref<RuntimeState>();
const profiles = ref(false), busy = ref(false);
const active = computed(()=>config.value?.nodes.find(n=>n.id===config.value?.activeNodeId));
const elapsed = computed(()=>{if(!state.value?.running||!state.value.startedAtUnix)return '—';const s=Math.max(0,Math.floor(Date.now()/1000)-state.value.startedAtUnix);return [Math.floor(s/3600),Math.floor(s/60)%60,s%60].map(n=>String(n).padStart(2,'0')).join(':')});
const t=(ru:string,en:string)=>config.value?.ui.language==='en'?en:ru;
const healthy = computed(() => !!state.value?.running && !!state.value?.coreRunning && (!config.value?.tun?.enabled || !!state.value?.tunRunning) && !state.value?.routeSetupError);
const { error, show: showError, dismiss: dismissError, track: trackError } = useTransientError();
const panel = ref<HTMLElement>();
let observer: ResizeObserver;
let lastHeight = 0;
let timer: ReturnType<typeof setInterval>;
let polling = false;
const media = matchMedia('(prefers-color-scheme: dark)');
function theme() {
  document.documentElement.dataset.theme = config.value?.ui.theme === 'dark' ||
    (config.value?.ui.theme !== 'light' && media.matches) ? 'dark' : 'light';
}
async function refresh() {
  if (polling) return;
  polling = true;
  try { [config.value, state.value] = await Promise.all([api.getConfig(), api.getState()]); theme(); trackError('poll', ''); }
  catch (e) { trackError('poll', String(e)); }
  finally { polling = false; }
}
async function action(fn: () => Promise<unknown>) {
  busy.value = true; dismissError();
  try { await fn(); await refresh(); }
  catch(e) {
    if (String(e).includes('CONNECT_BROWSER_VPN_ACTIVE')) open('browser-handoff');
    else showError(String(e));
  }
  finally { busy.value = false; }
}
function open(page: string) { Events.Emit('tray:open', page); }
function toggleConnection() { return action(() => state.value?.running ? api.stopProxy() : api.startProxy({withTun: true})); }
function selectProfile(id: string) { return action(() => api.switchNode(id)); }
onMounted(() => {
  observer = new ResizeObserver(() => {
    const height = Math.ceil(panel.value?.getBoundingClientRect().height || 300);
    if (height !== lastHeight) { lastHeight = height; void Window.SetSize(290, height).catch(() => {}); }
  });
  if (panel.value) observer.observe(panel.value);
  void refresh(); timer = setInterval(refresh, 800); media.addEventListener('change', theme);
});
onBeforeUnmount(() => { observer?.disconnect(); clearInterval(timer); media.removeEventListener('change', theme); });
</script>

<template>
  <div ref="panel" class="tray-panel">
    <div class="tray-brand"><span class="wordmark">CONNECT<span class="wordmark-dot">.</span></span><button class="tray-switch" role="switch" :aria-checked="!!state?.running" :aria-label="state?.running?t('Отключить','Disconnect'):t('Подключить','Connect')" :disabled="busy || (!active && !state?.running)" @click="toggleConnection"><span/></button></div>
    <div class="tray-status"><span><i class="status-dot" :class="{online:healthy}"/> {{ healthy?t('Соединение активно','Connected'):state?.running?t('Проверка соединения','Checking connection'):t('Вы отключены','Disconnected') }}</span><span>{{elapsed}}</span></div>
    <template v-if="!profiles">
      <button class="tray-profile" :aria-label="t('Выбор профиля','Choose profile')" @click="profiles = true"><ShieldCheck :size="17"/><span><strong>{{active?.name || t('Выбрать профиль','Select profile')}}</strong><small>{{active?.serverAddress || '—'}}</small></span><ChevronRight :size="14"/></button>
      <hr>
      <button class="tray-action" @click="open('home')"><AppWindow :size="16"/>{{t('Открыть приложение','Open application')}}</button>
      <button class="tray-action" @click="open('settings')"><Settings2 :size="16"/>{{t('Настройки','Settings')}}</button>
      <hr>
      <button class="tray-action" @click="Events.Emit('tray:quit')"><LogOut :size="16"/>{{t('Выход','Quit')}}</button>
    </template>
    <template v-else>
      <button class="tray-action" @click="profiles = false"><ArrowLeft :size="14"/> {{t('Профили','Profiles')}}</button>
      <hr>
      <div class="tray-profiles">
        <button v-for="node in config?.nodes" :key="node.id" :disabled="busy" @click="selectProfile(node.id)"><span>{{ node.name || node.serverAddress }}</span><span v-if="node.id === config?.activeNodeId">✓</span></button>
        <button v-if="!config?.nodes.length" @click="open('servers')">{{t('Добавить подключение','Add connection')}}</button>
      </div>
    </template>
    <p v-if="error" role="alert" class="tray-error">{{error}}</p>
  </div>
</template>

<style scoped>
.tray-panel { padding:14px 16px; background:var(--bg); border:1px solid var(--line); border-radius:10px; overflow:auto; font-size:11px; }
.tray-brand,.tray-status { display:flex; align-items:center; justify-content:space-between; gap:5px; }
.tray-brand { margin:2px 0 14px; }
.tray-status { color:var(--muted); font-size:10px; margin-bottom:16px; }
.tray-switch { display:flex; align-items:center; width:40px; height:23px; border-radius:20px; padding:3px; border:1px solid var(--line); background:var(--hover); }
.tray-switch span { width:16px; height:16px; border-radius:50%; background:var(--muted); }
.tray-switch[aria-checked="true"] { background:var(--text); justify-content:flex-end; }
.tray-switch[aria-checked="true"] span { background:var(--bg); }
.tray-profile { width:100%; display:flex; align-items:center; gap:9px; text-align:left; border:1px solid var(--line); border-radius:7px; padding:12px; }
.tray-profile > span { flex:1; min-width:0; display:grid; gap:5px; }
.tray-profile strong,.tray-profile small { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
.tray-profile small { color:var(--muted); font-size:9px; }
.tray-action,.tray-profiles button { display:flex; align-items:center; width:100%; text-align:left; gap:8px; padding:10px 4px; border-radius:5px; min-height:36px; }
.tray-profiles button { justify-content:space-between; }
button:hover { background:var(--hover); }
hr { border:0; border-top:1px solid var(--line); margin:9px 0; }
.tray-profiles { max-height:150px; overflow-y:auto; }
.tray-profiles span:first-child { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
.tray-error { color:var(--red); font-size:10px; overflow-wrap:anywhere; }
</style>
