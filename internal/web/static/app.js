// Ronron: the few bits of browser-side behaviour Datastar does not cover:
// a shared preview player, a bit of fun (pokes, confetti) and the recorder.

// --- Preview player: one sound at a time. The button gets "is-playing"
// and the whole page "playing", which makes the teddies dance. ---
(() => {
  const audio = new Audio();
  let current = null;
  const reset = () => {
    current?.classList.remove('is-playing');
    current = null;
    document.body.classList.remove('playing');
  };
  audio.addEventListener('ended', reset);
  audio.addEventListener('error', reset);
  window.ronronPlay = (btn) => {
    if (current === btn) {
      audio.pause();
      reset();
      return;
    }
    reset();
    current = btn;
    btn.classList.add('is-playing');
    document.body.classList.add('playing');
    audio.src = btn.dataset.src;
    audio.play().catch(reset);
  };
  window.ronronStop = () => {
    audio.pause();
    reset();
  };
})();

// Poking the teddy: it squishes, and plays one of its sounds.
window.ronronPoke = (btn) => {
  btn.classList.remove('poked');
  void btn.offsetWidth; // restart the animation
  btn.classList.add('poked');
  sparkle(btn, ['💛', '✨', '🎵'], 7);
  const pebbles = [...document.querySelectorAll('.pebble-play')];
  if (pebbles.length && !document.body.classList.contains('playing')) {
    window.ronronPlay(pebbles[Math.floor(Math.random() * pebbles.length)]);
  } else {
    window.ronronStop();
  }
};

