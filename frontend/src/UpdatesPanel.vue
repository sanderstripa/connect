<script lang="ts">
import { ref } from 'vue';
type Release={version:string;prerelease:boolean;published?:string};
type Component={id:string;installed:string;build?:string;previous:string;releases:Release[];error:string;source:string};
const items=ref<Record<string,Component>>({}), selected=ref<Record<string,string>>({}), working=ref(''), operation=ref<'install'|'rollback'|''>('');
const previews=ref(localStorage.getItem('connect-update-preview')==='true');
const catalogLifetime=60_000;
const checkedAt:Record<string,number>={};
const lastFullCheck=ref(0);
</script>
<script setup lang="ts">
import { computed,onMounted,onUnmounted } from 'vue';
import { ArrowLeft,ChevronDown,RefreshCw,Check,ArrowDownToLine,AlertCircle } from 'lucide-vue-next';
import { useTransientError } from './composables/useTransientError';
import { compareVersion,sameVersion,displayVersion } from './updateVersions';
import { Call,Browser } from '@wailsio/runtime';
const {error:problem,show:showProblem,dismiss:dismissProblem,track}=useTransientError();
const props=defineProps<{language:string;running:boolean;expanded?:boolean}>();
const emit=defineEmits<{back:[]}>();
const text=(ru:string,en:string)=>props.language==='en'?en:ru;
const ids=['app','xray','geo','tsudoku'];
const name=(id:string)=>({app:'Connect VPN',xray:'Xray',geo:'GeoIP / GeoSite',tsudoku:'TSudoku'}[id]||id);
const call=(method:string,...args:unknown[])=>Call.ByName('main.App.'+method,...args);
const notice=ref('');
const openedVersion=ref('');
function closeVersion(){openedVersion.value=''}
function changeVersion(id:string,version:string){selected.value[id]=version;closeVersion()}
function outsideVersion(event:PointerEvent){if(!(event.target as HTMLElement)?.closest('.version-field'))closeVersion()}
function versionKey(event:KeyboardEvent,id:string){
  if(event.key==='Escape'||event.key==='Tab'){closeVersion();return}
  if(event.key!=='ArrowDown'&&event.key!=='ArrowUp')return;
  event.preventDefault();
  if(openedVersion.value!==id){openedVersion.value=id;return}
  const list=options(id);
  const index=list.findIndex(r=>r.version===selected.value[id]);
  const next=list[Math.max(0,Math.min(list.length-1,index+(event.key==='ArrowDown'?1:-1)))];
  if(next)selected.value[id]=next.version;
}

