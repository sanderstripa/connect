<script lang="ts">
import { ref } from 'vue';

type Release={version:string;prerelease:boolean;published:string};
type Component={id:string;installed:string;build?:string;previous:string;releases:Release[];error:string;source:string};
const items=ref<Record<string,Component>>({}),selected=ref<Record<string,string>>({}),working=ref(''),notice=ref('');
const previews=ref(localStorage.getItem('connect-update-preview')==='true');
const catalogLifetime = 60_000;
const checkedAt: Record<string, number> = {};
</script>
<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue';
import AppUpdateActions from './components/AppUpdateActions.vue';
import { useTransientError } from './composables/useTransientError';
import { Call } from '@wailsio/runtime';
const {error: problem, show: showProblem, dismiss: dismissProblem} = useTransientError();
const props=defineProps<{language:string;running:boolean}>();
const en=computed(()=>props.language==='en');
const text=(ru:string,eng:string)=>en.value?eng:ru;
const ids=['app','xray','geo','sudoku','amneziawg'];
const name=(id:string)=>({app:text('Приложение','Application'),xray:'Xray',geo:'GeoIP / GeoSite',sudoku:'Sudoku',amneziawg:'AmneziaWG'}[id]||id);
const sameVersion=(id:string)=>!!selected.value[id]&&selected.value[id].replace(/^v/,'')===items.value[id]?.installed.replace(/^v/,'');
const call=(method:string,...args:unknown[])=>Call.ByName('main.App.'+method,...args);
const latestMatches = (id: string) => {
  const item = items.value[id];
  const latest = item?.releases?.[0];
  return latest && latest.version.replace(/^v/, '') === item.installed.replace(/^v/, '');
};
async function status(id: string, check: boolean) {
  const item = await call('GetUpdateStatus', id, check, previews.value) as Component;
  items.value[id] = item;
  selected.value[id] = item.releases?.[0]?.version || '';
  if (check && !item.error) checkedAt[id] = Date.now();
  if (item.error) { delete checkedAt[id]; showProblem(name(id)+': '+item.error); }
}
async function perform(key:string,fn:()=>Promise<unknown>){if(working.value)return;working.value=key;dismissProblem();notice.value='';try{await fn()}catch(e){showProblem(e instanceof Error?e.message:String(e))}finally{working.value=''}}
async function checkStatus(id: string) {
  try {
    if (!items.value[id]) await status(id, false);
    await status(id, true);
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    const previous = items.value[id] ?? {id, installed:'', previous:'', source:''};
    items.value[id] = {...previous, releases:[], error:message};
    selected.value[id] = '';
    delete checkedAt[id];
    showProblem(name(id)+': '+message);
  }
}
async function check(id:string){await perform(id,()=>checkStatus(id))}
async function checkAll(force = true) {
  const pending = ids.filter(id => force || Date.now() - (checkedAt[id] ?? 0) >= catalogLifetime);
  if (pending.length) await perform('all', () => Promise.all(pending.map(checkStatus)));
}
function previewChanged() {
  localStorage.setItem('connect-update-preview',String(previews.value));
  for (const id of ids) delete checkedAt[id];
  for (const item of Object.values(items.value)) item.releases = [];
  selected.value = {};
  void checkAll();
}
type AppProgress = {phase:'available'|'downloading'|'installing'|'ready'|'restarting'|'failed';downloaded:number;total:number;error?:string};
const progress = ref<AppProgress>({phase:'available',downloaded:0,total:0});
const appPhase = computed(() => progress.value.phase === 'failed' ? 'available' : progress.value.phase);
const appBusy = computed(() => appPhase.value !== 'available');
const blocked = computed(() => !!working.value || appBusy.value);
let timer: ReturnType<typeof setInterval> | undefined;
let polling = false;
async function pollAppProgress() {
 if (polling) return;
 polling = true;
 try {
  const state = await call('GetApplicationUpdateProgress') as AppProgress;
  if (state?.phase) progress.value = state;
 } catch { /* the action itself reports RPC failures */ }
 finally {polling=false}
}
async function prepareApp(version:string) {
 await perform('app',async()=>{
  progress.value={phase:'downloading',downloaded:0,total:0};
  try {await call('PrepareApplicationUpdate',version);await pollAppProgress();}
  catch(e){progress.value={phase:'failed',downloaded:0,total:0};throw e;}
 });
}
async function restartApp(){
 await perform('app',async()=>{await call('RestartApplicationUpdate');await pollAppProgress()});
}
const previousApp=computed(()=>{const c=items.value.app;if(c?.previous)return c.previous;if(!c?.releases)return '';const current=c.installed.replace(/^v/,'');return c.releases.find(r=>r.version.replace(/^v/,'')!==current&&compareVersion(r.version,c.installed)<0)?.version||''});
function compareVersion(a:string,b:string){const x=a.replace(/^v/,'').split(/[.+-]/).map(Number),y=b.replace(/^v/,'').split(/[.+-]/).map(Number);for(let i=0;i<3;i++){const d=(x[i]||0)-(y[i]||0);if(d)return d}return 0;}
async function install(id:string,version:string){
 if(!version)return;
 if(id==='app'){await prepareApp(version);return;}
 await perform(id,async()=>{await call('UpdateComponent',id,version);delete checkedAt[id];await checkStatus(id);notice.value=text('Установлено. Переподключите VPN, чтобы использовать новую версию.','Installed. Reconnect VPN to use the new version.')});
}
async function rollback(id:string){
 if(id==='app'){await install(id,previousApp.value);return}
 const version=items.value[id]?.previous;if(!version)return;
 await perform(id,async()=>{await call('RollbackComponent',id);delete checkedAt[id];await checkStatus(id);notice.value=text('Предыдущая версия восстановлена. Переподключите VPN.','Previous version restored. Reconnect VPN.')});
}
onMounted(() => {void checkAll(false);void pollAppProgress();timer=setInterval(()=>void pollAppProgress(),250);});
onUnmounted(()=>{if(timer)clearInterval(timer)});
</script>
<template>
 <section class="updates-panel">
 <p v-if="problem" class="notice error" role="alert"><span class="notice-symbol" aria-hidden="true">!</span><span>{{problem}}</span></p>
 <div v-if="working" class="ui-progress" role="progressbar" :aria-label="text('Обработка…','Working…')"></div>
  <div class="updates-intro"><p class="hint">{{text('Установленные версии и доступные выпуски. Ядра общие для приложения и расширения.','Installed versions and available releases. Components are shared by the app and extension.')}}</p>
  <label class="toggle-row">{{text('Предварительные выпуски','Pre-release versions')}}<input type="checkbox" role="switch" v-model="previews" :disabled="blocked" @change="previewChanged"><span class="switch"/></label>
  <button class="text-row" :disabled="blocked" @click="checkAll()">{{working==='all'?text('Проверка…','Checking…'):text('Проверить всё','Check all')}}</button></div>
  <article v-for="id in ids" :key="id" class="update-card" :aria-label="name(id)">
   <div class="update-heading"><h2>{{name(id)}}</h2><button :disabled="blocked" @click="check(id)">{{working===id?text('Подождите…','Please wait…'):text('Проверить','Check')}}</button></div>
   <p class="update-installed">{{text('Установлено','Installed')}} <strong>{{items[id]?.installed || (items[id] ? text('Не определено','Unavailable') : '…')}}</strong></p>
   <p v-if="items[id]?.build" class="update-source">{{items[id].build}}</p>
   <p v-if="items[id]?.source" class="update-source"><a :href="'https://github.com/'+items[id].source" target="_blank" rel="noopener noreferrer">{{text('Источник обновлений','Update source')}}</a></p>
   <p v-if="items[id]?.releases?.[0]" class="update-source">
    {{text('Последняя доступная версия','Latest available version')}} {{items[id].releases[0].version}}
    <span v-if="latestMatches(id)"> · {{text('Уже установлена','Already installed')}}</span>
   </p>
   <label v-if="items[id]?.releases?.length" class="release-label">{{text('Доступные версии','Available versions')}}
    <span class="ui-select-field"><select class="ui-select" v-model="selected[id]" :disabled="blocked" :aria-label="name(id)+' '+text('версия','version')"><option v-for="release in items[id].releases" :key="release.version" :value="release.version">{{release.version}}{{release.prerelease?text(' · предварительная',' · pre-release'):''}}</option></select><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="m6 9 6 6 6-6"/></svg></span>
   </label>
   <AppUpdateActions v-if="id==='app'" :phase="appPhase" :language="language" :downloaded="progress.downloaded" :total="progress.total" :can-update="!blocked&&!!selected[id]&&!running" :can-rollback="!blocked&&!!previousApp&&!running" :installed="sameVersion(id)" :previous="previousApp" @update="install(id,selected[id])" @rollback="rollback(id)" @restart="restartApp"/>
   <div v-else class="update-actions">
    <button class="primary" :disabled="!!working||!selected[id]||sameVersion(id)||(id==='app'&&running)" @click="install(id,selected[id])">{{sameVersion(id)?text('Уже установлено','Already installed'):text('Установить','Install')}}</button>
    <button class="secondary" :disabled="!!working||!(id==='app'?previousApp:items[id]?.previous)||(id==='app'&&running)" @click="rollback(id)">{{text('Откат','Roll back')}}<span v-if="id==='app'?previousApp:items[id]?.previous"> · {{id==='app'?previousApp:items[id].previous}}</span></button>
   </div>
   <p v-if="id==='app'&&running" class="hint">{{text('Для обновления приложения отключите VPN.','Disconnect VPN to update the application.')}}</p>
  </article>
  <p v-if="notice" class="hint" role="status">{{notice}}</p>
 </section>
</template>
<style scoped>
.updates-panel{padding-bottom:12px}.updates-intro{margin-bottom:16px}.updates-intro .toggle-row{font-size:11px;gap:12px}.updates-intro .text-row{font-size:11px}.update-card{border-top:1px solid var(--line);padding:16px 0}.update-heading{display:flex;align-items:center;justify-content:space-between;gap:12px}.update-heading h2{font-size:13px;font-weight:500;margin:0}.update-heading button{font-size:11px;color:var(--muted);padding:4px}.update-installed{font-size:11px;color:var(--muted);margin:8px 0 4px;overflow-wrap:anywhere}.update-installed strong{display:inline;font-weight:500;color:var(--text);margin-left:4px}.update-source a{color:inherit;text-decoration:none}.update-source a:hover{text-decoration:underline}.update-source{font-size:11px;color:var(--muted);margin:0 0 8px;overflow-wrap:anywhere}.release-label{display:block;font-size:12px;color:var(--muted);margin-top:12px}.update-actions{display:flex;flex-wrap:wrap;gap:8px;margin-top:12px}.update-actions .primary{width:auto}.update-card .hint{font-size:11px;line-height:1.6;margin:8px 0}.update-error{overflow-wrap:anywhere}
</style>