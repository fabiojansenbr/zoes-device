'use strict';
// Plays the stream through Media Source Extensions where WebCodecs is missing: WebCodecs needs a secure context, and
// Zoes's iOS app opens this page over plain http on the tailnet. Each frame becomes one fragmented-MP4 fragment.

const TIMESCALE = 60000, FRAME = 1000; // a 60 fps timeline; arrival gaps just stall the player until the next frame

function box(type, ...parts) {
  const len = parts.reduce((n, p) => n + p.length, 8);
  const out = new Uint8Array(len);
  new DataView(out.buffer).setUint32(0, len);
  for (let i = 0; i < 4; i++) out[4 + i] = type.charCodeAt(i);
  let at = 8;
  for (const p of parts) { out.set(p, at); at += p.length; }
  return out;
}

function u(bytes, ...words) {
  // words as [value, size] pairs, big-endian
  const out = new Uint8Array(words.reduce((n, [, s]) => n + s, 0) + bytes.length);
  out.set(bytes);
  let at = bytes.length;
  const dv = new DataView(out.buffer);
  for (const [v, s] of words) {
    if (s === 1) dv.setUint8(at, v);
    else if (s === 2) dv.setUint16(at, v);
    else if (s === 3) { dv.setUint8(at, v >>> 16); dv.setUint16(at + 1, v & 0xffff); }
    else if (s === 4) dv.setUint32(at, v);
    else { dv.setUint32(at, Math.floor(v / 2 ** 32)); dv.setUint32(at + 4, v >>> 0); }
    at += s;
  }
  return out;
}
const w = (...words) => u(new Uint8Array(0), ...words);
const full = (version, flags) => w([version, 1], [flags, 3]);
const zeros = n => new Uint8Array(n);
const MATRIX = w([0x10000, 4], [0, 4], [0, 4], [0, 4], [0x10000, 4], [0, 4], [0, 4], [0, 4], [0x40000000, 4]);

function initSegment(avcC, width, height) {
  const ftyp = box('ftyp', new TextEncoder().encode('isom'), w([0x200, 4]), new TextEncoder().encode('isomiso6avc1mp41'));
  const mvhd = box('mvhd', full(0, 0), w([0, 4], [0, 4], [TIMESCALE, 4], [0, 4], [0x10000, 4], [0x100, 2]), zeros(10), MATRIX, zeros(24), w([2, 4]));
  const tkhd = box('tkhd', full(0, 3), w([0, 4], [0, 4], [1, 4], [0, 4], [0, 4]), zeros(8), w([0, 2], [0, 2], [0, 2], [0, 2]), MATRIX, w([width * 65536, 4], [height * 65536, 4]));
  const mdhd = box('mdhd', full(0, 0), w([0, 4], [0, 4], [TIMESCALE, 4], [0, 4], [0x55c4, 2], [0, 2]));
  const hdlr = box('hdlr', full(0, 0), w([0, 4]), new TextEncoder().encode('vide'), zeros(12), new TextEncoder().encode('Video\0'));
  const avc1 = box('avc1', zeros(6), w([1, 2]), zeros(16), w([width, 2], [height, 2], [0x480000, 4], [0x480000, 4], [0, 4], [1, 2]), zeros(32), w([0x18, 2], [0xffff, 2]), box('avcC', avcC));
  const stbl = box('stbl', box('stsd', full(0, 0), w([1, 4]), avc1),
    box('stts', full(0, 0), w([0, 4])), box('stsc', full(0, 0), w([0, 4])), box('stsz', full(0, 0), w([0, 4], [0, 4])), box('stco', full(0, 0), w([0, 4])));
  const minf = box('minf', box('vmhd', full(0, 1), zeros(8)), box('dinf', box('dref', full(0, 0), w([1, 4]), box('url ', full(0, 1)))), stbl);
  const moov = box('moov', mvhd, box('trak', tkhd, box('mdia', mdhd, hdlr, minf)), box('mvex', box('trex', full(0, 0), w([1, 4], [1, 4], [0, 4], [0, 4], [0, 4]))));
  const out = new Uint8Array(ftyp.length + moov.length);
  out.set(ftyp); out.set(moov, ftyp.length);
  return out;
}