const installed=(id:string)=>items.value[id]?.installed||'';
const bundledXray=(id:string)=>id==='xray'&&items.value[id]?.build==='Connect';
const bundledXrayHint=()=>text('Для сохранения маршрутизации и активных соединений Xray обновляется вместе с Connect VPN.','Xray is updated with Connect VPN to preserve routing and active connections.');
const atInstalled=(id:string)=>sameVersion(selected.value[id]||'',installed(id));
function options(id:string):Release[] {
  const item=items.value[id]; if(!item)return [];
  const all=[...(item.releases||[]).filter(r=>(previews.value||!r.prerelease)&&(id!=='geo'||!item.installed||compareVersion(id,r.version,item.installed)===1||sameVersion(r.version,item.installed))).map(r=>({...r}))];
  for(const version of [item.installed,id==='geo'?'':item.previous]) {
    if(version && !all.some(r=>sameVersion(r.version,version))) all.push({version,prerelease:false});
  }
  // Prefer the actual installed spelling so the select value always matches.
  const current=all.find(r=>sameVersion(r.version,item.installed));
  if(current && item.installed) current.version=item.installed;
  return all.sort((a,b)=>compareVersion(id,b.version,a.version) ?? ((b.published||'').localeCompare(a.published||'')));
}
const direction=(id:string)=>compareVersion(id,selected.value[id]||'',installed(id));
const target=(id:string)=>selected.value[id]||'';
const versionLabel=(id:string)=>displayVersion(selected.value[id]||installed(id),id)|| (items.value[id]?text('Не определено','Unavailable'):'…');
function resetSelection(id:string){
  const current=installed(id);
  const latest=options(id).find(r=>!current||compareVersion(id,r.version,current)===1);
  selected.value[id]=latest?.version||current;
}
async function status(id:string,check:boolean){
  const item=await call('GetUpdateStatus',id,check,previews.value) as Component;
  items.value[id]=item;
  resetSelection(id);
  if(check&&!item.error)checkedAt[id]=Date.now();
  if(item.error){delete checkedAt[id];showProblem(name(id)+': '+item.error)}
}
async function perform(key:string,fn:()=>Promise<unknown>){
  if(working.value)return;
  working.value=key;dismissProblem();notice.value='';
  try{await fn()}catch(e){showProblem(e instanceof Error?e.message:String(e))}
  finally{working.value='';operation.value=''}
}
async function checkStatus(id:string){
  try{if(!items.value[id])await status(id,false);await status(id,true)}
  catch(e){
    const message=e instanceof Error?e.message:String(e);
    const old=items.value[id]||{id,installed:'',previous:'',source:''};
    items.value[id]={...old,releases:[],error:message};resetSelection(id);delete checkedAt[id];showProblem(name(id)+': '+message)
  }
}
async function checkAll(force=true){
  if(blocked.value)return;
  const pending=ids.filter(id=>force||Date.now()-(checkedAt[id]||0)>=catalogLifetime);
  if(pending.length)await perform('all',async()=>{
    await Promise.all(pending.map(checkStatus));
    if(ids.every(id=>checkedAt[id] && !items.value[id]?.error))lastFullCheck.value=Date.now();
  });
}
function previewChanged(){
  localStorage.setItem('connect-update-preview',String(previews.value));
  for(const id of ids){delete checkedAt[id];if(items.value[id])items.value[id].releases=[];resetSelection(id)}
  void checkAll()
}
type AppProgress={phase:'available'|'downloading'|'installing'|'ready'|'restarting'|'failed';downloaded:number;total:number;error?:string};
const progress=ref<AppProgress>({phase:'available',downloaded:0,total:0});
const appPhase=computed(()=>progress.value.phase==='failed'?'available':progress.value.phase);
const blocked=computed(()=>!!working.value||appPhase.value!=='available');
const summaryState=computed(()=>{
  if(working.value==='all')return 'checking';
  if(ids.some(id=>items.value[id]?.error))return 'error';
  if(!lastFullCheck.value||ids.some(id=>!items.value[id]))return 'unchecked';
  if(ids.some(id=>options(id).some(r=>compareVersion(id,r.version,installed(id))===1)))return 'available';
  if(ids.some(id=>!installed(id)||!items.value[id].releases?.length||items.value[id].releases.some(r=>compareVersion(id,r.version,installed(id))===undefined)))return 'unchecked';
  return 'latest';
});
const summaryTitle=computed(()=>({
  checking:text('Проверяем обновления…','Checking for updates…'),
  error:text('Не удалось проверить всё','Could not check all updates'),
  unchecked:text('Проверка обновлений','Check for updates'),
  available:text('Доступны обновления','Updates available'),
  latest:text('У вас последняя версия','You’re up to date')
}[summaryState.value]));
const checkTime=computed(()=>{
  if(!lastFullCheck.value)return text('ещё не проверено','not checked yet');
  const date=new Date(lastFullCheck.value), now=new Date();
  const locale=props.language==='en'?'en-GB':'ru-RU';
  const time=date.toLocaleTimeString(locale,{hour:'2-digit',minute:'2-digit'});
  const day=date.toDateString()===now.toDateString()?text('сегодня','today'):date.toLocaleDateString(locale,{day:'2-digit',month:'2-digit',year:'numeric'});
  return text('проверено','checked')+' '+day+' '+text('в','at')+' '+time;
});
function showReleaseNotes(){
  const version=installed('app');
  const tag=version.startsWith('v')?version:'v'+version;
  const url=version&&/^v\d[\w.+-]*$/.test(tag)?'https://github.com/sanderstripa/connect/releases/tag/'+encodeURIComponent(tag):'https://github.com/sanderstripa/connect/releases';
  void Browser.OpenURL(url);
}

