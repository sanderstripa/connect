import {createApp, h, reactive} from 'vue';
import AppUpdateActions from '../../src/components/AppUpdateActions.vue';
import '../../src/style.css';
const state = reactive({phase:'available' as 'available' | 'downloading' | 'installing' | 'ready' | 'restarting',downloaded:0,total:100,restarts:0});
Object.assign(window, {updateFixture:state});
createApp({render:()=>h('main',{style:{padding:'26px'}},[
 h(AppUpdateActions,{
  phase:state.phase,language:'ru',downloaded:state.downloaded,total:state.total,
  canUpdate:true,canRollback:true,previous:'v1.5.1',installed:false,
  onUpdate:()=>{state.phase='downloading'},onRestart:()=>{state.phase='restarting';state.restarts++}
 })
])}).mount('#app');
