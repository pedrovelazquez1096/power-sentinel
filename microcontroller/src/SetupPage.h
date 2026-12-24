#pragma once
#include <pgmspace.h>

// Captive-portal setup page: one self-contained document, no external resources.
// Network names are always inserted with textContent (never innerHTML), so an SSID cannot inject markup.
static const char kSetupPage[] PROGMEM = R"HTML(<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Power Sentinel setup</title>
<style>
:root{--bg:#f3f3f3;--card:#fff;--fg:#1b1b1b;--mut:#6b6b6b;--bd:#e0e0e0;--hov:#f6f6f6;--acc:#c98a14;--accfg:#fff;--err:#b3261e;--ok:#2e7d32}
@media(prefers-color-scheme:dark){:root{--bg:#202020;--card:#2b2b2b;--fg:#f2f2f2;--mut:#a0a0a0;--bd:#3d3d3d;--hov:#333;--acc:#e0a53a;--accfg:#1b1b1b;--err:#f2958f;--ok:#81c784}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.4 "Segoe UI Variable","Segoe UI",system-ui,-apple-system,Roboto,sans-serif}
main{max-width:460px;margin:0 auto;padding:20px 16px 32px}
header{display:flex;align-items:center;gap:10px;margin:4px 0 16px}
header svg{width:28px;height:28px;stroke:var(--acc);fill:none;stroke-width:1.8;stroke-linecap:round}
h1{font-size:20px;font-weight:600;margin:0}
.card{background:var(--card);border:1px solid var(--bd);border-radius:8px;padding:14px}
.top{display:flex;align-items:center;justify-content:space-between;gap:8px;margin-bottom:8px}
h2{font-size:14px;font-weight:600;margin:0}
button{font:inherit;color:inherit;cursor:pointer}
.btn{border:1px solid var(--bd);background:var(--card);border-radius:6px;padding:7px 14px}
.btn:hover{background:var(--hov)}
.btn.pri{background:var(--acc);border-color:var(--acc);color:var(--accfg);font-weight:600;width:100%;padding:10px 14px}
.btn.pri:hover{filter:brightness(1.06)}
.btn:disabled{opacity:.5;cursor:default}
ul{list-style:none;margin:0;padding:0}
li button{display:flex;align-items:center;gap:10px;width:100%;text-align:left;background:none;border:1px solid transparent;border-radius:6px;padding:9px 8px}
li button:hover{background:var(--hov)}
li button[aria-pressed=true]{border-color:var(--acc);background:var(--hov)}
.nm{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.lock{width:14px;height:14px;stroke:var(--mut);fill:none;stroke-width:1.8;flex:none}
.sp{width:14px;flex:none}
.bars{display:flex;align-items:flex-end;gap:2px;height:14px;flex:none}
.bars i{width:3px;background:var(--bd);border-radius:1px}
.bars i.on{background:var(--fg)}
.dbm{color:var(--mut);font-size:12px;min-width:52px;text-align:right}
.empty{color:var(--mut);padding:10px 8px}
#form{margin-top:12px;padding-top:12px;border-top:1px solid var(--bd)}
label{display:block;font-size:13px;color:var(--mut);margin-bottom:4px}
input{width:100%;font:inherit;color:inherit;background:var(--card);border:1px solid var(--bd);border-radius:6px;padding:9px 10px;margin-bottom:12px}
input:focus,button:focus-visible{outline:2px solid var(--acc);outline-offset:1px}
.row{display:flex;align-items:center;gap:8px;font-size:13px;color:var(--mut);margin:-4px 0 12px}
.row input{width:auto;margin:0}
.hint{font-size:12px;color:var(--mut);margin:-8px 0 12px}
.ferr{font-size:13px;color:var(--err);margin:-8px 0 12px}
#msg{margin-top:12px;min-height:20px;font-size:14px}
#msg.err{color:var(--err)}#msg.ok{color:var(--ok)}
.spin{display:inline-block;width:16px;height:16px;vertical-align:-3px;margin-right:8px;border:2px solid var(--bd);border-top-color:var(--acc);border-radius:50%;animation:r .8s linear infinite}
@keyframes r{to{transform:rotate(360deg)}}
@media(prefers-reduced-motion:reduce){.spin{animation-duration:2.4s}}
[hidden]{display:none!important}
</style></head><body><main>
<header><svg viewBox="0 0 32 32" aria-hidden="true"><path stroke-linejoin="round" d="M18 3L7 18h8l-2 11 11-15h-8z"/></svg><h1>Power Sentinel</h1></header>
<section class="card" id="card">
<div class="top"><h2>Choose your home Wi-Fi</h2><button class="btn" id="rescan" type="button">Rescan</button></div>
<ul id="list"></ul>
<div id="form" hidden>
<div id="pwbox"><label for="pw">Password for <b id="sel"></b></label>
<input id="pw" type="password" maxlength="64" autocomplete="off" autocapitalize="off" spellcheck="false">
<div class="row"><input id="show" type="checkbox"><label for="show" style="margin:0">Show password</label></div></div>
<label for="be">Backend address</label>
<input id="be" type="url" maxlength="128" placeholder="http://192.168.1.20:8080" autocomplete="off" autocapitalize="off" spellcheck="false" aria-describedby="behint">
<div class="ferr" id="beerr" role="alert" hidden>Check the backend address</div>
<div class="hint" id="behint">Use the server's IP address</div>
<button class="btn pri" id="go" type="button">Connect</button>
</div>
<div id="msg" role="status" aria-live="polite"></div>
</section>
</main>
<script>
(function(){
var $=function(i){return document.getElementById(i)};
var list=$("list"),form=$("form"),msg=$("msg"),go=$("go"),rescan=$("rescan"),pw=$("pw"),be=$("be"),beerr=$("beerr");
var sel=null,busy=false,gen=0,nets=[];
function sleep(ms){return new Promise(function(r){setTimeout(r,ms)})}
/* fetch with a hard timeout (the board can vanish mid-request while it switches channel) */
async function call(url,opt,ms){
  var c=window.AbortController?new AbortController():null,t=c?setTimeout(function(){c.abort()},ms||3000):0;
  try{
    opt=opt||{};opt.cache="no-store";if(c)opt.signal=c.signal;
    var r=await fetch(url,opt),j=null;
    try{j=await r.json()}catch(e){}
    return {s:r.status,j:j};
  }finally{clearTimeout(t)}
}
function say(t,cls,spin){
  msg.className=cls||"";msg.textContent="";
  if(spin){var s=document.createElement("span");s.className="spin";msg.appendChild(s)}
  msg.appendChild(document.createTextNode(t));
}
function bars(rssi){return rssi>=-55?4:rssi>=-67?3:rssi>=-78?2:1}
function svgLock(){
  var n="http://www.w3.org/2000/svg",s=document.createElementNS(n,"svg");
  s.setAttribute("viewBox","0 0 16 16");s.setAttribute("class","lock");s.setAttribute("aria-label","Secured");
  var r=document.createElementNS(n,"rect");r.setAttribute("x","3");r.setAttribute("y","7");r.setAttribute("width","10");r.setAttribute("height","7");r.setAttribute("rx","1.5");
  var p=document.createElementNS(n,"path");p.setAttribute("d","M5 7V5a3 3 0 0 1 6 0v2");
  s.appendChild(r);s.appendChild(p);return s;
}
function render(){
  list.textContent="";
  if(!nets.length){var e=document.createElement("li");e.className="empty";e.textContent="No networks found. Try Rescan.";list.appendChild(e);return}
  nets.forEach(function(n){
    var li=document.createElement("li"),b=document.createElement("button");
    b.type="button";b.setAttribute("aria-pressed",sel&&sel.ssid===n.ssid?"true":"false");
    if(n.secure)b.appendChild(svgLock());else{var sp=document.createElement("span");sp.className="sp";b.appendChild(sp)}
    var nm=document.createElement("span");nm.className="nm";nm.textContent=n.ssid;b.appendChild(nm);
    var bs=document.createElement("span");bs.className="bars";bs.setAttribute("aria-hidden","true");
    for(var i=1;i<=4;i++){var t=document.createElement("i");t.style.height=(3+i*3)+"px";if(i<=bars(n.rssi))t.className="on";bs.appendChild(t)}
    b.appendChild(bs);
    var d=document.createElement("span");d.className="dbm";d.textContent=n.rssi+" dBm";b.appendChild(d);
    b.onclick=function(){if(busy)return;pick(n)};
    li.appendChild(b);list.appendChild(li);
  });
}
function pick(n){
  sel=n;$("sel").textContent=n.ssid;$("pwbox").hidden=!n.secure;pw.value="";pw.removeAttribute("aria-invalid");
  form.hidden=false;say("");beBad(false);render();
  if(n.secure)pw.focus();else be.focus();
}
function setBusy(b){busy=b;go.disabled=b;rescan.disabled=b;pw.disabled=b;be.disabled=b}
/* the inline error next to the backend address field (shown for a 400 from /api/connect) */
function beBad(on){
  beerr.hidden=!on;be.setAttribute("aria-describedby",on?"beerr behint":"behint");
  if(on)be.setAttribute("aria-invalid","true");else be.removeAttribute("aria-invalid");
}
/* keep=true leaves the message area alone (used when a result is already shown there) */
async function scan(refresh,keep){
  var my=++gen;setBusy(true);if(!keep)say("Scanning for networks...","",true);
  var url="/api/scan"+(refresh?"?refresh=1":"");
  for(var tries=0;tries<40;tries++){
    try{
      var x=await call(url,null,4000);
      if(x.s===200&&x.j){
        if(my!==gen)return;
        nets=x.j.networks||[];
        if(sel&&!nets.some(function(n){return n.ssid===sel.ssid})){sel=null;form.hidden=true}
        render();setBusy(false);if(!keep)say("");return;
      }
    }catch(e){}
    url="/api/scan";await sleep(1000);
  }
  setBusy(false);say("Couldn't scan for networks. Try Rescan.","err");
}
var FAIL={"wrong-password":"Wrong password.","not-found":"Network not found.","timeout":"Couldn't connect in time."};
function pwOk(p){
  var n=window.TextEncoder?new TextEncoder().encode(p).length:p.length;
  return (n>=8&&n<=63)||(n===64&&/^[0-9a-fA-F]+$/.test(p));
}
function showDone(ssid){
  form.hidden=true;list.textContent="";rescan.hidden=true;setBusy(true);
  say(ssid?"Connected to "+ssid+". You can close this page.":"Connected. You can close this page.","ok");
}
function showFail(reason){say((FAIL[reason]||FAIL.timeout)+" Try again.","err")}
/* Polls the board until the attempt has a result. Also used to resume after a reload. */
async function watch(ssid){
  setBusy(true);say(ssid?"Connecting to "+ssid+"...":"Connecting...","",true);
  var lost=0;
  for(;;){
    var j=null;
    try{j=(await call("/api/connect/status")).j;lost=0}
    catch(e){
      /* The board may briefly switch Wi-Fi channel; keep trying for a while. */
      if(++lost>12){
        setBusy(false);
        say("Lost contact with the board. It may already have connected: if the PowerSentinel-… network has disappeared, setup succeeded. Otherwise rejoin it and try again.","err");
        return;
      }
      await sleep(1000);continue;
    }
    if(j){
      if(j.status==="connected"){showDone(j.ssid||ssid);return}
      if(j.status==="failed"){
        setBusy(false);showFail(j.reason);
        if(!nets.length)scan(false,true);else pw.focus();
        return;
      }
      if(j.status==="idle"){setBusy(false);say("Couldn't start the connection. Try again.","err");return}
    }
    await sleep(1000);
  }
}
async function connect(){
  if(!sel||busy)return;
  var ssid=sel.ssid,p=sel.secure?pw.value:"";
  if(sel.secure&&!pwOk(p)){
    say("Password must be 8 to 63 characters, or 64 hex digits.","err");
    pw.setAttribute("aria-invalid","true");pw.focus();return;
  }
  pw.removeAttribute("aria-invalid");
  var backend=be.value.trim();
  if(!backend){say("");beBad(true);be.focus();return}
  beBad(false);
  setBusy(true);say("Connecting to "+ssid+"...","",true);
  try{
    var x=await call("/api/connect",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({ssid:ssid,password:p,backend:backend})},5000);
    /* 400: the board refused the request before trying the Wi-Fi; the backend address is the only
       field the page cannot check itself. No attempt was started, so there is nothing to poll. */
    if(x.s===400){setBusy(false);say("");beBad(true);be.focus();return}
    if(x.s!==202&&x.s!==409){setBusy(false);say("Couldn't start the connection. Try again.","err");return}
  }catch(e){/* the board may have got it and switched channel: the status poll below tells */}
  watch(ssid);
}
/* A fresh page first asks the board what happened to any earlier attempt (the phone may have
   dropped and reopened the portal while the board changed channel). */
async function init(){
  for(var i=0;i<3;i++){
    try{
      var j=(await call("/api/connect/status")).j;
      if(j&&j.status==="connecting"){watch(j.ssid||"");return}
      if(j&&j.status==="connected"){showDone(j.ssid||"");return}
      if(j&&j.status==="failed"){showFail(j.reason);scan(false,true);return}
      break;
    }catch(e){await sleep(700)}
  }
  scan(false);
}
go.onclick=connect;
pw.onkeydown=function(e){if(e.key==="Enter")connect()};
pw.oninput=function(){pw.removeAttribute("aria-invalid")};
be.onkeydown=function(e){if(e.key==="Enter")connect()};
be.oninput=function(){beBad(false)};
$("show").onchange=function(){pw.type=this.checked?"text":"password"};
rescan.onclick=function(){scan(true)};
init();
})();
</script></body></html>)HTML";
