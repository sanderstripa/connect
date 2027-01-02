use anyhow::{Context,Result};
use serde::{Deserialize,Serialize};
use std::{fs,path::{Path,PathBuf}};
use winreg::{enums::*,RegKey};
const OWN_SERVER:&str="http=127.0.0.1:19881;https=127.0.0.1:19881";
const KEY:&str=r"Software\Microsoft\Windows\CurrentVersion\Internet Settings";
#[derive(Serialize,Deserialize)]
struct Snapshot { enable:Option<u32>, server:Option<String>, override_value:Option<String> }
fn key()->Result<RegKey>{Ok(RegKey::predef(HKEY_CURRENT_USER).open_subkey_with_flags(KEY,KEY_READ|KEY_WRITE)?)}
fn refresh(){
    unsafe {
        use windows_sys::Win32::Networking::WinInet::InternetSetOptionW;
        InternetSetOptionW(std::ptr::null_mut(),39,std::ptr::null_mut(),0);
        InternetSetOptionW(std::ptr::null_mut(),37,std::ptr::null_mut(),0);
    }
}
fn restore_value<T:winreg::types::ToRegValue>(key:&RegKey,name:&str,v:Option<T>)->Result<()>{
    match v{Some(v)=>key.set_value(name,&v)?,None=>match key.delete_value(name){Ok(())=>{},Err(e) if e.kind()==std::io::ErrorKind::NotFound=>{},Err(e)=>return Err(e.into())}}
    Ok(())
}
pub struct SystemProxy { journal:PathBuf }
impl SystemProxy {
    pub fn recover(root:&Path)->Result<()>{
        let journal=root.join("proxy-restore.json");if !journal.exists(){return Ok(())}
        let old:Snapshot=serde_json::from_slice(&fs::read(&journal)?)?;
        let k=key()?;
        // Do not touch settings changed independently by the user or another app.
        if k.get_value::<String,_>("ProxyServer").ok().as_deref()==Some(OWN_SERVER){
            restore_value(&k,"ProxyEnable",old.enable)?;
            restore_value(&k,"ProxyOverride",old.override_value)?;
            restore_value(&k,"ProxyServer",old.server)?;
            refresh();
        }
        fs::remove_file(journal)?;Ok(())
    }
    pub fn enable(root:&Path)->Result<Self>{
        Self::recover(root)?;
        let k=key()?;
        let old=Snapshot{enable:k.get_value("ProxyEnable").ok(),server:k.get_value("ProxyServer").ok(),override_value:k.get_value("ProxyOverride").ok()};
        let journal=root.join("proxy-restore.json");
        fs::write(&journal,serde_json::to_vec(&old)?)?;
        let guard=Self{journal};
        // Write the marker first so even a partial error is recoverable.
        k.set_value("ProxyServer",&OWN_SERVER).context("Set Windows proxy address")?;
        k.set_value("ProxyOverride",&"<local>")?;
        k.set_value("ProxyEnable",&1u32)?;
        refresh();
        Ok(guard)
    }
    pub fn restore(&self)->Result<()>{Self::recover(self.journal.parent().context("Proxy journal directory")?)}
}
impl Drop for SystemProxy{fn drop(&mut self){let _=self.restore();}}
