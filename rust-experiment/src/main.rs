#![cfg_attr(not(test),windows_subsystem = "windows")]
mod core;
use anyhow::{bail,Context,Result};
use eframe::egui;
use serde::{Deserialize,Serialize};
use std::{fs,path::{Path,PathBuf},sync::mpsc::{self,Receiver},thread};
#[derive(Serialize,Deserialize,Default)]
struct Settings { profile:String,tun:bool,pre:bool }
enum Work { Checked(Result<core::Release>), Downloaded(Result<PathBuf>) }
struct App {
    root:PathBuf, settings:Settings, engine:Option<core::Engine>, current:Option<PathBuf>,
    release:Option<core::Release>, job:Option<Receiver<Work>>, status:String, displayed_version:String
}
impl App{
    fn new(cc:&eframe::CreationContext<'_>)->Result<Self>{
        cc.egui_ctx.set_visuals(egui::Visuals::dark());
        let root=core::data_dir()?;
        let settings=fs::read(root.join("settings.json")).ok().and_then(|b|serde_json::from_slice(&b).ok()).unwrap_or(Settings{tun:true,..Default::default()});
        let current=core::installed(&root).ok();
        let displayed_version=current.as_ref().and_then(|p|core::binary_version(p).ok()).unwrap_or_else(||"не установлен".into());
        Ok(Self{root,settings,engine:None,current,release:None,job:None,status:"Готово".into(),displayed_version})
    }
    fn save_profile(&self)->Result<()> {fs::write(self.root.join("settings.json"),serde_json::to_vec_pretty(&self.settings)?)?;Ok(())}
    fn running(&mut self)->bool {self.engine.as_mut().map(|e|e.alive()).unwrap_or(false)}
    fn connect(&mut self)->Result<()>{
        self.save_profile()?;
        let dir=self.current.as_ref().context("Установите Xray")?;
        let c=core::config(&self.settings.profile,self.settings.tun)?;
        self.engine=Some(core::Engine::start(dir,&self.root,&c)?);
        self.status="Xray запущен".into();Ok(())
    }
    fn disconnect(&mut self){if let Some(mut e)=self.engine.take(){e.stop();}self.status="Отключено".into();}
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
        let running=self.running();if !running&&self.engine.is_some(){self.engine=None;self.status="Xray завершился. Проверьте xray.log".into();}
        let busy=self.job.is_some();
        egui::CentralPanel::default().show(ctx,|ui|{
            ui.add_space(12.);ui.heading(egui::RichText::new("C O N N E C T .").size(23.));ui.label("Rust • тестовая сборка 0.1.0");ui.add_space(16.);
            ui.horizontal(|ui|{ui.colored_label(if running{egui::Color32::from_rgb(146,205,178)}else{egui::Color32::GRAY},if running{"● Xray запущен"}else{"○ Отключено"});});
            ui.add_space(10.);
            if ui.add_enabled(!busy,egui::Button::new(if running{"Отключить"}else{"Подключить"}).min_size(egui::vec2(ui.available_width(),42.))).clicked(){
                if running{self.disconnect()}else if let Err(e)=self.connect(){self.status=format!("Ошибка подключения: {e:#}");}
            }
            ui.add_space(18.);ui.separator();ui.heading("Профиль");
            ui.label("VLESS / Trojan — ссылка или полный Xray JSON");
            ui.add_enabled(!running&&!busy,egui::TextEdit::multiline(&mut self.settings.profile).desired_rows(5).desired_width(f32::INFINITY).hint_text("vless://…"));
            ui.add_enabled(!running&&!busy,egui::Checkbox::new(&mut self.settings.tun,"TUN (запустите от администратора)"));
            ui.small("Без TUN: SOCKS 127.0.0.1:19880. Для JSON используются его собственные параметры.");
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
            ui.add_space(10.);ui.separator();ui.label(&self.status);
            ui.small(format!("Данные и журнал: {}",self.root.display()));
        });
        ctx.request_repaint_after(std::time::Duration::from_secs(2));
    }
}
fn smoke(dir:&Path)->Result<()>{
    use std::{io::{Read,Write},net::{TcpListener,TcpStream},time::Duration};
    let root=core::data_dir()?;
    let v=core::binary_version(dir)?;
    let c=core::config("vless://00000000-0000-4000-8000-000000000001@example.com:443?security=tls&type=tcp&sni=example.com",true)?;
    let p=root.join("tun-check.json");fs::write(&p,serde_json::to_vec(&c)?)?;core::validate(dir,&p)?;
    let listener=TcpListener::bind("127.0.0.1:0")?;let port=listener.local_addr()?.port();
    thread::spawn(move||{if let Ok((mut s,_))=listener.accept(){let mut b=[0;4];if s.read_exact(&mut b).is_ok(){let _=s.write_all(&b);}}});
    let c=serde_json::json!({"inbounds":[{"listen":"127.0.0.1","port":19880,"protocol":"socks","settings":{"udp":true}}],"outbounds":[{"protocol":"freedom"}]});
    let mut engine=core::Engine::start(dir,&root,&c)?;
    let mut s=TcpStream::connect("127.0.0.1:19880")?;s.set_read_timeout(Some(Duration::from_secs(5)))?;
    s.write_all(&[5,1,0])?;let mut response=[0;2];s.read_exact(&mut response)?;if response!=[5,0]{bail!("SOCKS handshake failed")}
    let [a,b]=port.to_be_bytes();s.write_all(&[5,1,0,1,127,0,0,1,a,b])?;let mut reply=[0;10];s.read_exact(&mut reply)?;if reply[1]!=0{bail!("SOCKS connect failed")}
    s.write_all(b"PING")?;let mut echo=[0;4];s.read_exact(&mut echo)?;if &echo!=b"PING"{bail!("SOCKS data forwarding failed")}
    engine.stop();
    let release=core::latest(false)?;let installed=core::install(&root,&release)?;core::activate(&root,&installed)?;
    if core::binary_version(&core::installed(&root)?)?!=release.tag_name{bail!("Official update activation failed")}
    core::validate(&installed,&p)?;
    fs::write(root.join("smoke-result.txt"),format!("PASS {v}: TUN config validation; live SOCKS echo; process stop; direct official update and activation {}",release.tag_name))?;Ok(())
}
fn main()->Result<()>{
    let args:Vec<_>=std::env::args().collect();
    if args.get(1).map(String::as_str)==Some("--self-test"){let result=smoke(Path::new(args.get(2).context("Core directory required")?));if let Err(e)=&result{if let Ok(root)=core::data_dir(){let _=fs::write(root.join("smoke-error.txt"),format!("{e:#}"));}}return result}
    let options=eframe::NativeOptions{viewport:egui::ViewportBuilder::default().with_inner_size([440.,660.]).with_min_inner_size([400.,600.]),..Default::default()};
    eframe::run_native("Connect VPN — Rust Test",options,Box::new(|cc|Ok(Box::new(App::new(cc)?)))).map_err(|e|anyhow::anyhow!("{e}"))
}
