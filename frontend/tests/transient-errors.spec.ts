import { test, expect } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
const bindings=fs.readFileSync(path.resolve('bindings/github.com/SUDOKU-ASCII/sudoku-desktop/app.ts'),'utf8');
const ids=Object.fromEntries([...bindings.matchAll(/export function (\w+)\([^]*?\$Call.ByID\((\d+)/g)].map(m=>[Number(m[2]),m[1]]));

test('persistent VPN error expires and never blocks the next click', async ({page}) => {
  const cfg = { version:7, activeNodeId:'', nodes:[], routing:{proxyMode:'global'}, tun:{enabled:true}, core:{autoStart:false}, ui:{theme:'light',language:'ru'} };
  const state = { running:false, coreRunning:false, tunRunning:false, routeSetupError:'Initial route error', lastError:'', traffic:{recentBandwidth:[]}, kernel:{}, recentLogs:[] };
  let reads=0;
  await page.route('**/wails/runtime', async route => {
    const req=route.request().postDataJSON(); let result:unknown=null;
    if(req.object===0) {
      const method=req.args.methodName?.split('.').pop()||ids[req.args.methodID];
      if(method==='GetConfig') result=cfg;
      if(method==='GetState') {reads++;result=state;}
      if(method==='GetUpdateStatus') result={installed:'1.5.2',releases:[],error:''};
    }
    await route.fulfill({contentType:'application/json',body:JSON.stringify(result)});
  });
  await page.goto('/');
  const alert=page.getByRole('alert');
  await expect(alert).toHaveText(/Initial route error/);
  await expect(alert).toHaveCount(0, {timeout:3000});
  const firstReads=reads;
  await expect.poll(()=>reads).toBeGreaterThan(firstReads);
  await expect(alert).toHaveCount(0);
  state.routeSetupError='New route error';
  await expect(alert).toHaveText(/New route error/);
  const settings=page.getByRole('button',{name:'Настройки',exact:true});
  // Place the notice directly over a functional control and click it.
  // A capture listener alone cannot make a pointer-blocking overlay transparent.
  const hit=await settings.boundingBox();
  if(!hit) throw new Error('Settings button has no bounds');
  await alert.evaluate((element,rect)=>Object.assign((element as HTMLElement).style,{position:'fixed',left:rect.x+'px',top:rect.y+'px',width:rect.width+'px',height:rect.height+'px',bottom:'auto',right:'auto',margin:'0',padding:'0',zIndex:'10000'}),hit);
  await settings.click();
  await expect(page.getByRole('button',{name:'Закрыть настройки',exact:true})).toBeVisible();
  await expect(alert).toHaveCount(0);
  const nextReads=reads;
  await expect.poll(()=>reads).toBeGreaterThan(nextReads);
  await expect(alert).toHaveCount(0);
});

test('update catalog failures are dismissible and do not disable navigation', async ({page}) => {
  const cfg={version:7,activeNodeId:'',nodes:[],routing:{proxyMode:'global'},tun:{enabled:true},core:{autoStart:false},ui:{theme:'light',language:'ru'}};
  await page.route('**/wails/runtime',async route=>{
    const req=route.request().postDataJSON();let result:unknown=null;
    if(req.object===0){
      const method=req.args.methodName?.split('.').pop()||ids[req.args.methodID];
      const args=req.args.args||[];
      if(method==='GetConfig')result=cfg;
      if(method==='GetState')result={running:false,traffic:{recentBandwidth:[]},kernel:{},recentLogs:[]};
      if(method==='GetUpdateStatus')result={id:args[0],installed:'1.5.2',releases:[],error:args[1]?'Catalog is unavailable':'',previous:'',source:'official/repository'};
    }
    await route.fulfill({contentType:'application/json',body:JSON.stringify(result)});
  });
  await page.goto('/');
  await page.getByRole('button',{name:'Настройки',exact:true}).click();
  await page.getByRole('button',{name:'Обновление',exact:true}).click();
  const alert=page.getByRole('alert');
  await expect(alert).toHaveText(/Catalog is unavailable/);
  await expect(page.getByRole('heading',{name:'Не удалось проверить всё'})).toBeVisible();
  await page.getByRole('button',{name:'Назад',exact:true}).click();
  await expect(page.getByRole('button',{name:'Обновление',exact:true})).toBeVisible();
  await expect(alert).toHaveCount(0);
});
