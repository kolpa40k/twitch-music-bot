const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');
const id='T5iI9_N74Jk';
let ad=false, mediaID=id, listener=null, plays=0, pauses=0;
const v={volume:1,currentTime:10,duration:242,paused:true,ended:false,readyState:4,error:null,
 play(){plays++;this.paused=false;return Promise.resolve()},pause(){pauses++;this.paused=true},
 addEventListener(n,cb){if(n==='ended')listener=cb},removeEventListener(n,cb){if(listener===cb)listener=null}};
const root={querySelector(){return v},classList:{contains(n){return ad && n==='ad-showing'}},getVideoData(){return {video_id:mediaID}}};
const context=vm.createContext({window:{},location:{origin:'https://www.youtube.com',pathname:'/watch',href:'https://www.youtube.com/watch?v='+id},document:{getElementById(){return root}},URL});
const run=vm.runInContext('('+fs.readFileSync(path.join(__dirname,'..','watch.js'),'utf8')+')',context);
const cmd={video:id,revision:1,volume:35,paused:false,playSerial:1,applyPlay:true,applyVolume:true};
(async()=>{
 assert.equal(run(cmd).state,'playing');assert.equal(v.volume,.35);assert.equal(plays,1);
 await new Promise(setImmediate);
 assert.equal(run({...cmd,paused:true,playSerial:2}).state,'paused');assert.equal(pauses,1);
 assert.equal(run({...cmd,playSerial:3,seek:90}).position,90);assert.equal(plays,2);
 await new Promise(setImmediate);
 ad=true;v.ended=true;v.currentTime=v.duration;listener();assert.equal(run(cmd).state,'ad');
 ad=false;v.ended=false;v.currentTime=120;mediaID='M7lc1UVf-VE';assert.equal(run(cmd).state,'waiting');
 mediaID=id;v.ended=true;v.currentTime=242;listener();assert.equal(run(cmd).state,'ended');
 context.location.href='https://www.youtube.com/watch?v=M7lc1UVf-VE';assert.equal(run(cmd).state,'ended');assert.equal(run({...cmd,revision:2}).state,'different');
 context.location.origin='https://accounts.google.com';assert.equal(run({...cmd,revision:3}).state,'different');
 console.log('PASS: play / pause / volume / seek / ads / video mismatch / ended / stale generation / login page');
})().catch(e=>{console.error(e);process.exitCode=1});
