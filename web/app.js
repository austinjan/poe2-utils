import {fillProfile, promptFor} from "./profile.mjs";
const $ = id => document.getElementById(id);
const sections = ["items","gear","settings"];
const token = location.hash.split("/")[1] || sessionStorage.getItem("key");
if (token) sessionStorage.setItem("key",token);
if (location.hash.includes("/")) history.replaceState(null,"",location.hash.split("/")[0]);
const el = (tag,text,cls) => {
  const x = document.createElement(tag);
  if (text !== undefined) x.textContent = text;
  if (cls) x.className = cls;
  return x;
};
const button = (title,fn) => {
  const b = el("button",title);
  b.onclick = fn;
  return b;
};
let state, version, formVersion, lastRows, pendingID, timer, sequence = 0, applied = 0, sending = false;
const badge = text => el("span",text,"badge "+(["值得賣","建議更換"].includes(text) ? "yes" :
  ["有條件更換","待查","待重算","分析中","估價中","分析失敗","估價失敗"].includes(text) ? "maybe" : ""));
function notify(text) {
  clearTimeout(timer);
  $("toast").textContent = text;
  $("toast").hidden = false;
  timer=setTimeout(()=> $("toast").hidden=true,4300);
}
function navigate(){
  const page=sections.includes(location.hash.slice(1)) ? location.hash.slice(1) : "items";
  for(const s of sections) {
    $(s).hidden=page!==s;
    const link=document.querySelector('nav a[href="#'+s+'"]');
    if(page===s)link.setAttribute("aria-current","page");
    else link.removeAttribute("aria-current");
  }
  document.querySelector(".edit").hidden=page==="settings";
}
window.addEventListener("hashchange",navigate);
navigate();
async function api(action="state",args={}) {
  if (sending) return;
  const serial=++sequence;
  if(action!=="state") sending=true;
  try {
    const res=await fetch("/api",{method:"POST",headers:{"X-Collector":token,"Content-Type":"application/json"},
      body:JSON.stringify({action,version:state?.version,batch:state?.batch,...args})});
    if(!res.ok)throw Error();
    const data=await res.json();
    if(serial<applied) return;
    applied=serial;
    if(data.error){notify(data.error);return;}
    state=data;
    if(data.info)notify(data.info);
    $("status").className="live";
    $("status").textContent="已連線";
    document.querySelector("main").hidden=false;
    render(action);
  }catch{
    $("status").className="";
    $("status").textContent="連線中斷，請從系統匣重新開啟";
  }finally{if(action!=="state")sending=false;}
}
function render(action){
  const {player,rows,pending}=state;
  const p=player.profile;
  $("class").textContent=[p.level?"Lv. "+p.level:"",p.class,p.ascendancy].filter(Boolean).join("   /   ") || "POE2";
  $("build").textContent=p.build||"設定你的角色與流派";
  $("summary").textContent=[state.market,"現裝 "+Object.keys(player.gear||{}).length+" 件"].join("    ·    ");
  if(formVersion!==JSON.stringify(p) || action==="profile"){
    const form=$("profile");
    if (!form.dataset.dirty || action==="profile"){
      fillProfile(form,p);
      formVersion=JSON.stringify(p);
      delete form.dataset.dirty;
    }
  }
  const nextKey=JSON.stringify(pending)+state.version;
  if(pendingID!==nextKey){
    pendingID=nextKey;
    const box=$("pending");
    box.hidden=!pending;
    box.replaceChildren();
    if(pending){
      const pick=el("select");
      pick.setAttribute("aria-label","裝備位置");
      pick.add(new Option("請選部位",""));
      for(const slot of pending.slots)pick.add(new Option(slot+" · "+(player.gear?.[slot]?.name||"空"),slot));
      box.append(el("strong",pending.name+" · 待選位置 "+pending.count+" 件"),pick,
        button("更新現裝",()=>pick.value?api("equip",{id:pending.id,slot:pick.value}):notify("請先選擇位置")),
        button("略過",()=>api("discard",{id:pending.id})));
    }
  }
  if(version!==state.version) {
    if($("preview").open){
      $("preview").close();
      notify("角色或現裝已變更，請重新匯出");
    }
    version=state.version;
    const gear=$("equipment");
    gear.replaceChildren();
    for(const slot of state.slots){
      const g=player.gear?.[slot];
      const details=el("details",undefined,"gear"),top=el("summary"),label=el("div"),body=el("div",undefined,"detail");
      label.append(el("small",slot),el("strong",g?.name||"尚未記錄"));
      top.append(label);
      if(g){
        body.append(el("p",g.updated+(g.dps?" · "+g.dps.total+" DPS":"")),el("pre",g.text),
          button("移除此部位",()=>confirmAction("移除"+slot+"？",g.name+" 將從現裝快照移除，不影響遊戲。","remove",{slot})));
      }else body.append(el("p","在遊戲中指向此部位裝備，按 Ctrl+Shift+C 更新。"));
      details.append(top,body);
      gear.append(details);
    }
  }
  $("next").textContent=state.next?"取消下次現裝更新":"下次 Ctrl+C 改為更新現裝";
  $("count").textContent=rows.length;
  const waiting=rows.filter(r=>["排隊中","估價中"].includes(r.Sale)).length;
  const todo=rows.filter(r=>r.Advice==="分析中").length;
  const upgrades=rows.filter(r=>r.Advice==="建議更換").length;
  $("progress").textContent=rows.length?"估價已處理 "+(rows.length-waiting)+" / "+rows.length+"   ·   建議更換 "+upgrades+" 件"+(todo?"   ·   換裝分析剩 "+todo+" 件":""):"在遊戲中複製裝備，即可自動估價並比對現裝。";
  $("compare").disabled=state.busy||!rows.length;
  $("compare").textContent=state.busy?"分析中…":"換裝分析";
  $("clean").disabled=!rows.length;
  const key=JSON.stringify(rows);
  if(key!==lastRows){lastRows=key;renderRows();}
}
function renderRows(){
  const list=$("list"),f=$("filter").value,q=$("query").value.trim().toLowerCase();
  const open=new Set([...list.querySelectorAll("details[open]")].map(x=>x.dataset.id));
  list.replaceChildren();
  const rows=state.rows.filter(r=>(!f||[r.Sale,r.Advice].includes(f)||(f==="處理中"&&(r.Working||r.Sale==="排隊中")))&&r.Text.toLowerCase().includes(q)).reverse();
  if(!rows.length){
    const empty=el("div",undefined,"empty");
    empty.innerHTML='<svg width="98" height="78" viewBox="0 0 98 78" fill="none" aria-hidden="true"><circle cx="49" cy="39" r="37" fill="#edf6f2"/><path d="M23 43 30 27H68L75 43V62H23Z" fill="#fff" stroke="#367960" stroke-width="2"/><path d="M23 43H39L43 49H55L59 43H75V62H23Z" fill="#b8e3d5" stroke="#367960" stroke-width="2"/><path d="M34 21 41 12H57L64 21 49 38Z" fill="#f9d896" stroke="#9b6d26" stroke-width="1.7"/><path d="M34 21H64M43 21 49 12 55 21 49 38Z" stroke="#9b6d26"/></svg>';
    empty.append(el("strong",state.rows.length?"沒有符合條件的裝備":"等待第一件裝備"));
    if(!state.rows.length){const tip=el("p");tip.innerHTML="滑鼠指向裝備，按 <kbd>Ctrl</kbd> + <kbd>C</kbd> 收錄";empty.append(tip);}
    list.append(empty);return;
  }
  const head=el("div",undefined,"row head");
  for(const txt of ["裝備","值得賣嗎","建議售價","換裝建議"])head.append(el("span",txt));
  list.append(head);
  for(const r of rows){
    const det=el("details"),line=el("summary",undefined,"row"),label=el("div"),body=el("div",undefined,"detail");
    det.dataset.id=String(r.No);
    det.open=open.has(det.dataset.id);
    label.append(el("strong",r.Name),el("small",["#"+r.No,r.Base&&r.Base!==r.Name?r.Base:r.Class,r.Level?"iLvl "+r.Level:"",r.DPS?r.DPS.total+" DPS":""].filter(Boolean).join(" · ")));
    line.append(label,badge(r.Sale),el("span",r.Price||"—"),badge(r.Advice));
    body.append(el("strong","換裝比較"),el("p",r.Detail||r.Advice),el("p","估價依據　"+(r.Reason||r.Sale)+(r.Confidence?" · 信心"+r.Confidence:"")),el("pre",r.Text));
    det.append(line,body);list.append(det);
  }
}
function confirmAction(title,hint,action,args={}){
  const box=$("confirm");
  const {batch,version}=state;
  $("question").textContent=title;$("hint").textContent=hint;
  box.returnValue="";
  box.onclose=()=>{if(box.returnValue==="yes")api(action,{...args,batch,version});};
  box.showModal();
}
function refreshPrompt(){
  $("promptText").value=promptFor(state.player,state.slots,state.market,$("budget").value);
  $("copyStatus").textContent="";
}
$("export").onclick=()=>{
  const p=state.player.profile;
  if($("profile").dataset.dirty || !p.class || !p.level || !p.build){
    location.hash="settings";
    notify("請先儲存角色與流派設定");
    return;
  }
  const count=Object.keys(state.player.gear||{}).length;
  if(!count){
    location.hash="gear";
    notify("請先用 Ctrl+Shift+C 記錄現裝");
    return;
  }
  $("snapshot").textContent=p.build+" · 現裝 "+count+" 件"+(state.pending?" · 尚有 "+state.pending.count+" 件未選位置，不含在本次匯出":"");
  refreshPrompt();
  $("preview").showModal();
};
$("budget").onchange=refreshPrompt;
$("closePrompt").onclick=()=>$("preview").close();
$("copyPrompt").onclick=async()=>{
  const field=$("promptText");
  try {
    await navigator.clipboard.writeText(field.value);
    $("copyStatus").textContent="已複製，可在 ChatGPT 按 Ctrl+V 貼上。";
  } catch {
    field.focus();
    field.select();
    $("copyStatus").textContent="瀏覽器未允許直接複製，請按 Ctrl+C 複製已選取的內容。";
  }
};
$("download").onclick=()=>{
  const link=el("a");
  link.download="POE2-ChatGPT.txt";
  link.href=URL.createObjectURL(new Blob(["\ufeff",$("promptText").value],{type:"text/plain;charset=utf-8"}));
  link.click();
  setTimeout(()=>URL.revokeObjectURL(link.href),10000);
};
$("profile").oninput=()=>{$("profile").dataset.dirty="yes";};
$("profile").onsubmit=e=>{
  e.preventDefault();
  if(formVersion!==JSON.stringify(state.player.profile)){notify("其他頁面已修改設定，請重新整理");return;}
  const p=Object.fromEntries(new FormData(e.target));p.level=Number(p.level);
  api("profile",{profile:p});
};
$("clean").onclick=()=>confirmAction("備份並清空 "+state.rows.length+" 件？","會停止未完成的工作並開始新一批。角色設定和現裝會保留。","clean");
$("compare").onclick=()=>api("compare");
$("next").onclick=()=>api("next");
$("filter").onchange=renderRows;
$("query").oninput=renderRows;
api();
setInterval(()=>{if(!document.hidden)api();},2500);
document.addEventListener("visibilitychange",()=>{if(!document.hidden)api();});
