'use strict';
const $ = s => document.querySelector(s);
const canvas = $('[data-screen]'), msg = $('[data-msg]'), pick = $('[data-pick]'), statsBox = $('[data-statsbox]');
const ctx = canvas.getContext('2d', { alpha: false, desynchronized: true });
// Without WebCodecs (any page served over plain http off this machine) the stream plays through a <video> instead.
const useMse = !('VideoDecoder' in window) || new URLSearchParams(location.search).has('mse');
let player = null, surface = canvas;
if (useMse && MsePlayer.supported()) {
  const video = document.createElement('video');
  video.tabIndex = 0;
  canvas.replaceWith(video);
  surface = video;
  player = new MsePlayer(video);
  player.onerror = () => { keyed = false; send({ type: 'keyframe' }); };
  const count = () => { shown++; say(''); video.requestVideoFrameCallback(count); };
  if (video.requestVideoFrameCallback) video.requestVideoFrameCallback(count);
  else video.addEventListener('timeupdate', () => say(''));
}
// The host app (Zoes) listens here; elsewhere this is a no-op.
const tell = m => window.ipc?.postMessage(JSON.stringify(m));
const say = text => { msg.textContent = text || ''; msg.hidden = !text; };

let ws = null, decoder = null, keyed = false, lastSeq = 0, device = null, current = '';
let shown = 0, shownAt = performance.now(), fps = 0, serverStats = null;

async function loadDevices() {
  try {
    const r = await fetch('api/devices', { cache: 'no-store' });
    const { devices, problems } = await r.json();
    pick.innerHTML = '';
    for (const d of devices) {
      const o = document.createElement('option');
      o.value = d.id;
      o.textContent = `${d.name} · ${d.os}${d.booted ? '' : ' (off)'}`;
      pick.append(o);
    }
    const want = new URLSearchParams(location.search).get('device') || localStorage.getItem('zoes-device') || '';
    const first = devices.find(d => d.id === want) || devices.find(d => d.booted) || devices[0];
    if (!first) {
      say(problems?.length ? problems.map(p => p.message).join('\n') : 'No simulators or emulators found.');
      return;
    }
    pick.value = first.id;
    connect(first.id);
  } catch (e) {
    say(`Couldn't list devices: ${e.message}`);
    setTimeout(loadDevices, 2000);
  }
}

pick.addEventListener('change', () => { localStorage.setItem('zoes-device', pick.value); connect(pick.value); });

function connect(id) {
  current = id;
  ws?.close();
  resetDecoder();
  say('Starting…');
  const url = new URL(`api/devices/${encodeURIComponent(id)}/stream`, location.href);
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
  const sock = new WebSocket(url);
  sock.binaryType = 'arraybuffer';
  ws = sock;
  sock.onmessage = e => (typeof e.data === 'string' ? onText(JSON.parse(e.data)) : onFrame(e.data));
  sock.onclose = () => {
    if (ws !== sock) return;
    say('Reconnecting…');
    setTimeout(() => ws === sock && current === id && connect(id), 1000);
  };
}

function send(m) { if (ws?.readyState === 1) ws.send(JSON.stringify(m)); }

function onText(m) {
  if (m.type === 'device') {
    device = m;
    canvas.width = m.screen.width; canvas.height = m.screen.height;
    for (const b of document.querySelectorAll('[data-android]')) b.hidden = m.info.platform !== 'android';
  } else if (m.type === 'config') {
    configure(m);
  } else if (m.type === 'stats') {
    serverStats = m;
    renderStats();
  } else if (m.type === 'error') {
    say(m.message);
  }
}

function configure(m) {
  const description = Uint8Array.from(atob(m.description), c => c.charCodeAt(0));
  if (player) {
    player.configure(m.codec, description, Math.round(device.screen.width * m.scale), Math.round(device.screen.height * m.scale));
    keyed = false;
    return;
  }
  if (!decoder || decoder.state === 'closed') {
    decoder = new VideoDecoder({
      output: draw,
      error: () => { decoder = null; keyed = false; send({ type: 'keyframe' }); },
    });
  }
  decoder.configure({ codec: m.codec, description, optimizeForLatency: true, hardwareAcceleration: 'prefer-hardware' });
  keyed = false;
}

function resetDecoder() {
  if (decoder && decoder.state !== 'closed') decoder.close();
  decoder = null; keyed = false;
}