let timer:ReturnType<typeof setInterval>|undefined,polling=false;
async function pollAppProgress(){
  if(polling)return;polling=true;
  try{
    const state=await call('GetApplicationUpdateProgress') as AppProgress;
    if(state?.phase){progress.value=state;if(state.phase==='failed')track('application-update',state.error||'');else track('application-update','')}
  }catch{/* Action RPC reports failures */}
  finally{polling=false}
}
function actionLabel(id:string){
  if(id==='app'){
    if(appPhase.value==='downloading')return text('Загрузка…','Downloading…');
    if(appPhase.value==='installing')return text('Установка…','Installing…');
    if(appPhase.value==='ready')return text('Перезапуск','Restart');
    if(appPhase.value==='restarting')return text('Перезапуск…','Restarting…');
  }
  if(working.value===id)return operation.value==='rollback'?text('Откат…','Rolling back…'):text('Установка…','Installing…');
  if(installed(id)&&atInstalled(id))return text('Актуальная версия','Current version');
  if(bundledXray(id))return text('С приложением','With app');
  if(direction(id)===-1)return text('Откат','Roll back');
  if(direction(id)===1)return text('Обновить','Update');
  return text('Установить','Install');
}
function primary(id:string){return id==='app'&&appPhase.value==='ready'||!atInstalled(id)&&direction(id)!==-1}
function canAct(id:string){
  if(id==='app'&&appPhase.value==='ready')return !working.value;
  return !blocked.value&&!bundledXray(id)&&!!target(id)&&!atInstalled(id)&&(id!=='geo'||!installed(id)||direction(id)===1);
}
async function act(id:string){
  if(!canAct(id))return;
  if(id==='app'&&appPhase.value==='ready'){
    await perform('app',async()=>{await call('RestartApplicationUpdate');await pollAppProgress()});return
  }
  const version=target(id);
  const restoring=direction(id)===-1;
  const useLocal=id!=='app'&&id!=='geo'&&!!items.value[id]?.previous&&sameVersion(version,items.value[id].previous);
  // Preserve the actual catalog spelling for downloads.
  const release=items.value[id]?.releases?.find(r=>sameVersion(r.version,version));
  await perform(id,async()=>{
    operation.value=restoring?'rollback':'install';
    if(id==='app'){
      progress.value={phase:'downloading',downloaded:0,total:0};
      try{await call('PrepareApplicationUpdate',release?.version||version);progress.value={...progress.value,phase:'ready'};await call('RestartApplicationUpdate');await pollAppProgress()}
      catch(e){await pollAppProgress();if(appPhase.value!=='ready')progress.value={phase:'failed',downloaded:0,total:0};throw e}
      return
    }
    if(useLocal)await call('RollbackComponent',id);
    else await call('UpdateComponent',id,release?.version||version);
    delete checkedAt[id];await checkStatus(id);
    notice.value=text('Переподключите VPN, чтобы применить изменения.','Reconnect VPN to apply changes.');
  })
}
onMounted(()=>{document.addEventListener('pointerdown',outsideVersion);for(const id of ids)resetSelection(id);void pollAppProgress();void checkAll(false);timer=setInterval(()=>void pollAppProgress(),250)});
onUnmounted(()=>{document.removeEventListener('pointerdown',outsideVersion);if(timer)clearInterval(timer)});
</script>
<template>
  <section class="updates-panel">
    <div class="page-heading updates-heading">
      <button class="icon-button" :aria-label="text('Назад','Back')" @click="emit('back')"><ArrowLeft :size="18"/></button>
      <h1 v-if="!expanded">{{text('ОБНОВЛЕНИЯ','UPDATES')}}</h1><span v-else>{{text('Все настройки','All settings')}}</span>
    </div>
    <section class="update-summary" :aria-label="text('Состояние обновлений','Update status')">
      <div class="summary-icon" :class="summaryState" aria-hidden="true">
        <Check v-if="summaryState==='latest'" :size="19" :stroke-width="2.6"/>
        <ArrowDownToLine v-else-if="summaryState==='available'" :size="18"/>
        <AlertCircle v-else-if="summaryState==='error'" :size="19"/>
        <RefreshCw v-else :size="18" :class="{spinning:summaryState==='checking'}"/>
      </div>
      <h2 aria-live="polite">{{summaryTitle}}</h2>
      <p class="summary-meta">Connect {{installed('app').replace(/^v/,'')||'…'}} · {{checkTime}}</p>
      <button class="release-notes" @click="showReleaseNotes">{{text('Что нового','What’s new')}}</button>
      <button class="primary check-all" :disabled="blocked" :aria-busy="working==='all'" @click="checkAll()">{{working==='all'?text('Проверка…','Checking…'):text('Проверить обновления','Check for updates')}}</button>
    </section>
    <h2 class="installed-title">{{text('УСТАНОВЛЕННЫЕ КОМПОНЕНТЫ','INSTALLED COMPONENTS')}}</h2>
    <article v-for="id in ids" :key="id" class="update-row" :aria-label="name(id)">
      <h2>{{name(id)}} <small v-if="installed(id)&&!atInstalled(id)" class="muted">{{text('Установлена','Installed')}}: {{displayVersion(installed(id),id)}}</small></h2>
      <div class="version-field" @keydown="versionKey($event,id)">
        <button type="button" class="version-trigger" role="combobox" :aria-label="name(id)+' '+text('версия','version')" :aria-controls="'versions-'+id" :aria-expanded="openedVersion===id&&!blocked" aria-haspopup="listbox" :disabled="blocked||!options(id).length" @click="openedVersion=openedVersion===id?'':id">
          <span>{{versionLabel(id)}}</span><ChevronDown :size="14"/>
        </button>
        <div v-if="openedVersion===id&&!blocked" :id="'versions-'+id" class="version-options" role="listbox" :aria-label="name(id)+' '+text('версии','versions')">
          <button v-for="release in options(id)" :key="release.version" type="button" role="option" :aria-selected="sameVersion(release.version,selected[id])" :data-version="release.version" @click="changeVersion(id,release.version)">
            <span>{{displayVersion(release.version,id)}}{{sameVersion(release.version,installed(id))?text(' · установлена',' · installed'):release.prerelease?text(' · предварительная',' · pre-release'):''}}</span><Check v-if="sameVersion(release.version,selected[id])" :size="13"/>
          </button>
        </div>
      </div>
      <span v-if="!!installed(id)&&atInstalled(id)&&!(id==='app'&&appPhase!=='available')&&working!==id" class="current-version status-current"><Check :size="12"/>{{items[id]?.error?text('Не проверено','Not checked'):bundledXray(id)&&options(id).some(r=>compareVersion(id,r.version,installed(id))===1)?text('Установлена','Installed'):text('Актуально','Current')}}</span>
      <button v-else class="row-action" :class="[primary(id)?'primary':'secondary',{'current-version':!!installed(id)&&atInstalled(id)&&!(id==='app'&&appPhase!=='available')&&working!==id}]" :disabled="!canAct(id)" :title="bundledXray(id)?bundledXrayHint():undefined" @click="act(id)">{{actionLabel(id)}}</button>
    </article>
    <div class="toggle-row preview-row"><span id="preview-label">{{text('Предварительные выпуски','Pre-release versions')}}</span><label class="preview-switch"><input type="checkbox" role="switch" aria-labelledby="preview-label" v-model="previews" :disabled="blocked" @change="previewChanged"><span class="switch" aria-hidden="true"/></label></div>
    <p v-if="notice" class="hint update-notice" role="status">{{notice}}</p>
    <p v-if="problem" class="notice error" role="alert"><span class="notice-symbol" aria-hidden="true">!</span><span>{{problem}}</span></p>
  </section>
