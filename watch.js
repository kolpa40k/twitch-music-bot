function(c) {
  'use strict';
  const result = (state, extra = {}) => Object.assign({video:'',state,position:0,duration:0,played:false,ended:false}, extra);
  const key = String(c.revision) + ':' + c.video;
  let t = window.__tmbWatch04;
  if (t && t.key === key && t.finished) return t.finished;
  if (location.origin !== 'https://www.youtube.com' || location.pathname !== '/watch' || new URL(location.href).searchParams.get('v') !== c.video) return result('different');
  const root = document.getElementById('movie_player');
  const v = root && root.querySelector('video.html5-main-video');
  if (!root) return result('waiting',{video:c.video});
  try {
    const r=root.getPlayerResponse();
    if (r && r.videoDetails && r.videoDetails.videoId===c.video && r.playabilityStatus && ['UNPLAYABLE','ERROR'].includes(r.playabilityStatus.status)) return result('error',{video:c.video});
  } catch (_) {}
  if (!v) return result('waiting',{video:c.video});
  // Do not touch ads or mistake their end for the requested track.
  if (root.classList.contains('ad-showing') || root.classList.contains('ad-interrupting')) return result('ad',{video:c.video});
  // The page URL can update before the player switches its media.
  let id = '';
  try { id = root.getVideoData().video_id; } catch (_) {}
  if (id !== c.video) return result('waiting',{video:c.video});
  if (!t || t.key !== key || t.element !== v) {
    if (t && t.element && t.listener) t.element.removeEventListener('ended',t.listener);
    t = {key,element:v,played:false,blocked:false,playPending:false,serial:c.playSerial};
    const own=t;
    own.listener=()=>{
      if (window.__tmbWatch04 !== own || !own.played || root.classList.contains('ad-showing') || root.classList.contains('ad-interrupting')) return;
      try {
        if (new URL(location.href).searchParams.get('v') !== c.video || root.getVideoData().video_id !== c.video || !v.ended || !Number.isFinite(v.duration) || v.currentTime < v.duration-1) return;
        own.finished=result('ended',{video:c.video,position:v.currentTime,duration:v.duration,played:true,ended:true});
      } catch (_) {}
    };
    v.addEventListener('ended',own.listener);
    window.__tmbWatch04 = t;
  }
  if (c.applyVolume) { try { v.volume = Math.max(0,Math.min(1,c.volume/100)); } catch (_) {} }
  if (typeof c.seek === 'number' && Number.isFinite(v.duration)) { try { v.currentTime = Math.min(v.duration,Math.max(0,c.seek)); } catch (_) {} }
  if (c.applyPlay) {
    if (t.serial !== c.playSerial) {t.serial=c.playSerial;t.blocked=false;}
    if (c.paused) { v.pause(); t.blocked=false; }
    else if (v.paused && !v.ended && !t.playPending && !t.blocked) {
      try {
        t.playPending=true;
        Promise.resolve(v.play()).then(()=>{t.blocked=false;}).catch(()=>{t.blocked=true;}).finally(()=>{t.playPending=false;});
      } catch (_) { t.blocked=true; t.playPending=false; }
    }
  } else if (!v.paused) { t.blocked=false; }
  if (!v.paused && !v.ended && v.currentTime > 0 && v.readyState >= 2) t.played = true;
  const duration = Number.isFinite(v.duration) ? v.duration : 0;
  const position = Number.isFinite(v.currentTime) ? v.currentTime : 0;
  let state = v.error ? 'error' : v.ended ? 'ended' : t.blocked && v.paused ? 'blocked' : v.paused ? 'paused' : v.readyState < 2 ? 'waiting' : 'playing';
  return result(state,{video:id,position,duration,played:t.played,ended:v.ended});
}
