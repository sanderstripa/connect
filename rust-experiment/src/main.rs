#![cfg_attr(not(test),windows_subsystem = "windows")]
mod core;
mod proxy;
use std::os::windows::fs::OpenOptionsExt;
use anyhow::{bail,Context,Result};
use eframe::egui;
use serde::{Deserialize,Serialize};
use std::{fs,path::{Path,PathBuf},sync::mpsc::{self,Receiver},thread};
#[derive(Serialize,Deserialize,Default)]
struct Settings { profile:String,tun:bool,pre:bool }
enum Work { Checked(Result<core::Release>), Downloaded(Result<PathBuf>) }
struct App {
    root:PathBuf, settings:Settings, engine:Option<core::Engine>, current:Option<PathBuf>, system_proxy:Option<proxy::SystemProxy>, _lock:fs::File, probe:Option<Receiver<Result<()>>>,
    release:Option<core::Release>, job:Option<Receiver<Work>>, status:String, displayed_version:String
}
impl App{
    fn new(cc:&eframe::CreationContext<'_>)->Result<Self>{
        cc.egui_ctx.set_visuals(egui::Visuals::dark());
        let root=core::data_dir()?;
        let lock=fs::OpenOptions::new().create(true).write(true).share_mode(0).open(root.join("instance.lock")).context("Connect Rust Test is already running")?;
        proxy::SystemProxy::recover(&root)?;
        let settings=fs::read(root.join("settings.json")).ok().and_then(|b|serde_json::from_slice(&b).ok()).unwrap_or(Settings{tun:true,..Default::default()});
        let current=core::installed(&root).ok();
        let displayed_version=current.as_ref().and_then(|p|core::binary_version(p).ok()).unwrap_or_else(||"не установлен".into());
        Ok(Self{root,settings,engine:None,current,system_proxy:None,_lock:lock,probe:None,release:None,job:None,status:"Готово".into(),displayed_version})
    }
    fn save_profile(&self)->Result<()> {fs::write(self.root.join("settings.json"),serde_json::to_vec_pretty(&self.settings)?)?;Ok(())}
    fn running(&mut self)->bool {self.engine.as_mut().map(|e|e.alive()).unwrap_or(false)}
    fn connect(&mut self)->Result<()>{
        self.save_profile()?;
        let dir=self.current.as_ref().context("Установите Xray")?;
        let c=core::config(&self.settings.profile,self.settings.tun)?;
        let generated=!self.settings.profile.trim_start().starts_with('{');
        let mut engine=core::Engine::start(dir,&self.root,&c)?;
        if generated&&!self.settings.tun {
            if let Err(e)=std::net::TcpStream::connect_timeout(&"127.0.0.1:19881".parse()?,std::time::Duration::from_secs(2)){engine.stop();return Err(e.into())}
            match proxy::SystemProxy::enable(&self.root){Ok(p)=>self.system_proxy=Some(p),Err(e)=>{engine.stop();return Err(e)}}
        }
        self.engine=Some(engine);
        self.status=if generated{"Xray запущен. Проверка доступа через ядро…".into()}else{"Xray запущен с пользовательским JSON".into()};
        if generated{let (tx,rx)=mpsc::channel();self.probe=Some(rx);thread::spawn(move||{let _=tx.send(probe_connection());});}
        Ok(())
    }
    fn disconnect(&mut self){self.probe=None;let restore=self.system_proxy.take().map(|p|p.restore());if let Some(mut e)=self.engine.take(){e.stop();}self.status=match restore{Some(Err(e))=>format!("Ошибка восстановления системного прокси: {e:#}"),_=>"Отключено".into()};}
    fn check(&mut self,ctx:egui::Context){let (tx,rx)=mpsc::channel();self.job=Some(rx);self.status="Проверка GitHub…".into();let pre=self.settings.pre;thread::spawn(move||{let _=tx.send(Work::Checked(core::latest(pre)));ctx.request_repaint();});}
    fn download(&mut self,ctx:egui::Context){if let Some(r)=self.release.clone(){let (tx,rx)=mpsc::channel();self.job=Some(rx);self.status="Загрузка оригинального Xray…".into();let root=self.root.clone();thread::spawn(move||{let _=tx.send(Work::Downloaded(core::install(&root,&r)));ctx.request_repaint();});}}
    fn apply(&mut self,new:PathBuf)->Result<()>{
        let old=self.current.clone();let was_active=self.running();
        if !self.settings.profile.trim().is_empty(){
            let c=core::config(&self.settings.profile,self.settings.tun)?;
            let p=self.root.join("update-check.json");fs::write(&p,serde_json::to_vec(&c)?)?;
            let result=core::validate(&new,&p);let _=fs::remove_file(p);result?;
        }
        self.disconnect();self.current=Some(new.clone());
        let result=(||->Result<()>{if was_active{self.connect()?;}core::activate(&self.root,&new)?;Ok(())})();
        if let Err(e)=result {self.disconnect();self.current=old;if was_active{if let Err(re)=self.connect(){bail!("Update failed: {e}; reconnect failed: {re}")}}return Err(e)}
        self.displayed_version=core::binary_version(&new)?;self.status=format!("Установлен Xray {}",self.displayed_version);self.release=None;Ok(())
    }
}
impl eframe::App for App{
    fn update(&mut self,ctx:&egui::Context,_:&mut eframe::Frame){
        if let Some(rx)=&self.job{match rx.try_recv(){
            Ok(w)=>{self.job=None;match w{
                Work::Checked(Ok(r))=>{self.status=format!("Найден официальный Xray {}",r.tag_name);self.release=Some(r);},
                Work::Checked(Err(e))|Work::Downloaded(Err(e))=>self.status=format!("Ошибка: {e:#}"),
                Work::Downloaded(Ok(p))=>if let Err(e)=self.apply(p){self.status=format!("Ошибка обновления: {e:#}")}
            }},
            Err(mpsc::TryRecvError::Disconnected)=>{self.job=None;self.status="Задача прервана".into();},
            Err(mpsc::TryRecvError::Empty)=>{}
        }}
        let running=self.running();if !running&&self.engine.is_some(){self.disconnect();self.status="Xray завершился. Проверьте xray.log".into();}
        if let Some(rx)=&self.probe{match rx.try_recv(){
            Ok(result)=>{self.probe=None;self.status=match result{Ok(())=>"Доступ через Xray подтверждён".into(),Err(e)=>format!("Xray запущен, но проверка доступа не прошла: {e:#}. См. xray.log")};},
            Err(mpsc::TryRecvError::Disconnected)=>{self.probe=None;},Err(mpsc::TryRecvError::Empty)=>{}
        }}
        let busy=self.job.is_some();
        egui::CentralPanel::default().show(ctx,|ui|{egui::ScrollArea::vertical().auto_shrink([false,false]).show(ui,|ui|{
            ui.add_space(12.);ui.heading(egui::RichText::new("C O N N E C T .").size(23.));ui.label("Rust • тестовая сборка 0.1.1");ui.add_space(16.);
            ui.horizontal(|ui|{ui.colored_label(if running{egui::Color32::from_rgb(146,205,178)}else{egui::Color32::GRAY},if running{"● Xray запущен"}else{"○ Отключено"});});
            ui.add_space(10.);
            if ui.add_enabled(!busy,egui::Button::new(if running{"Отключить"}else{"Подключить"}).min_size(egui::vec2(ui.available_width(),42.))).clicked(){
                if running{self.disconnect()}else if let Err(e)=self.connect(){self.status=format!("Ошибка подключения: {e:#}");}
            }
            ui.add_space(18.);ui.separator();ui.heading("Профиль");
            ui.label("VLESS / Trojan — ссылка или полный Xray JSON");
            let width=ui.available_width().max(100.);
            ui.add_enabled(!running&&!busy,egui::TextEdit::singleline(&mut self.settings.profile).desired_width(width).clip_text(true).hint_text("Вставьте ссылку или компактный JSON"));
            ui.small(format!("Длина профиля: {} символов",self.settings.profile.chars().count()));
            ui.add_enabled(!running&&!busy,egui::Checkbox::new(&mut self.settings.tun,"TUN (запустите от администратора)"));
            ui.small("Без TUN: системный прокси Windows. Для JSON используются его собственные параметры.");
            if ui.button("Сохранить профиль").clicked(){self.status=match self.save_profile(){Ok(())=>"Профиль сохранён".into(),Err(e)=>format!("Ошибка: {e:#}")};}
            ui.add_space(12.);ui.separator();ui.heading("Обновления Xray");
            let current=self.displayed_version.clone();
            ui.label(format!("Установлен: {current}"));
            ui.add_enabled(!busy,egui::Checkbox::new(&mut self.settings.pre,"Предварительные выпуски"));
            if ui.add_enabled(!busy,egui::Button::new("Проверить обновления")).clicked(){self.check(ctx.clone());}
            if let Some(r)=&self.release{
                let target=r.tag_name.clone();let newer=core::version(&target).ok().zip(core::version(&current).ok()).map(|(a,b)|a>b).unwrap_or(true);
                ui.label(format!("Доступен: {target}"));
                if ui.add_enabled(!busy&&newer,egui::Button::new("Обновить Xray")).clicked(){self.download(ctx.clone());}
            }
            if busy{ui.spinner();}
            ui.add_space(10.);ui.separator();ui.add(egui::Label::new(&self.status).wrap());
            ui.add(egui::Label::new(format!("Данные и журнал: {}",self.root.display())).wrap());
        });});
        ctx.request_repaint_after(std::time::Duration::from_secs(2));
    }
}
impl Drop for App{fn drop(&mut self){self.disconnect();}}
fn probe_connection()->Result<()>{
    let client=reqwest::blocking::Client::builder().proxy(reqwest::Proxy::all("http://127.0.0.1:19881")?).timeout(std::time::Duration::from_secs(8)).build()?;
    for endpoint in ["https://www.gstatic.com/generate_204","https://www.cloudflare.com/cdn-cgi/trace"]{
        if let Ok(resp)=client.get(endpoint).send(){if resp.status().is_success(){return Ok(())}}
    }
    bail!("Нет подтверждённого HTTPS-ответа")
}
fn smoke(dir:&Path)->Result<()>{
    use std::{io::{Read,Write},net::{TcpListener,TcpStream},time::Duration};
    let root=core::data_dir()?;
    let v=core::binary_version(dir)?;
    let c=core::config("vless://00000000-0000-4000-8000-000000000001@example.com:443?security=tls&type=xhttp&mode=stream-one&sni=example.com&extra=%7B%22xPaddingBytes%22%3A%22100-1000%22%2C%22xPaddingObfsMode%22%3Atrue%7D",true)?;
    let p=root.join("tun-check.json");fs::write(&p,serde_json::to_vec(&c)?)?;core::validate(dir,&p)?;
    let listener=TcpListener::bind("127.0.0.1:0")?;let port=listener.local_addr()?.port();
    thread::spawn(move||{if let Ok((mut s,_))=listener.accept(){let mut b=[0;4];if s.read_exact(&mut b).is_ok(){let _=s.write_all(&b);}}});
    let server_dir=root.join("local-server");fs::create_dir_all(&server_dir)?;
    let free=TcpListener::bind("127.0.0.1:0")?;let server_port=free.local_addr()?.port();drop(free);
    let server_config=serde_json::json!({"inbounds":[{"listen":"127.0.0.1","port":server_port,"protocol":"vless","settings":{"clients":[{"id":"00000000-0000-4000-8000-000000000001"}],"decryption":"none"},"streamSettings":{"network":"xhttp","xhttpSettings":{"path":"/test","mode":"stream-one","extra":{"xPaddingBytes":"100-1000","xPaddingObfsMode":true}}}}],"outbounds":[{"protocol":"freedom"}]});
    let mut server=core::Engine::start(dir,&server_dir,&server_config)?;
    let profile=format!("vless://00000000-0000-4000-8000-000000000001@127.0.0.1:{server_port}?security=none&type=xhttp&path=%2Ftest&mode=stream-one&extra=%7B%22xPaddingBytes%22%3A%22100-1000%22%2C%22xPaddingObfsMode%22%3Atrue%7D");
    let c=core::config(&profile,false)?;
    let mut engine=core::Engine::start(dir,&root,&c)?;
    let mut s=TcpStream::connect("127.0.0.1:19880")?;s.set_read_timeout(Some(Duration::from_secs(5)))?;
    s.write_all(&[5,1,0])?;let mut response=[0;2];s.read_exact(&mut response)?;if response!=[5,0]{bail!("SOCKS handshake failed")}
    let [a,b]=port.to_be_bytes();s.write_all(&[5,1,0,1,127,0,0,1,a,b])?;let mut reply=[0;10];s.read_exact(&mut reply)?;if reply[1]!=0{bail!("SOCKS connect failed")}
    s.write_all(b"PING")?;let mut echo=[0;4];s.read_exact(&mut echo)?;if &echo!=b"PING"{bail!("SOCKS data forwarding failed")}
    let http=TcpListener::bind("127.0.0.1:0")?;let http_port=http.local_addr()?.port();
    thread::spawn(move||{if let Ok((mut s,_))=http.accept(){let mut b=[0;4096];let _=s.read(&mut b);let _=s.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 4\r\nConnection: close\r\n\r\nPONG");}});
    let client=reqwest::blocking::Client::builder().proxy(reqwest::Proxy::all("http://127.0.0.1:19881")?).timeout(Duration::from_secs(10)).build()?;
    if client.get(format!("http://127.0.0.1:{http_port}/")).send()?.text()?!="PONG"{bail!("HTTP proxy data forwarding failed")}
    let k=winreg::RegKey::predef(winreg::enums::HKEY_CURRENT_USER).open_subkey("Software\\Microsoft\\Windows\\CurrentVersion\\Internet Settings")?;
    let before=k.get_value::<u32,_>("ProxyEnable").ok();let before_server=k.get_value::<String,_>("ProxyServer").ok();
    {let g=proxy::SystemProxy::enable(&root)?;if k.get_value::<u32,_>("ProxyEnable")?!=1{bail!("Windows proxy not enabled")}g.restore()?;}
    if k.get_value::<u32,_>("ProxyEnable").ok()!=before||k.get_value::<String,_>("ProxyServer").ok()!=before_server{bail!("Windows proxy not restored")}
    engine.stop();server.stop();
    let release=core::latest(false)?;let installed=core::install(&root,&release)?;core::activate(&root,&installed)?;
    if core::binary_version(&core::installed(&root)?)?!=release.tag_name{bail!("Official update activation failed")}
    core::validate(&installed,&p)?;
    fs::write(root.join("smoke-result.txt"),format!("PASS {v}: TUN config validation; live VLESS XHTTP SOCKS echo and HTTP forwarding; Windows proxy apply/restore; process stop; direct official update and activation {}",release.tag_name))?;Ok(())
}
fn main()->Result<()>{
    let args:Vec<_>=std::env::args().collect();
    if args.get(1).map(String::as_str)==Some("--self-test"){let result=smoke(Path::new(args.get(2).context("Core directory required")?));if let Err(e)=&result{if let Ok(root)=core::data_dir(){let _=fs::write(root.join("smoke-error.txt"),format!("{e:#}"));}}return result}
    let options=eframe::NativeOptions{viewport:egui::ViewportBuilder::default().with_inner_size([440.,660.]).with_min_inner_size([400.,600.]),..Default::default()};
    eframe::run_native("Connect VPN — Rust Test",options,Box::new(|cc|Ok(Box::new(App::new(cc)?)))).map_err(|e|anyhow::anyhow!("{e}"))
}
