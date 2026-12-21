// Startseite (Portal, siehe cmd/server/portal.go): „Zuschauen“ je Welt. Ohne Portal (eine einzelne Welt)
// antwortet /api/portal/worlds nicht – dann bleibt die Karte, die auf /play/ führt. Sprache der Seite
// (<html lang>); eigene Datei statt Inline-Skript wegen der CSP.
const en = document.documentElement.lang.startsWith('en');
const T = en
  ? { watch: (n) => `Watch ${n}`, players: (n) => (n === 1 ? '1 player' : `${n.toLocaleString('en-GB')} players`) }
  : { watch: (n) => `${n} zuschauen`, players: (n) => (n === 1 ? '1 Spieler' : `${n.toLocaleString('de-DE')} Spieler`) };
const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);

async function showWorlds() {
  const box = document.getElementById('watch');
  if (!box) return;
  let worlds;
  try {
    const r = await fetch('/api/portal/worlds');
    if (!r.ok) return;
    worlds = await r.json();
  } catch {
    return;
  }
  if (!Array.isArray(worlds) || !worlds.length) return;
  box.innerHTML = worlds
    .filter((w) => /^https?:\/\//.test(w.url))
    .map((w) => {
      const name = en && w.name_en ? w.name_en : w.name;
      const region = en && w.region_en ? w.region_en : w.region;
      const note = [region && region !== name ? region : '', T.players(w.players)].filter(Boolean).join(' · ');
      return `<a class="card" href="${esc(w.url)}/play/"><b>${esc(T.watch(name))}</b><span>${esc(note)}</span></a>`;
    })
    .join('');
}

void showWorlds();