function fragment(seq, time, data, key) {
  const trun = (offset) => box('trun', full(0, 0x701), w([1, 4], [offset, 4], [FRAME, 4], [data.length, 4], [key ? 0x02000000 : 0x01010000, 4]));
  const traf = (offset) => box('traf', box('tfhd', full(0, 0x20000), w([1, 4])), box('tfdt', full(1, 0), w([time, 8])), trun(offset));
  const moofLen = box('moof', box('mfhd', full(0, 0), w([seq, 4])), traf(0)).length;
  const moof = box('moof', box('mfhd', full(0, 0), w([seq, 4])), traf(moofLen + 8));
  const mdat = box('mdat', data);
  const out = new Uint8Array(moof.length + mdat.length);
  out.set(moof); out.set(mdat, moof.length);
  return out;
}

// MsePlayer feeds a <video> one frame at a time and keeps it at the live edge.
class MsePlayer {
  static supported() { return !!(window.ManagedMediaSource || window.MediaSource); }

  constructor(video) {
    this.video = video;
    this.queue = [];
    this.sb = null;
    this.seq = 0;
    this.time = 0;
    this.codec = '';
    const MS = window.ManagedMediaSource || window.MediaSource;
    this.ms = new MS();
    video.disableRemotePlayback = true;
    video.muted = true;
    video.playsInline = true;
    video.src = URL.createObjectURL(this.ms);
    this.open = new Promise(r => this.ms.addEventListener('sourceopen', r, { once: true }));
  }

  get backlog() { return this.queue.length; }

  async configure(codec, avcC, width, height) {
    await this.open;
    const type = `video/mp4; codecs="${codec}"`;
    if (!this.sb) {
      this.sb = this.ms.addSourceBuffer(type);
      this.sb.mode = 'segments';
      this.sb.addEventListener('updateend', () => this.pump());
    } else if (codec !== this.codec && this.sb.changeType) {
      this.queue.push(() => this.sb.changeType(type));
    }
    this.codec = codec;
    this.queue.push({ init: initSegment(avcC, width, height) });
    this.pump();
  }

  push(data, key) {
    if (!this.sb) return;
    this.queue.push({ data, key });
    this.pump();
  }

  // drop forgets queued frames, so the next key frame starts clean.
  drop() { this.queue = this.queue.filter(x => !x.data); }

  pump() {
    const sb = this.sb, v = this.video;
    if (!sb || sb.updating) return;
    const b = v.buffered;
    if (b.length) {
      // Buffered video is latency. Small leads are played off a little faster; a seek decodes again from the last key
      // frame, so it is only for a lead too long to catch up.
      const lead = b.end(b.length - 1) - v.currentTime;
      if (lead > 0.5) v.currentTime = b.end(b.length - 1) - 0.03;
      else v.playbackRate = lead > 0.1 ? 1.5 : lead > 0.05 ? 1.1 : 1;
      if (v.currentTime - b.start(0) > 10) { sb.remove(0, v.currentTime - 5); return; }
      if (v.paused) v.play().catch(() => {});
    }
    const next = this.queue.shift();
    if (!next) return;
    if (typeof next === 'function') { next(); this.pump(); return; }
    try {
      let bytes = next.init;
      if (next.data) {
        // Times are given out on append, so a dropped frame leaves no gap for the player to stall on.
        bytes = fragment(++this.seq, this.time, next.data, next.key);
        this.time += FRAME;
      }
      sb.appendBuffer(bytes);
    } catch (e) {
      this.queue = [];
      this.onerror?.(e);
    }
  }
}