function onFrame(buf) {
  const b = new Uint8Array(buf);
  const key = (b[0] & 1) === 1;
  lastSeq = new DataView(buf).getUint32(1);
  if (player) {
    if (!key && !keyed) return;
    if (player.backlog > 30) { player.drop(); keyed = false; send({ type: 'keyframe' }); return; }
    keyed = true;
    player.push(b.subarray(5), key);
    return;
  }
  if (!decoder || decoder.state !== 'configured') return;
  if (!key && !keyed) return;
  // A decoder this far behind won't catch up on its own; start again from a fresh key frame.
  if (decoder.decodeQueueSize > 30) { decoder.reset(); keyed = false; send({ type: 'keyframe' }); return; }
  keyed = true;
  decoder.decode(new EncodedVideoChunk({ type: key ? 'key' : 'delta', timestamp: lastSeq * 16667, data: b.subarray(5) }));
}

// Each frame is drawn as soon as it decodes rather than at the next animation frame: waiting adds up to a refresh.
function draw(frame) {
  const w = frame.displayWidth, h = frame.displayHeight;
  if (canvas.width !== w || canvas.height !== h) {
    // Keep the canvas at the device's aspect, sized to the stream; the picture scales up with CSS.
    canvas.width = w; canvas.height = h;
  }
  ctx.drawImage(frame, 0, 0, w, h);
  frame.close();
  shown++;
  say('');
}

setInterval(() => send({ type: 'ack', seq: lastSeq, backlog: player ? player.backlog : decoder?.decodeQueueSize ?? 0 }), 100);
setInterval(() => {
  const now = performance.now();
  fps = shown * 1000 / (now - shownAt);
  shown = 0; shownAt = now;
  renderStats();
}, 1000);

function renderStats() {
  if (statsBox.hidden || !serverStats) return;
  const s = serverStats;
  statsBox.textContent = `decode  ${player ? 'mse' : 'webcodecs'}\nshown   ${fps.toFixed(0)} fps\nsent    ${s.fps.toFixed(0)} fps\nbitrate ${(s.bitrate / 1e6).toFixed(2)} Mbps\nscale   ${s.scale.toFixed(2)}\ndelay   ${s.delayMs} ms` + (s.dropped ? `\ndropped ${s.dropped}` : '');
}
$('[data-stats]').addEventListener('click', () => { statsBox.hidden = !statsBox.hidden; renderStats(); });

// Touch: pointer positions as fractions of the picture, moves sent at most once per animation frame.
let down = false, pending = null, raf = 0;
const at = e => {
  const r = surface.getBoundingClientRect();
  return { x: Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)), y: Math.min(1, Math.max(0, (e.clientY - r.top) / r.height)) };
};
surface.addEventListener('pointerdown', e => {
  if (e.button > 0) return;
  e.preventDefault();
  surface.focus({ preventScroll: true });
  surface.setPointerCapture(e.pointerId);
  down = true;
  send({ type: 'touch', phase: 'down', ...at(e) });
});
surface.addEventListener('pointermove', e => {
  if (!down) return;
  pending = at(e);
  if (!raf) raf = requestAnimationFrame(() => { raf = 0; if (down && pending) send({ type: 'touch', phase: 'move', ...pending }); });
});
const up = e => {
  if (!down) return;
  down = false;
  cancelAnimationFrame(raf); raf = 0;
  send({ type: 'touch', phase: 'up', ...at(e) });
};
surface.addEventListener('pointerup', up);
surface.addEventListener('pointercancel', up);

surface.addEventListener('keydown', e => {
  if (e.metaKey || e.ctrlKey || e.altKey) return;
  const special = { Enter: '\n', Backspace: '\b', Tab: '\t', Escape: '\x1b' }[e.key];
  const text = special ?? (e.key.length === 1 ? e.key : null);
  if (text == null) return;
  e.preventDefault();
  send({ type: 'type', text });
});
surface.addEventListener('paste', e => {
  const text = e.clipboardData?.getData('text');
  if (text) { e.preventDefault(); send({ type: 'type', text }); }
});

for (const b of document.querySelectorAll('[data-press]')) b.addEventListener('click', () => send({ type: 'press', button: b.dataset.press }));

$('[data-shot]').addEventListener('click', async () => {
  if (!current) return;
  const r = await fetch(`api/devices/${encodeURIComponent(current)}/screenshot`, { method: 'POST' });
  const body = await r.json().catch(() => ({}));
  if (r.ok && body.path) {
    const t = document.createElement('canvas');
    const [sw, sh] = player ? [surface.videoWidth, surface.videoHeight] : [canvas.width, canvas.height];
    t.width = 120; t.height = Math.round(120 * sh / sw);
    t.getContext('2d').drawImage(surface, 0, 0, t.width, t.height);
    tell({ kind: 'sim.shot', path: body.path, thumb: t.toDataURL('image/jpeg', 0.7) });
  } else {
    window.open(`api/devices/${encodeURIComponent(current)}/screenshot`, '_blank');
  }
});

if (useMse && !player) say('This browser can\'t play the stream (no WebCodecs or Media Source).');
else loadDevices();
