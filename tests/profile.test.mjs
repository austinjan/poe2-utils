import {test} from "node:test";
import assert from "node:assert/strict";
import {builds, classes, fillProfile, promptFor, skills} from "../web/profile.mjs";

test("unique presets and linked defaults",()=>{
  assert.equal(new Set(builds.map(b=>b.value)).size, builds.length);
  for(const job of Object.keys(classes)){
    assert.ok(Object.keys(classes[job][1]).length);
    assert.ok(builds.some(b=>b.group===job));
  }
  for(const b of builds) assert.ok(!b.skill||skills.includes(b.skill));
});

test("selects preserve existing profiles and update dependent fields", t=>{
  // Minimal select model, so tests work without a browser dependency.
  class Select {
    options=[];
    replaceChildren(first){this.options=[first];}
    add(option){this.options.push(option);}
    append(group){this.options.push(...group.options);}
  }
  globalThis.Option=class {constructor(label,value){Object.assign(this,{label,value});}};
  globalThis.document={createElement:()=>({options:[],append(option){this.options.push(option);}})};
  t.after(()=>{delete globalThis.Option;delete globalThis.document;});
  const fields={};
  const form={dataset:{},elements:{namedItem:key=>fields[key]??=new Select()}};
  fillProfile(form,{class:"Witch",ascendancy:"Lich",level:88,build:"Old build",skill:"Old skill"});
  assert.equal(fields.build.options.at(-1).value,"Old build");
  assert.equal(fields.skill.options.at(-1).value,"Old skill");
  assert.equal(fields.level.options.length,101);
  fields.class.value="Duelist";
  fields.class.onchange();
  assert.deepEqual(fields.ascendancy.options.map(o=>o.value),["","Master at Arms","Knight"]);
  assert.equal(fields.ascendancy.value,"");
  assert.equal(fields.build.value,"");
  assert.equal(fields.skill.value,"");
  assert.ok(fields.build.options.some(o=>o.value==="Lightning Bow"));
  fields.build.value=fields.build.options[1].value;
  fields.build.onchange();
  assert.equal(fields.skill.value,"Eviscerate");
});

test("prompt includes current gear, not unrelated fields or sale data",()=>{
  const player={profile:{class:"Warrior",level:83,ascendancy:"Titan",build:"Sunder",skill:"Sunder",stats:"火抗 72%",priorities:"保留護甲"},
    gear:{"武器 I 主手":{name:"Test mace",text:"Tier 3\n+20 Strength",dps:{physical:320,elemental:10,total:330},updated:"2026-10-01"},
      "右戒指":{name:"Ring",text:"抵抗 +10%"}},rows:["PRIVATE"],token:"PRIVATE"};
  const prompt=promptFor(player,["武器 I 主手","左戒指","右戒指"],"Softcore Trade","10 Exalted Orbs");
  for(const part of ["Lv. 83","Warrior","Titan","Sunder","火抗 72%","保留護甲","Test mace","Tier 3\n+20 Strength","320","330","抵抗 +10%","未記錄部位：左戒指","10 Exalted Orbs","Softcore Trade"])
    assert.ok(prompt.includes(part),part);
  assert.doesNotMatch(prompt,/PRIVATE|undefined/);
});
