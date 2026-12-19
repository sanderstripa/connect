<script setup lang="ts">
import {computed} from 'vue';

type Phase = 'available' | 'downloading' | 'installing' | 'ready' | 'restarting';
const props = defineProps<{
  phase: Phase;
  language: string;
  downloaded: number;
  total: number;
  canUpdate: boolean;
  canRollback: boolean;
  previous: string;
  installed: boolean;
}>();
const emit = defineEmits<{update: []; rollback: []; restart: []}>();
const text = (ru: string, en: string) => props.language === 'en' ? en : ru;
const busy = computed(() => props.phase !== 'available');
const percent = computed(() => props.total > 0
  ? Math.max(0, Math.min(100, Math.floor(props.downloaded / props.total * 100)))
  : 0);
</script>

<template>
  <div class="app-update-actions">
    <div v-if="phase === 'available'" class="action-row">
      <button class="primary" :disabled="!canUpdate || installed" @click="emit('update')">
        {{ installed ? text('Уже установлено','Already installed') : text('Обновить','Update') }}
      </button>
      <button class="secondary" :disabled="!canRollback" @click="emit('rollback')">
        {{ text('Откат','Roll back') }}<span v-if="previous"> · {{previous}}</span>
      </button>
    </div>
    <template v-else>
      <div class="app-update-phase" aria-live="polite">
        <template v-if="phase === 'downloading'">
          <div class="phase-heading">
            <span>{{text('Загрузка обновления','Downloading update')}}</span>
            <span v-if="total > 0">{{percent}}%</span>
          </div>
          <div class="phase-track" role="progressbar"
            :aria-label="text('Загрузка обновления','Downloading update')"
            :aria-valuemin="total > 0 ? 0 : undefined" :aria-valuemax="total > 0 ? 100 : undefined"
            :aria-valuenow="total > 0 ? percent : undefined">
            <div v-if="total > 0" class="phase-fill" :style="{width: percent + '%'}"/>
            <div v-else class="phase-fill indeterminate"/>
          </div>
          <p>{{text('Приложение и расширение Chrome','Application and Chrome extension')}}</p>
        </template>
        <template v-else-if="phase === 'installing' || phase === 'restarting'">
          <div class="phase-heading">{{phase === 'installing' ? text('Установка обновления','Installing update') : text('Перезапуск приложения','Restarting application')}}</div>
          <div class="phase-track" role="progressbar" :aria-label="text('Подготовка обновления','Preparing update')"><div class="phase-fill indeterminate"/></div>
          <p>{{text('Подготовка приложения и расширения Chrome','Preparing application and Chrome extension')}}</p>
        </template>
        <template v-else-if="phase === 'ready'">
          <div class="phase-heading phase-ready">
            <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="m2 8 4 4 8-9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>
            {{text('Обновление подготовлено','Update prepared')}}
          </div>
          <p>{{text('Перезапустите приложение, чтобы завершить обновление приложения и расширения Chrome.','Restart the application to finish updating the application and Chrome extension.')}}</p>
          <button class="primary restart" @click="emit('restart')">{{text('Перезапустить приложение','Restart application')}}</button>
        </template>
      </div>
      <div class="action-row">
        <button class="secondary" :disabled="busy || !canRollback" @click="emit('rollback')">
          {{text('Откат','Roll back')}}<span v-if="previous"> · {{previous}}</span>
        </button>
      </div>
    </template>
  </div>
</template>

<style scoped>
.app-update-actions{margin-top:12px}
.action-row{display:flex;flex-wrap:wrap;gap:8px}
.action-row .primary{width:auto}
.app-update-phase{border-top:1px solid var(--line);padding-top:12px;margin:16px 0 12px}
.phase-heading{display:flex;align-items:center;justify-content:space-between;font-size:12px;font-weight:500;gap:8px}
.phase-track{height:4px;border-radius:4px;overflow:hidden;background:var(--line);margin:10px 0 8px}
.phase-fill{height:100%;border-radius:4px;background:var(--text);transition:width .15s ease-out}
.phase-fill.indeterminate{width:40%;animation:app-update-indeterminate 1.2s ease-in-out infinite alternate}
@keyframes app-update-indeterminate{to{transform:translateX(150%)}}
.phase-ready{justify-content:flex-start;color:var(--green)}
.app-update-phase p{font-size:11px;line-height:1.55;color:var(--muted);margin:8px 0 12px}
.restart{width:100%}
@media (prefers-reduced-motion:reduce){.phase-fill.indeterminate{animation:none}.phase-fill{transition:none}}
</style>