// A burst of little things flying out of an element (or the screen centre).
function sparkle(from, items = ['⭐', '✨', '🎵', '💛', '🎶', '🌟'], count = 16) {
  if (matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  const r = from?.getBoundingClientRect?.() ?? { left: innerWidth / 2, top: innerHeight / 2, width: 0, height: 0 };
  const host = document.querySelector('dialog[open]') ?? document.body;
  for (let i = 0; i < count; i++) {
    const s = document.createElement('span');
    s.className = 'confetti';
    s.textContent = items[i % items.length];
    const a = (Math.PI * 2 * i) / count + Math.random() * 0.5;
    const d = 70 + Math.random() * 110;
    s.style.left = `${r.left + r.width / 2}px`;
    s.style.top = `${r.top + r.height / 2}px`;
    s.style.setProperty('--dx', `${Math.cos(a) * d}px`);
    s.style.setProperty('--dy', `${Math.sin(a) * d - 40}px`);
    s.style.setProperty('--rot', `${Math.random() * 360 - 180}deg`);
    host.append(s);
    setTimeout(() => s.remove(), 1300);
  }
}
window.ronronSparkle = sparkle;

// The dialog lives in the browser's top layer: toasts are moved inside it
// while it is open, otherwise they would be hidden behind the backdrop.
window.ronronOpen = (dlg) => {
  dlg.showModal();
  dlg.append(document.getElementById('toasts'));
};
window.ronronClosed = () => {
  window.ronronStop();
  document.querySelector('ronron-recorder')?.reset();
  document.body.append(document.getElementById('toasts'));
};

// Called by the server after a sound was added: celebrate, close, reset.
window.ronronDone = () => {
  for (const id of ['form-fichier', 'form-micro']) {
    const f = document.getElementById(id);
    if (!f) continue;
    f.reset();
    const t = f.querySelector('.drop-text');
    if (t) t.textContent = 'Touche ici pour choisir un son';
  }
  const dlg = document.getElementById('ajout');
  if (dlg?.open) dlg.close(); // fires "close", which sets $_dlg = false
  sparkle(document.querySelector('.teddy'));
};

// --- Recorder ---
// Captures raw PCM with the Web Audio API and builds a WAV file, so the
// server never has to decode Opus/AAC from MediaRecorder. The WAV is put in
// a hidden <input type=file name=fichier> so the surrounding form can be
// submitted by Datastar like any upload.
const MAX_SECONDS = 5 * 60;

class RonronRecorder extends HTMLElement {
  connectedCallback() {
    if (this.ready) return;
    this.ready = true;
    const canRecord = window.isSecureContext && navigator.mediaDevices?.getUserMedia;
    this.innerHTML = canRecord
      ? `<div class="recorder">
           <button type="button" class="mic" aria-label="Enregistrer"><span class="mic-ring"></span><span class="mic-icon">🎙</span></button>
           <p class="rec-time" aria-live="polite">Touche le micro et parle !</p>
           <audio controls hidden></audio>
           <input type="file" name="fichier" hidden>
         </div>`
      : `<div class="recorder disabled">
           <button type="button" class="mic" disabled aria-label="Enregistrer"><span class="mic-icon">🎙</span></button>
           <p>Le micro ne marche que sur l'ordinateur où Ronron est lancé (le navigateur le bloque ailleurs).</p>
           <p>Sur un téléphone : enregistre avec <strong>Dictaphone</strong> ou <strong>Mémos vocaux</strong>,
           puis ajoute le fichier avec <strong>📁 Un fichier</strong>.</p>
         </div>`;
    if (!canRecord) return;
    this.btn = this.querySelector('.mic');
    this.time = this.querySelector('.rec-time');
    this.player = this.querySelector('audio');
    this.input = this.querySelector('input[type=file]');
    this.btn.addEventListener('click', () => (this.recording ? this.stop() : this.start()));
  }

  async start() {
    window.ronronStop();
    let stream;
    try {
      stream = await navigator.mediaDevices.getUserMedia({
        audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
      });
    } catch {
      this.time.textContent = 'Je n’entends rien… Autorise le micro dans le navigateur.';
      return;
    }
    this.reset();
    this.stream = stream;
    this.ctx = new AudioContext();
    const src = this.ctx.createMediaStreamSource(stream);
    this.proc = this.ctx.createScriptProcessor(4096, 1, 1);
    this.chunks = [];
    this.length = 0;
    this.proc.onaudioprocess = (e) => {
      const data = new Float32Array(e.inputBuffer.getChannelData(0));
      this.chunks.push(data);
      this.length += data.length;
      let peak = 0;
      for (const v of data) peak = Math.max(peak, Math.abs(v));
      this.btn.style.setProperty('--lvl', Math.min(1, peak * 2.5).toFixed(2));
      const secs = this.length / this.ctx.sampleRate;
      this.time.textContent = `${fmt(secs)} · touche encore pour arrêter`;
      if (secs >= MAX_SECONDS) this.stop();
    };
    src.connect(this.proc);
    this.proc.connect(this.ctx.destination); // required for processing; outputs silence
    this.recording = true;
    this.btn.classList.add('recording');
  }

  stop() {
    if (!this.recording) return;
    this.recording = false;
    this.proc.disconnect();
    this.stream.getTracks().forEach((t) => t.stop());
    const rate = this.ctx.sampleRate;
    this.ctx.close();
    this.btn.classList.remove('recording');
    this.btn.style.setProperty('--lvl', 0);

    const blob = toWAV(this.chunks, this.length, rate);
    const dt = new DataTransfer();
    dt.items.add(new File([blob], 'enregistrement.wav', { type: 'audio/wav' }));
    this.input.files = dt.files;
    this.player.src = URL.createObjectURL(blob);
    this.player.hidden = false;
    this.closest('form')?.classList.add('has-rec');
    this.time.textContent = `${fmt(this.length / rate)} enregistrées. Écoute, puis ajoute ! (ou retouche le micro pour recommencer)`;
    const title = this.closest('form')?.elements.titre;
    if (title && !title.value) {
      title.value = `Enregistrement du ${new Date().toLocaleDateString('fr-FR')}`;
    }
  }

  reset() {
    if (!this.input) return;
    if (this.recording) this.stop();
    this.input.value = '';
    this.closest('form')?.classList.remove('has-rec');
    this.player.hidden = true;
    this.player.removeAttribute('src');
    this.time.textContent = 'Touche le micro et parle !';
  }
}

function fmt(s) {
  s = Math.floor(s);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

function toWAV(chunks, length, rate) {
  const buf = new ArrayBuffer(44 + length * 2);
  const v = new DataView(buf);
  const str = (o, s) => [...s].forEach((c, i) => v.setUint8(o + i, c.charCodeAt(0)));
  str(0, 'RIFF');
  v.setUint32(4, 36 + length * 2, true);
  str(8, 'WAVEfmt ');
  v.setUint32(16, 16, true);
  v.setUint16(20, 1, true); // PCM
  v.setUint16(22, 1, true); // mono
  v.setUint32(24, rate, true);
  v.setUint32(28, rate * 2, true);
  v.setUint16(32, 2, true);
  v.setUint16(34, 16, true);
  str(36, 'data');
  v.setUint32(40, length * 2, true);
  let o = 44;
  for (const c of chunks) {
    for (const s of c) {
      v.setInt16(o, Math.max(-1, Math.min(1, s)) * 0x7fff, true);
      o += 2;
    }
  }
  return new Blob([buf], { type: 'audio/wav' });
}

customElements.define('ronron-recorder', RonronRecorder);
