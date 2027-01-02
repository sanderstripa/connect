use anyhow::{bail, Context, Result};
use serde::Deserialize;
use serde_json::{json, Value};
use sha2::{Digest,Sha256};
use std::{fs, io::Cursor, path::{Path,PathBuf}, process::{Child,Command,Stdio}, thread,time::{Duration,Instant}};
use std::os::windows::process::CommandExt;
use url::Url;

const API:&str="https://api.github.com/repos/XTLS/Xray-core/releases";
const CREATE_NO_WINDOW:u32=0x08000000;
const CREATE_NEW_PROCESS_GROUP:u32=0x00000200;
#[derive(Clone,Deserialize,Debug)]
pub struct Release { pub tag_name:String, pub draft:bool,pub prerelease:bool, assets:Vec<Asset> }
#[derive(Clone,Deserialize,Debug)]
struct Asset { name:String, browser_download_url:String,digest:Option<String>,size:u64 }

pub fn data_dir()->Result<PathBuf>{
    let p=PathBuf::from(std::env::var("LOCALAPPDATA")?).join("Connect-Rust-Test");
    fs::create_dir_all(&p)?; Ok(p)
}
fn client()->Result<reqwest::blocking::Client>{
    Ok(reqwest::blocking::Client::builder().user_agent("Connect-Rust-Test/0.1")
        .timeout(Duration::from_secs(120)).connect_timeout(Duration::from_secs(15)).build()?)
}
pub fn version(t:&str)->Result<semver::Version>{ Ok(semver::Version::parse(t.trim_start_matches('v'))?) }
pub fn latest(pre:bool)->Result<Release>{
    let c=client()?;
    let releases:Vec<Release>=c.get(format!("{API}?per_page=30")).send()?.error_for_status()?.json()?;
    releases.into_iter().filter(|r|!r.draft&&(pre||!r.prerelease)&&version(&r.tag_name).is_ok()
        &&r.assets.iter().any(|a|a.name=="Xray-windows-64.zip"))
        .max_by_key(|r|version(&r.tag_name).ok()).context("No suitable official Windows x64 release")
}
pub fn binary_version(dir:&Path)->Result<String>{
    let out=Command::new(dir.join("xray.exe")).arg("version").current_dir(dir).creation_flags(CREATE_NO_WINDOW).output()?;
    if !out.status.success(){bail!("Xray version command failed")}
    let s=String::from_utf8_lossy(&out.stdout);
    let v=s.split_whitespace().nth(1).context("Cannot read Xray version")?;
    version(v)?; Ok(format!("v{}",v.trim_start_matches('v')))
}
pub fn installed(root:&Path)->Result<PathBuf>{
    if let Ok(name)=fs::read_to_string(root.join("active.txt")){
        let name=name.trim(); version(name)?;
        let p=root.join("cores").join(name);
        if p.join("xray.exe").is_file() {return Ok(p)}
        bail!("Installed slot missing: {name}")
    }
    let p=std::env::current_exe()?.parent().context("No application folder")?.join("core");
    if p.join("xray.exe").is_file(){return Ok(p)}
    bail!("No Xray installed; check for updates")
}
pub fn install(root:&Path,r:&Release)->Result<PathBuf>{
    let ver=version(&r.tag_name)?;
    let tag=format!("v{ver}");
    if tag!=r.tag_name {bail!("Unexpected tag")}
    let a=r.assets.iter().find(|a|a.name=="Xray-windows-64.zip").context("Official asset missing")?;
    let expected=format!("https://github.com/XTLS/Xray-core/releases/download/{tag}/Xray-windows-64.zip");
    if a.browser_download_url!=expected || a.size>150_000_000 {bail!("Unexpected asset")}
    let digest=a.digest.as_deref().and_then(|d|d.strip_prefix("sha256:")).context("Official SHA-256 missing; refusing unchecked update")?;
    let bytes=client()?.get(&expected).send()?.error_for_status()?.bytes()?;
    if bytes.len() as u64!=a.size || format!("{:x}",Sha256::digest(&bytes))!=digest.to_ascii_lowercase(){bail!("Archive size or SHA-256 mismatch")}
    let slots=root.join("cores");fs::create_dir_all(&slots)?;
    let stage=slots.join(format!("{tag}.stage-{}",std::process::id()));
    fs::create_dir_all(&stage)?;
    let result=(||->Result<PathBuf>{
        let mut archive=zip::ZipArchive::new(Cursor::new(bytes))?;
        for name in ["xray.exe","wintun.dll","geoip.dat","geosite.dat","LICENSE","LICENSE-Wintun","README.md"]{
            match archive.by_name(name){
                Ok(mut entry)=>{if entry.size()>150_000_000{bail!("Oversized archive entry")}; let mut f=fs::File::create(stage.join(name))?;std::io::copy(&mut entry,&mut f)?;}
                Err(_) if name=="LICENSE"||name=="LICENSE-Wintun"||name=="README.md"=>{},
                Err(e)=>return Err(e.into())
            }
        }
        if binary_version(&stage)?!=tag {bail!("Binary version does not match release")}
        let dst=slots.join(&tag);
        if dst.exists(){
            // Never overwrite an existing executable, even when it is not running.
            for name in ["xray.exe","wintun.dll","geoip.dat","geosite.dat"]{
                if Sha256::digest(fs::read(dst.join(name))?)!=Sha256::digest(fs::read(stage.join(name))?){bail!("Existing slot differs; refusing overwrite")}
            }
        }else{fs::rename(&stage,&dst)?;}
        Ok(dst)
    })();
    let _=fs::remove_dir_all(&stage);result
}
pub fn activate(root:&Path,dir:&Path)->Result<()>{
    let tag=binary_version(dir)?;
    let tmp=root.join("active.tmp");
    fs::write(&tmp,tag)?;
    fs::rename(tmp,root.join("active.txt"))?;
    Ok(())
}
fn decoded(s:&str)->Result<String>{Ok(percent_encoding::percent_decode_str(s).decode_utf8()?.to_string())}
pub fn config(profile:&str,tun:bool)->Result<Value>{
    let raw=profile.trim();
    if raw.starts_with('{'){
        let c:Value=serde_json::from_str(raw)?;
        if !c.is_object() || !c["inbounds"].is_array() || !c["outbounds"].is_array(){bail!("Full Xray config needs inbounds and outbounds")}
        return Ok(c)
    }
    let u=Url::parse(raw)?;
    let host=u.host_str().context("Server missing")?;
    let port=u.port().context("Port missing")?;
    let q:std::collections::HashMap<String,String>=u.query_pairs().into_owned().collect();
    let get=|k:&str,d:&str|q.get(k).cloned().unwrap_or_else(||d.to_owned());
    let protocol=u.scheme();
    let settings=match protocol{
        "vless"=>json!({"address":host,"port":port,"id":decoded(u.username())?,"encryption":get("encryption","none"),"flow":get("flow","")}),
        "trojan"=>json!({"address":host,"port":port,"password":decoded(u.username())?}),
        _=>bail!("Use a VLESS/Trojan URL or a complete Xray JSON config")
    };
    if protocol=="vless" && u.username().is_empty(){bail!("Missing VLESS ID")}
    let net=get("type","tcp");let sec=get("security",if protocol=="trojan"{"tls"}else{"none"});
    let mut stream=json!({"network":net,"security":sec});
    match net.as_str(){
        "tcp"|"raw"=>{if get("headerType","none")=="http"{stream["tcpSettings"]=json!({"header":{"type":"http","request":{"path":[get("path","/")],"headers":{"Host":[get("host",host)]}}}})}},
        "ws"=>stream["wsSettings"]=json!({"path":get("path","/"),"headers":{"Host":get("host",host)}}),
        "grpc"=>stream["grpcSettings"]=json!({"serviceName":get("serviceName",""),"multiMode":get("mode","")=="multi","authority":get("authority","")}),
        "xhttp"|"splithttp"=>{
            let mut x=json!({"path":get("path","/"),"host":get("host",""),"mode":get("mode","auto")});
            // Preserve the full official XHTTP extra object (padding, obfuscation, xmux, downloadSettings, etc.).
            if let Some(raw)=q.get("extra").filter(|s|!s.is_empty()){
                let mut extra:Value=serde_json::from_str(raw).context("Invalid XHTTP extra JSON")?;
                if !extra.is_object(){bail!("XHTTP extra must be an object")}
                if !extra["xPaddingBytes"].is_string(){if let Some(v)=q.get("x_padding_bytes"){extra["xPaddingBytes"]=json!(v);}}
                x["extra"]=extra;
            }else if let Some(v)=q.get("x_padding_bytes").or_else(||q.get("xPaddingBytes")){x["xPaddingBytes"]=json!(v);}
            stream["xhttpSettings"]=x;
        },
        "httpupgrade"=>stream["httpupgradeSettings"]=json!({"path":get("path","/"),"host":get("host","")}),
        _=>bail!("Unsupported URL transport; import full Xray JSON")
    }
    match sec.as_str(){
        "none"=>{},
        "tls"=>{let mut tls=json!({"serverName":get("sni",host),"fingerprint":get("fp","chrome")});
            if let Some(alpn)=q.get("alpn"){tls["alpn"]=json!(alpn.split(',').collect::<Vec<_>>())} stream["tlsSettings"]=tls;},
        "reality"=>{let key=get("pbk","");if key.is_empty(){bail!("REALITY public key missing")}
            stream["realitySettings"]=json!({"serverName":get("sni",host),"fingerprint":get("fp","chrome"),"publicKey":key,"shortId":get("sid",""),"spiderX":get("spx","/")});
            if let Some(v)=q.get("mldsa65Verify").or_else(||q.get("pqv")){stream["realitySettings"]["mldsa65Verify"]=json!(v);}},
        _=>bail!("Unsupported security; use full Xray JSON")
    }
    let mut inbounds=vec![json!({"tag":"socks","listen":"127.0.0.1","port":19880,"protocol":"socks","settings":{"udp":true},"sniffing":{"enabled":true,"destOverride":["http","tls","quic"]}}),json!({"tag":"http","listen":"127.0.0.1","port":19881,"protocol":"http","settings":{},"sniffing":{"enabled":true,"destOverride":["http","tls"]}})];
    if tun {inbounds.push(json!({"tag":"tun","protocol":"tun","settings":{
        "name":"ConnectRustTest","mtu":1500,"gateway":["172.30.250.1/30","fd00:ca:fe::1/64"],
        "dns":["1.1.1.1","2606:4700:4700::1111"],
        "autoSystemRoutingTable":["0.0.0.0/0","::/0"],"autoOutboundsInterface":"auto",
        "autoSystemWfpBlockLeak":["dns","misconfigtun"]
    },"sniffing":{"enabled":true,"destOverride":["http","tls","quic"]}}));}
    Ok(json!({"log":{"loglevel":"info"},"inbounds":inbounds,"outbounds":[{"tag":"proxy","protocol":protocol,"settings":settings,"streamSettings":stream}]}))
}
pub fn validate(dir:&Path,path:&Path)->Result<()>{
    let o=Command::new(dir.join("xray.exe")).args(["run","-test","-config"]).arg(path).current_dir(dir).creation_flags(CREATE_NO_WINDOW).output()?;
    if !o.status.success(){bail!("Xray config rejected: {} {}",String::from_utf8_lossy(&o.stdout),String::from_utf8_lossy(&o.stderr))} Ok(())
}
pub struct Engine { child:Child }
impl Engine{
    pub fn start(dir:&Path,root:&Path,config:&Value)->Result<Self>{
        let p=root.join("runtime.json");fs::write(&p,serde_json::to_vec_pretty(config)?)?;validate(dir,&p)?;
        let log=fs::File::create(root.join("xray.log"))?;
        unsafe {
            use windows_sys::Win32::System::Console::{AllocConsole,GetConsoleWindow};
            use windows_sys::Win32::UI::WindowsAndMessaging::{ShowWindow,SW_HIDE};
            if GetConsoleWindow().is_null(){AllocConsole();let w=GetConsoleWindow();if !w.is_null(){ShowWindow(w,SW_HIDE);}}
        }
        let mut child=Command::new(dir.join("xray.exe")).args(["run","-config"]).arg(&p).current_dir(dir)
            .stdin(Stdio::null()).stdout(Stdio::from(log.try_clone()?)).stderr(Stdio::from(log))
            .creation_flags(CREATE_NEW_PROCESS_GROUP).spawn()?;
        thread::sleep(Duration::from_millis(1200));
        if let Some(status)=child.try_wait()?{bail!("Xray stopped: {status}. See xray.log")}
        Ok(Self{child})
    }
    pub fn alive(&mut self)->bool {matches!(self.child.try_wait(),Ok(None))}
    pub fn stop(&mut self){
        if !self.alive(){return}
        unsafe{windows_sys::Win32::System::Console::GenerateConsoleCtrlEvent(1,self.child.id());}
        let until=Instant::now()+Duration::from_secs(5);
        while Instant::now()<until{if !self.alive(){return} thread::sleep(Duration::from_millis(100));}
        let _=self.child.kill();let _=self.child.wait();
    }
}
impl Drop for Engine{fn drop(&mut self){self.stop();}}
#[cfg(test)]
mod tests{
    use super::*;
    #[test]fn vless(){let c=config("vless://00000000-0000-4000-8000-000000000001@example.com:443?security=reality&pbk=abc&sid=12&type=tcp&flow=xtls-rprx-vision",true).unwrap();assert_eq!(c["inbounds"][2]["protocol"],"tun");assert_eq!(c["outbounds"][0]["streamSettings"]["realitySettings"]["publicKey"],"abc");}
    #[test]fn xhttp_extra(){let c=config("vless://00000000-0000-4000-8000-000000000001@example.com:443?security=reality&pbk=abc&sid=12&type=xhttp&mode=stream-one&extra=%7B%22xPaddingBytes%22%3A%22100-1000%22%2C%22xPaddingObfsMode%22%3Atrue%7D",false).unwrap();let x=&c["outbounds"][0]["streamSettings"]["xhttpSettings"];assert_eq!(x["mode"],"stream-one");assert_eq!(x["extra"]["xPaddingBytes"],"100-1000");assert_eq!(x["extra"]["xPaddingObfsMode"],true);assert_eq!(c["inbounds"][1]["port"],19881);}
    #[test]fn bad(){assert!(config("http://example.com:1",false).is_err());}
}