</template>
<style scoped>
.updates-panel{padding-bottom:0}
.updates-heading{gap:9px;margin-bottom:16px}
.updates-heading h1{flex:1}
.update-summary{border:1px solid var(--line);border-radius:12px;background:var(--hover);padding:17px 18px 15px;display:flex;flex-direction:column;align-items:center;text-align:center;margin-bottom:12px;gap:0}
:global(:root[data-theme="dark"] .update-summary){background:#151619}
.summary-icon{width:29px;height:29px;border-radius:50%;display:grid;place-items:center;background:var(--line);color:var(--text);margin-bottom:13px}
.summary-icon.latest{background:#70cb97;color:#10271b}
.summary-icon.error{color:var(--red)}
.summary-icon.available{color:var(--text)}
.update-summary h2{font-size:16px;font-weight:600;line-height:1.35;margin:0 0 7px}
.summary-meta{font-size:10px;color:var(--muted);line-height:1.5;white-space:nowrap;margin:0}
.release-notes{font-size:11px;text-decoration:underline;text-underline-offset:3px;color:var(--muted);margin:12px 0 15px;padding:0;line-height:1.4}
.release-notes:hover{color:var(--text)}
.update-summary .check-all{height:36px;width:100%;font-size:12px;font-weight:600}

.spinning{animation:update-spin .9s linear infinite}
@keyframes update-spin{to{transform:rotate(360deg)}}
.preview-row{font-size:12px;padding:5px 0 15px;margin:0;min-height:44px;flex-shrink:0;cursor:default}
.preview-switch{position:relative;display:flex;flex:0 0 40px;height:23px;cursor:pointer}
.app-shell .preview-switch input{inset:0;width:100%;height:100%;z-index:1}
.preview-switch:has(input:disabled){cursor:default}
.update-row{display:grid;grid-template-columns: minmax(0, .94fr) minmax(0, 1.34fr) 88px;align-items:center;gap:8px;min-height:50px;padding:7px 0;border-top:1px solid var(--line)}
.update-row:last-of-type{border-bottom:1px solid var(--line)}
.update-row h2{font-size:12px;font-weight:500;min-width:0;white-space:nowrap}
.version-field{margin:0;min-width:0}
.version-field .ui-select{color:transparent;position:relative;z-index:1;background:transparent;cursor:pointer;padding:0}
.version-field .ui-select option{color:var(--text);background:var(--bg)}
.version-value{position:absolute;inset:0 23px 0 9px;display:block;line-height:36px;font-size:11px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;pointer-events:none}
.version-field>svg{right:7px;z-index:2}
.update-row .row-action{width:100%;height:36px;min-height:36px;font-size:10px;padding:0 3px;white-space:nowrap}
.update-row .row-action.current-version{white-space:normal;line-height:1.15}
.update-notice{margin:12px 0;line-height:1.55}
@media(max-width:380px){.summary-meta{font-size:9px}.update-summary h2{font-size:14px}.update-row{grid-template-columns:minmax(0,.92fr) minmax(0,1.3fr) 78px;gap:6px}.update-row h2{font-size:10px}.version-value{font-size:10px}.update-row .row-action{font-size:9px}}

.installed-title{font-size:10px;font-weight:500;letter-spacing:1px;color:var(--muted);margin:14px 0 8px}
.update-summary{display:grid;grid-template-columns:32px 1fr;column-gap:12px;text-align:left;align-items:center;padding:15px;gap:7px 12px}
.summary-icon{grid-row:1/3;margin:0}
.update-summary h2{margin:0;font-size:14px}
.summary-meta{grid-column:2;white-space:normal}
.release-notes{grid-column:2;margin:0 0 6px;text-align:left}
.update-summary .check-all{grid-column:1/-1;background:transparent;color:var(--text);border-color:var(--line)}
.update-row{grid-template-columns:minmax(0,1fr) 100px;grid-template-rows:auto auto;gap:3px 12px;padding:6px 0;min-height:60px}
.update-row h2{grid-column:1;grid-row:1;white-space:normal}
.version-field{grid-row:2;grid-column:1;max-width:230px}
.updates-panel .version-field .ui-select{height:28px;min-height:28px}
.version-field .version-value{line-height:28px}
.update-row .row-action{grid-column:2;grid-row:1/3}
.preview-row{padding-top:10px}
.status-current{grid-column:2;grid-row:1/3;display:flex;align-items:center;justify-content:flex-end;gap:4px;font-size:10px;color:var(--green)}

.version-field{position:relative;min-width:0}
.version-trigger{height:28px;width:100%;display:flex;align-items:center;justify-content:space-between;gap:6px;border:1px solid var(--line);border-radius:7px;background:var(--bg);padding:0 8px;font-size:11px;text-align:left}
.version-trigger span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.version-trigger svg{flex:none}
.version-options{position:absolute;z-index:20;top:calc(100% + 4px);left:0;min-width:100%;max-width: min(250px, 55vw);padding:4px;border:1px solid var(--line);border-radius:8px;background:var(--bg);box-shadow:0 6px 16px #0002;max-height:160px;overflow:auto}
.version-options button{display:flex;align-items:center;justify-content:space-between;gap:6px;padding:7px 8px;width:100%;border-radius:5px;text-align:left;font-size:11px}
.version-options button:hover,.version-options button[aria-selected=true]{background:var(--hover)}
.version-options button svg{flex:none;color:var(--green)}
</style>
