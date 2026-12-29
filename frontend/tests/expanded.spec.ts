import {test, expect} from '@playwright/test';
import fs from 'node:fs';
const bindings=fs.readFileSync('bindings/github.com/SUDOKU-ASCII/sudoku-desktop/app.ts','utf8');
const ids=Object.fromEntries([...bindings.matchAll(/export function (\w+)\([^]*?\$Call.ByID\((\d+)/g)].map(m=>[Number(m[2]),m[1]]));
test('expanded mode shares the VPN state and uses real traffic and settings',async({page})=>{
  let cfg:any={activeNodeId:'one',nodes:[{id:'one',name:'Home VPN',protocol:'tsudoku',serverAddress:'vpn.example:443'}],routing:{proxyMode:'global',customRules:'',ruleUrls:[]},tun:{enabled:true,mtu:1500},core:{autoStart:false},ui:{theme:'dark',language:'ru'}};
  const now=new Date(),date=[now.getFullYear(),String(now.getMonth()+1).padStart(2,'0'),String(now.getDate()).padStart(2,'0')].join('-');
  let state:any={running:true,coreRunning:true,tunRunning:true,startedAtUnix:Date.now()-60000,kernel:{latencyMs:48},traffic:{recentBandwidth:[{at:new Date(Date.now()-1000).toISOString(),rxBps:1048576,txBps:65536,totalTx:100,totalRx:200},{at:now.toISOString(),rxBps:2097152,txBps:131072,totalTx:200,totalRx:400}]},connections:[{id:'1',network:'tcp',destination:'site.example:443',direction:'proxy',hits:2}],recentLogs:[{id:'1',timestamp:now.toISOString(),level:'INFO',message:'VPN started'}]};
  const calls:string[]=[];const errors:string[]=[];
  page.on('pageerror',e=>errors.push(e.message));
  await page.route('**/wails/runtime',async route=>{
    const req=route.request().postDataJSON();let result:any=null;
    if(req.object===0){const method=req.args.methodName?.split('.').pop()||ids[req.args.methodID];calls.push(method);
      if(method==='GetConfig')result=cfg;
      if(method==='GetState')result=state;
      if(method==='GetUsageHistory')result=[{date,rx:1048576,tx:2048}];
      if(method==='SaveConfig')cfg=req.args.args[0];
      if(method==='GetUpdateStatus')result={installed:'1.6.1',id:req.args.args[0],releases:[],error:'',previous:''};
      if(method==='CloseAllConnections')state={...state,connections:[]};
      if(method==='StopProxy')state={...state,running:false,coreRunning:false,tunRunning:false};
    }
    await route.fulfill({contentType:'application/json',body:JSON.stringify(result)});
  });
  await page.goto('/');
  await expect(page.getByText('Соединение активно')).toBeVisible();
  await page.getByRole('button',{name:'Расширенный режим'}).click();
  await page.setViewportSize({width:780,height:820});
  await expect(page.locator('.expanded-sidebar')).toBeVisible();
  await expect(page.getByRole('heading',{name:'Обзор',exact:true})).toBeVisible();
  await expect(page.getByRole('img',{name:'График входящего и исходящего трафика'})).toBeVisible();
  await expect(page.getByText('site.example:443')).toBeVisible();
  await expect(page.locator('.totals')).toContainText('1 МБ');
  await expect(page.locator('.totals .monitor-card')).toHaveCount(3);
  const baselines=await page.locator('.totals .usage-value').evaluateAll(nodes=>nodes.map(el=>el.getBoundingClientRect().bottom));
  expect(Math.max(...baselines)-Math.min(...baselines)).toBeLessThan(1);
  await page.locator('.totals .usage-value').first().hover();
  await expect(page.locator('.totals .usage-value').first()).toHaveCSS('background-color','rgba(0, 0, 0, 0)');
  const elapsed=page.locator('.profile-metrics b').last();
  await expect(elapsed).toHaveText(/00:01:\d{2}/);
  const before=await elapsed.textContent();
  await expect(elapsed).not.toHaveText(before!);
  await page.locator('.totals .usage-value').first().click();
  await expect(page.locator('.totals .usage-value').first()).toContainText('ГБ');
  if(process.env.CONNECT_PREVIEW_DIR) {
    fs.mkdirSync(process.env.CONNECT_PREVIEW_DIR,{recursive:true});
    await page.evaluate(()=>document.fonts.ready);
    await expect(page.locator('.view-leave-active')).toHaveCount(0);
    await page.screenshot({path:process.env.CONNECT_PREVIEW_DIR+'/expanded-overview.png'});
  }
  await page.getByRole('button',{name:'Все соединения'}).click();
  await page.getByRole('button',{name:'Закрыть все',exact:true}).click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await page.getByRole('dialog').getByRole('button',{name:'Закрыть все'}).click();
  await expect(page.getByText('Нет зарегистрированных соединений')).toBeVisible();
  await page.getByRole('button',{name:'Статистика',exact:true}).click();
  await expect(page.locator('.daily-column')).toHaveCount(1);
  await page.locator('.daily-column').hover();
  await expect(page.locator('.chart-tip')).toContainText(date);
  await expect(page.locator('.chart-tip')).toContainText('Получено');
  await page.getByRole('button',{name:'Журнал',exact:true}).click();
  await expect(page.getByText('VPN started')).toBeVisible();
  await page.getByRole('button',{name:'Настройки',exact:true}).click();
  if(process.env.CONNECT_PREVIEW_DIR) {
    await expect(page.locator('.view-leave-active')).toHaveCount(0);
    await page.screenshot({path:process.env.CONNECT_PREVIEW_DIR+'/expanded-settings.png'});
  }
  await page.getByRole('button',{name:'Оформление',exact:true}).click();
  await page.getByRole('button',{name:'Светлая',exact:true}).click();
  await expect.poll(()=>cfg.ui.theme).toBe('light');
  await expect(page.locator('.expanded-sidebar')).toBeVisible();
  await page.getByRole('button',{name:'Обзор',exact:true}).click();
  await page.getByRole('button',{name:'Компактный режим'}).click();
  await page.setViewportSize({width:410,height:660});
  await expect(page.locator('.expanded-sidebar')).toHaveCount(0);
  await expect(page.getByRole('button',{name:'Отключить VPN'})).toBeVisible();
  expect(calls.filter(c=>c==='StopProxy'||c==='StartProxy')).toEqual([]);
  expect(errors).toEqual([]);
});
