// Seite „Welt wählen“ / „Choose your world“ (Portal, siehe cmd/server/portal.go): nach der ersten
// Anmeldung Welt und Spielernamen wählen. In der Sprache der Seite (<html lang>); eigene Datei statt
// Inline-Skript, damit die CSP (script-src 'self') greift.
const en = document.documentElement.lang.startsWith('en');
const T = en
  ? {
      via: (p) => `Signed in with ${p}. Now choose your world and your player name.`,
      expired: 'Your sign-in has expired or is missing.',
      again: 'Sign in again',
      players: (n) => (n === 1 ? '1 player' : `${n.toLocaleString('en-GB')} players`),
      closed: 'not taking new players',
      none: 'There is no open world at the moment.',
      failed: 'That didn’t work just now – please try again.',
      locale: 'en-GB',
      errors: {
        'err.nameTaken': (p) => `The name ‘${p.name}’ is already taken.`,
        'err.playerName': (p) => `Name missing or too long (at most ${p.max} characters).`,
        'err.signupExpired': () => 'First sign-in expired – please sign in again.',
        'err.noSignup': () => 'No sign-in in progress – please sign in first.',
        'err.worldClosed': () => 'This world isn’t taking new players at the moment – please choose another one.',
      },
    }
  : {
      via: (p) => `Angemeldet über ${p}. Wähle jetzt deine Welt und deinen Spielernamen.`,
      expired: 'Deine Anmeldung ist abgelaufen oder fehlt.',
      again: 'Noch einmal anmelden',
      players: (n) => (n === 1 ? '1 Spieler' : `${n.toLocaleString('de-DE')} Spieler`),
      closed: 'nimmt keine neuen Spieler auf',
      none: 'Gerade ist keine Welt offen.',
      failed: 'Das hat gerade nicht geklappt – bitte noch einmal versuchen.',
      locale: 'de-DE',
      errors: {
        'err.nameTaken': (p) => `Der Name „${p.name}“ ist schon vergeben.`,
        'err.playerName': (p) => `Name fehlt oder ist zu lang (höchstens ${p.max} Zeichen).`,
        'err.signupExpired': () => 'Erstanmeldung abgelaufen – bitte noch einmal anmelden.',
        'err.noSignup': () => 'Keine Anmeldung offen – bitte zuerst anmelden.',
        'err.worldClosed': () => 'Diese Welt nimmt gerade keine neuen Spieler auf – bitte wähle eine andere.',
      },
    };
const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);
const errText = (e) => (e && T.errors[e.code] ? T.errors[e.code](e.params ?? {}) : T.failed);
const $ = (id) => document.getElementById(id);

async function getJSON(url) {
  const r = await fetch(url);
  const body = await r.json().catch(() => ({}));
  if (!r.ok) throw body.error ?? null;
  return body;
}

function showExpired(e) {
  $('intro').textContent = e ? errText(e) : T.expired;
  $('signup').hidden = true;
  $('again').hidden = false;
}

async function start() {
  let worlds;
  try {
    const p = await getJSON('/api/portal/pending');
    $('intro').textContent = T.via(p.label);
    worlds = await getJSON('/api/portal/worlds');
  } catch (e) {
    showExpired(e);
    return;
  }
  $('again').textContent = T.again;
  const open = worlds.filter((w) => w.open);
  $('worlds').innerHTML = worlds.length
    ? worlds
        .map((w) => {
          const name = en && w.name_en ? w.name_en : w.name;
          const region = en && w.region_en ? w.region_en : w.region;
          const note = [region && region !== name ? region : '', T.players(w.players), w.open ? '' : T.closed].filter(Boolean).join(' · ');
          return `<label class="world${w.open ? '' : ' closed'}"><input type="radio" name="world" value="${esc(w.id)}" ${w.open ? '' : 'disabled'} ${
            w.id === open[0]?.id ? 'checked' : ''
          }> <b>${esc(name)}</b> <span>${esc(note)}</span></label>`;
        })
        .join('')
    : `<p>${T.none}</p>`;
  $('signup').hidden = !open.length;
  $('name').focus();
}

$('signup').addEventListener('submit', async (ev) => {
  ev.preventDefault();
  const world = document.querySelector('input[name="world"]:checked')?.value ?? '';
  const btn = $('submit');
  btn.disabled = true;
  $('error').textContent = '';
  try {
    const r = await fetch('/api/portal/signup', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ world, name: $('name').value }),
    });
    const body = await r.json().catch(() => ({}));
    if (!r.ok) throw body.error ?? null;
    location.href = body.url;
  } catch (e) {
    if (e?.code === 'err.signupExpired' || e?.code === 'err.noSignup') showExpired(e);
    else $('error').textContent = errText(e);
    btn.disabled = false;
  }
});

void start();
