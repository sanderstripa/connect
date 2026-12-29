<script setup lang="ts">
import { computed, ref } from 'vue';
import { useConnectionElapsed } from '../composables/useConnectionElapsed';
import { ArrowRight, ShieldCheck } from 'lucide-vue-next';
import type { RuntimeState, NodeConfig, UsageDay } from '../types';
const props = defineProps<{page:string;state?:RuntimeState;active?:NodeConfig;days:UsageDay[];lifetimeBytes?:number;usageAvailable:boolean;language:string;busy:boolean}>();
const emit = defineEmits<{connections:[];servers:[];'close-all':[]}>();
const t=(ru:string,en:string)=>props.language==='en'?en:ru;
function bytes(n?:number) {
  if (typeof n!=='number' || !Number.isFinite(n)) return '—';
  const unit=t('Б,КБ,МБ,ГБ','B,KB,MB,GB').split(',');
  let i=0; while(n>=1024 && i<3){n/=1024;i++;}
  return n.toLocaleString(props.language==='en'?'en':'ru',{maximumFractionDigits:i?2:0})+' '+unit[i];
}
const traffic=computed(()=>props.state?.traffic);
const samples=computed(()=>{
  const all=traffic.value?.recentBandwidth || [];
  const end=Date.parse(all.at(-1)?.at || '');
  return Number.isFinite(end) ? all.filter(s=>Date.parse(s.at)>=end-60000 && Date.parse(s.at)<=end) : [];
});
const rates=computed(()=>samples.value.at(-1));
const maxRate=computed(()=>Math.max(1024,...samples.value.flatMap(s=>[s.rxBps||0,s.txBps||0])));
function path(key:'rxBps'|'txBps'){
  const end=Date.parse(samples.value.at(-1)?.at || '');
  return samples.value.map((s,i)=>[i?'L':'M', (20+280*Math.max(0,Math.min(1,(Date.parse(s.at)-end+60000)/60000))).toFixed(1), (112-100*(s[key]||0)/maxRate.value).toFixed(1)].join(' ')).join(' ');
}
const localDate=()=>{const d=new Date();return [d.getFullYear(),String(d.getMonth()+1).padStart(2,'0'),String(d.getDate()).padStart(2,'0')].join('-')};
const today=computed(()=>props.days.find(d=>d.date===localDate()));
const units = ref<Record<string, 'gb'|'mb'>>({});
function toggleUnit(key:string, value?:number) {
  if (value === undefined) return;
  units.value[key] = (units.value[key] || (value >= 1024**3 ? 'gb' : 'mb')) === 'gb' ? 'mb' : 'gb';
}
function usageBytes(key:string, value?:number) {
  if (value === undefined) return '—';
  if (!units.value[key]) return bytes(value);
  const gb = units.value[key] === 'gb';
  return (value / (gb ? 1024**3 : 1024**2)).toLocaleString(props.language==='en'?'en':'ru', {maximumFractionDigits:2}) + ' ' + (gb?t('ГБ','GB'):t('МБ','MB'));
}
const hoveredDay=ref<string|null>(null);
const maxDaily=computed(()=>Math.max(1,...props.days.map(d=>d.rx+d.tx)));
const elapsed = useConnectionElapsed(() => props.state);
const connections=computed(()=>props.state?.connections || []);
const visibleConnections=computed(()=>props.page==='home'?connections.value.slice(0,4):connections.value);
</script>
<template>
  <div class="monitor-panel">
    <template v-if="page==='home'">
      <div class="monitor-grid monitor-overview">
        <section class="monitor-card">
          <h2>{{t('ТРАФИК · ПОСЛЕДНИЕ 60 СЕКУНД','TRAFFIC · LAST 60 SECONDS')}}</h2>
          <div class="rate-values"><strong>↓ {{bytes(rates?.rxBps)}}<small>{{t('/с','/s')}}</small></strong><strong>↑ {{bytes(rates?.txBps)}}<small>{{t('/с','/s')}}</small></strong></div>
          <svg class="monitor-chart" viewBox="0 0 310 134" role="img" :aria-label="t('График входящего и исходящего трафика','Download and upload traffic chart')">
            <line v-for="y in [12,37,62,87,112]" :key="y" x1="20" :y1="y" x2="300" :y2="y" stroke="var(--line)"/>
            <path :d="path('rxBps')" fill="none" stroke="var(--traffic-rx)" stroke-width="1.5"/>
            <path :d="path('txBps')" fill="none" stroke="var(--traffic-tx)" stroke-width="1.5"/>
            <text x="20" y="130">−60s</text><text x="150" y="130">−30s</text><text x="300" y="130" text-anchor="end">{{t('Сейчас','Now')}}</text>
          </svg>
          <small class="muted" v-if="!samples.length">{{t('Нет замеров','No samples yet')}}</small>
          <small class="muted" v-else>{{t('Шкала','Scale')}}: {{bytes(maxRate)}}{{t('/с','/s')}}</small>
        </section>
        <section class="monitor-card profile-card">
          <h2>{{t('АКТИВНЫЙ ПРОФИЛЬ','ACTIVE PROFILE')}}</h2>
          <button class="profile-button" @click="emit('servers')"><ShieldCheck :size="17"/><strong>{{active?.name || t('Выбрать профиль','Select profile')}}</strong><ArrowRight :size="14"/></button>
          <p class="muted">{{active?.protocol?.toUpperCase() || '—'}}</p>
          <div class="profile-metrics"><div><small>{{t('Задержка','Latency')}}</small><b>{{state?.kernel?.latencyMs && !state.kernel.latencyError ? state.kernel.latencyMs+' ms':'—'}}</b></div><div><small>{{t('Время','Time')}}</small><b>{{elapsed}}</b></div></div>
          <div class="profile-mode"><small>{{t('Режим','Mode')}}</small><span>{{state?.tunRunning?'TUN':'—'}}</span></div>
        </section>
      </div>
    </template>
    <div v-if="page==='home'||page==='statistics'" class="monitor-grid totals">
      <section class="monitor-card"><h2>{{t('ПОЛУЧЕНО ЗА СЕГОДНЯ','RECEIVED TODAY')}}</h2><button class="usage-value" @click="toggleUnit('rx',usageAvailable?(today?.rx||0):undefined)">{{usageBytes('rx',usageAvailable?(today?.rx||0):undefined)}}</button></section>
      <section class="monitor-card"><h2>{{t('ОТПРАВЛЕНО ЗА СЕГОДНЯ','SENT TODAY')}}</h2><button class="usage-value" @click="toggleUnit('tx',usageAvailable?(today?.tx||0):undefined)">{{usageBytes('tx',usageAvailable?(today?.tx||0):undefined)}}</button></section>
      <section class="monitor-card"><h2>{{t('ВСЕГО ЗА ВСЁ ВРЕМЯ','ALL-TIME TOTAL')}}</h2><button class="usage-value" @click="toggleUnit('total',lifetimeBytes)">{{usageBytes('total',lifetimeBytes)}}</button></section>
    </div>
    <section v-if="page==='statistics'" class="monitor-card">
      <h2>{{t('ПОТРЕБЛЕНИЕ ПО ДНЯМ','DAILY USAGE')}}</h2>
      <div class="chart-legend"><span><i class="legend-dot rx"/> {{t('Получено','Received')}}</span><span><i class="legend-dot tx"/> {{t('Отправлено','Sent')}}</span></div>
      <div v-if="days.length" class="daily-chart">
        <div v-for="day in days" :key="day.date" class="daily-column" tabindex="0" @mouseenter="hoveredDay=day.date" @mouseleave="hoveredDay=null" @focus="hoveredDay=day.date" @blur="hoveredDay=null">
          <div class="bar-area"><div class="daily-bar" :style="{height:(day.rx+day.tx)/maxDaily*100+'%'}"><div :style="{height:day.tx/Math.max(1,day.rx+day.tx)*100+'%'}"></div></div></div>
          <small>{{day.date.slice(5).split("-").reverse().join(".")}}</small>
        </div>
      </div>
      <p v-else class="hint">{{usageAvailable?t('История пока пуста','No usage history yet'):t('История недоступна','Usage history unavailable')}}</p>
      <div v-if="hoveredDay" class="chart-tip" role="status">
        <template v-for="day in days.filter(d=>d.date===hoveredDay)" :key="day.date"><strong>{{day.date}}</strong><span><i class="legend-dot rx"/> {{t('Получено','Received')}}: {{bytes(day.rx)}}</span><span><i class="legend-dot tx"/> {{t('Отправлено','Sent')}}: {{bytes(day.tx)}}</span><span>{{t('Всего','Total')}}: {{bytes(day.rx+day.tx)}}</span></template>
      </div>
    </section>
    <section v-if="page==='home'||page==='connections'" class="connection-table">
      <div class="table-heading"><strong>{{t('Активные соединения','Active connections')}}</strong><button v-if="page==='home'" @click="emit('connections')">{{t('Все соединения','All connections')}} <ArrowRight :size="15"/></button><button v-else class="secondary" :disabled="busy||!state?.running" @click="emit('close-all')">{{t('Закрыть все','Close all')}}</button></div>
      <table><thead><tr><th>{{t('Назначение','Destination')}}</th><th>{{t('Маршрут','Route')}}</th><th>{{t('Время','Time')}}</th><th>{{t('Трафик','Traffic')}}</th></tr></thead><tbody>
        <tr v-for="c in visibleConnections" :key="c.id"><td :title="c.destination">{{c.destination}}<small>{{c.network.toUpperCase()}}</small></td><td>{{c.direction==='proxy'?'VPN':c.direction==='direct'?t('Напрямую','Direct'):'—'}}</td><td>—</td><td>—</td></tr>
      </tbody></table>
      <p v-if="state?.connectionsError" class="hint" role="status">{{t('Детальная телеметрия активных соединений недоступна для текущего ядра.','Detailed live connection telemetry is unavailable for the current engine.')}}</p>
      <p v-else-if="!visibleConnections.length" class="hint">{{t('Нет зарегистрированных соединений','No recorded connections')}}</p>
      <button v-if="page==='connections'" class="secondary wide" @click="emit('servers')">{{t('Профили VPN','VPN profiles')}} <ArrowRight :size="15"/></button>
    </section>
  </div>
</template>
