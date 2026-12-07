import vm from 'node:vm';
import { readFileSync } from 'node:fs';
import assert from 'node:assert/strict';

const view = readFileSync('internal/server/web/js/views/live.js', 'utf8');
const el = (tag, attrs, ...kids) => ({ tag, attrs, kids:kids.flat(Infinity), append(...x){ this.kids.push(...x.flat(Infinity)); } });
const mocks = {
  '../api.js': {get: async () => ({ports:[{name:'COM4'}, {name:'COM5'}, {name:'sim', sim:true}]})},
  '../charts.js': {sparkline(){}},
  '../util.js': {h:el, clear(n){n.kids=[];}, add(n,k){n.append(k);}, icon(){}, fmtSig(){}, fmtDuration(){}, plural(){}},
};
const mod = new vm.SourceTextModule(view);
await mod.link(async p=>{
  const obj=mocks[p], keys=Object.keys(obj);
  return new vm.SyntheticModule(keys, function(){ for(const k of keys)this.setExport(k, obj[k]); });
});
await mod.evaluate();
const root=el('root'), app={memory:{},state:{live:{state:'off'}},onLive:()=>()=>{},toast(){}};
mod.namespace.default.mount(root, app);
await new Promise(r=>setImmediate(r));
const nodes = n => n && typeof n==='object' ? [n, ...(n.kids || []).flatMap(nodes)] : [];
nodes(root).find(n=>n.tag==='select').attrs.on.change({target:{value:'COM5'}});
assert.equal(app.memory.live.port,'COM5');
assert.equal(nodes(root).find(n=>n.attrs?.text==='Connect').attrs.disabled, false,'COM5 selected, but Connect is still disabled');
