import {test,expect} from '@playwright/test';
import fs from 'node:fs';import path from 'node:path';import crypto from 'node:crypto';
const bindings=fs.readFileSync(path.resolve('bindings/github.com/SUDOKU-ASCII/sudoku-desktop/app.ts'),'utf8');
const ids=Object.fromEntries([...bindings.matchAll(/export function (\w+)\([^]*?\$Call.ByID\((\d+)/g)].map(m=>[Number(m[2]),m[1]]));

test('font asset and native shell dimensions remain unchanged',()=>{
 const native=fs.readFileSync('../main.go','utf8');
 for(const [key,value] of [['Width','410'],['Height','660'],['MinWidth','410'],['MinHeight','660'],['MaxWidth','410'],['MaxHeight','660'],['DisableResize','true'],['Frameless','true']])expect(native).toMatch(new RegExp('\\b'+key+':\\s+'+value+','));
 const expected:Record<string,string>={
  'src/assets/fonts/Montserrat.ttf':'0f7b311b2f3279e4eef9b2f968bcdbab6e28f4daeb1f049f4f278a902bcd82f7',
  '../docs/assets/CONNECT-settings-08.svg':'3f14c9094a96c13584a5514ef648a25cfbcb95371668036279ef4cb8051baf18'};
 // Normalize checked-out CRLF/LF text; the Montserrat binary is hashed as-is.
 for(const [file,hash] of Object.entries(expected)){
  const raw=fs.readFileSync(file);const data=file.endsWith('.ttf')?raw:Buffer.from(raw.toString('utf8').replace(/\r\n/g,'\n'));expect(crypto.createHash('sha256').update(data).digest('hex')).toBe(hash);
 }
});

test('Soulu colours and window controls retain settings-only preferences and keyboard focus',async({page})=>{
 const cfg:any={version:7,activeNodeId:'s',nodes:[{id:'s',name:'UI fixture',protocol:'sudoku',serverAddress:'example.test:443'}],routing:{proxyMode:'global'},tun:{enabled:true},core:{autoStart:false},ui:{theme:'light',language:'ru'}};
 await page.route('**/wails/runtime',async route=>{const req=route.request().postDataJSON();let result:any=null;if(req.object===0){const method=ids[req.args.methodID];if(method==='GetConfig')result=cfg;if(method==='SaveConfig')Object.assign(cfg,req.args.args[0]);if(method==='GetState')result={running:false,traffic:{recentBandwidth:[]},kernel:{},recentLogs:[]}}await route.fulfill({contentType:'application/json',body:JSON.stringify(result)})});
 await page.goto('/');await expect(page.locator('.titlebar button')).toHaveCount(2);await expect(page.locator('.titlebar')).toHaveCSS('height','54px');
 await expect(page.locator('footer')).toHaveCount(0);await expect(page.locator('.titlebar')).toHaveCSS('border-bottom-width','0px');
 const settings=page.getByRole('button',{name:'Настройки',exact:true});
 await expect(settings.locator('svg')).toHaveAttribute('width','20');
 await expect(settings).toHaveAttribute('aria-expanded','false');
 const rect=await settings.boundingBox();expect(Math.abs(rect!.x+rect!.width/2-205)).toBeLessThan(1);
 for(const theme of ['light','dark']){
  await page.locator('html').evaluate((e,t)=>e.setAttribute('data-theme',t),theme);
  await expect(settings).toHaveCSS('background-color','rgba(0, 0, 0, 0)');
  await page.locator('.window-minimize').hover();
  await expect(page.locator('.window-minimize')).toHaveCSS('background-color',theme==='dark'?'rgb(32, 33, 37)':'rgb(237, 237, 239)');
  await page.locator('.window-close').hover();
  await expect(page.locator('.window-close')).toHaveCSS('border-radius','50%');
  await expect(page.locator('.window-close')).toHaveCSS('background-color',theme==='dark'?'rgb(84, 36, 47)':'rgb(246, 209, 217)');
 }
 await page.locator('html').evaluate(e=>e.setAttribute('data-theme','light'));
 await page.getByRole('button',{name:'Настройки',exact:true}).click();await expect(page.locator('.titlebar button')).toHaveCount(2);
 await expect(page.getByRole('group',{name:'Язык интерфейса'})).toBeVisible();
 await expect(page.getByRole('button',{name:'Закрыть настройки',exact:true})).toHaveAttribute('aria-expanded','true');
 await expect(page.locator('.about-connect').getByRole('button',{name:'Обновление',exact:true})).toHaveCount(1);
 await expect(page.locator('.about-connect').getByRole('button',{name:'Журнал подключения',exact:true})).toHaveCount(1);
 const primary=page.getByRole('button',{name:'Тёмная',exact:true}),mode=page.getByRole('combobox',{name:'Режим'});
 await expect(mode).toHaveCSS('font-size','13px');await expect(mode).toHaveCSS('border-radius','8px');
 expect(await page.locator('.switch').first().evaluate(e=>({w:e.getBoundingClientRect().width,h:e.getBoundingClientRect().height}))).toEqual({w:40,h:23});
 await mode.focus();await page.keyboard.press('Tab');await page.keyboard.press('Shift+Tab');await expect(mode).toBeFocused();await expect(mode).toHaveCSS('outline-width','2px');await page.keyboard.press('ArrowDown');await expect(page.getByRole('listbox')).toBeVisible();await page.keyboard.press('Escape');await expect(page.getByRole('listbox')).toHaveCount(0);
 for(const [button,bg,ink,fill,inverse] of [['Светлая','rgb(255, 255, 255)','rgb(36, 38, 40)','rgb(36, 38, 40)','rgb(255, 255, 255)'],['Тёмная','rgb(8, 9, 11)','rgb(238, 238, 239)','rgb(238, 238, 239)','rgb(8, 9, 11)']]){
  await page.getByRole('button',{name:button,exact:true}).click();await expect(page.locator('html')).toHaveCSS('background-color',bg);await expect(page.locator('html')).toHaveCSS('color',ink);
 }
 await page.getByRole('button',{name:'EN',exact:true}).click();await expect(page.getByRole('heading',{name:'SETTINGS'})).toHaveCount(0);await expect.poll(()=>cfg.ui.language).toBe('en');
 await expect(page.getByRole('status')).toHaveCount(0);
 for(let i=0;i<3;i++){
  await page.getByRole('button',{name:'Close settings',exact:true}).click();
  await expect(page.getByRole('button',{name:'Settings',exact:true})).toHaveAttribute('aria-expanded','false');
  await page.getByRole('button',{name:'Settings',exact:true}).click();
  await expect(page.getByRole('button',{name:'Close settings',exact:true})).toHaveAttribute('aria-expanded','true');
 }
 await expect(page.locator('.view-leave-active')).toHaveCount(0);
 if(process.env.CONNECT_PREVIEW_DIR){
  fs.mkdirSync(process.env.CONNECT_PREVIEW_DIR,{recursive:true});
  for(const [button,theme] of [['Light','light'],['Dark','dark']]){
   await page.getByRole('button',{name:button,exact:true}).click();
   await expect(page.locator('html')).toHaveAttribute('data-theme',theme);
   await page.screenshot({path:path.join(process.env.CONNECT_PREVIEW_DIR,`settings-panel-${theme}.png`)});
  }
 }

 await page.emulateMedia({reducedMotion:'reduce'});await expect(page.getByRole('button',{name:'Dark',exact:true})).toHaveCSS('transition-duration','0s');
});

test('Windows settings fit the fixed window including split tunneling and connection hint',async({browser})=>{
 const page=await browser.newPage({viewport:{width:410,height:660},userAgent:'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36'});
 let running=false;
 const cfg:any={version:7,activeNodeId:'x',nodes:[{id:'x',name:'UI fixture',protocol:'xray',serverAddress:'example.test:443'}],routing:{proxyMode:'global',customRules:''},tun:{enabled:true},core:{autoStart:false},ui:{theme:'light',language:'ru'}};
 await page.route('**/wails/runtime',async route=>{const req=route.request().postDataJSON();let result:any=null;if(req.object===0){const method=req.args.methodName?.split('.').pop()||ids[req.args.methodID];if(method==='GetConfig')result=cfg;if(method==='SaveConfig')Object.assign(cfg,req.args.args[0]);if(method==='GetState')result={running,coreRunning:running,tunRunning:running,traffic:{recentBandwidth:[]},kernel:{},recentLogs:[]};if(method==='GetUpdateStatus')result={installed:'1.5.6'}}await route.fulfill({contentType:'application/json',body:JSON.stringify(result)})});
 try{
  await page.goto('/');await page.getByRole('button',{name:'Настройки',exact:true}).click();
  await expect(page.getByRole('button',{name:'Установить расширение для Chrome'})).toBeVisible();
  const fits=()=>page.locator('.page-settings').evaluate(e=>e.scrollHeight<=e.clientHeight&&e.scrollWidth<=e.clientWidth);
  await expect.poll(fits).toBe(true);
  await expect(page.locator('.reconnect-hint')).toHaveCount(0);
  const footerGap=()=>page.locator('.connect-link').evaluate(e=>window.innerHeight-e.getBoundingClientRect().bottom);
  await expect.poll(footerGap).toBeGreaterThanOrEqual(20);
  await expect.poll(footerGap).toBeLessThanOrEqual(65);
  running=true;
  await expect(page.locator('.reconnect-hint')).toBeVisible();
  await expect.poll(fits).toBe(true);
  await page.getByRole('combobox',{name:'Режим'}).click();await page.getByRole('option',{name:'Все, кроме списка'}).click();
  await expect(page.getByRole('textbox',{name:'Домены исключений'})).toBeVisible();
  await expect.poll(fits).toBe(true);
  await page.getByRole('button',{name:'Тёмная',exact:true}).click();await expect.poll(fits).toBe(true);
 }finally{await page.close();}
});
