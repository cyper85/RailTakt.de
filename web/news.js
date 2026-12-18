// Seite „Neuigkeiten“ / „News“: Einträge aus internal/release (GET /api/releases), in der Sprache der Seite
// (<html lang>). Eigene Datei statt Inline-Skript, damit die CSP (script-src 'self') greift.
const en = document.documentElement.lang.startsWith('en');
const T = en
  ? { version: 'Version', failed: 'The news could not be loaded just now.', kinds: { neu: 'new', 'geändert': 'changed', behoben: 'fixed' }, locale: 'en-GB' }
  : { version: 'Version', failed: 'Die Neuigkeiten ließen sich gerade nicht laden.', kinds: {}, locale: 'de-DE' };
const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);
const box = document.getElementById('notes');
fetch('/api/releases')
  .then((r) => r.json())
  .then(({ notes }) => {
    box.innerHTML = notes.map((n) => {
      const date = new Date(n.date).toLocaleDateString(T.locale, { day: 'numeric', month: 'long', year: 'numeric' });
      const title = en && n.title_en ? n.title_en : n.title;
      const items = n.items.map((it) => `<li><span class="kind">${esc(T.kinds[it.kind] ?? it.kind)}</span>${esc(en && it.text_en ? it.text_en : it.text)}</li>`);
      return `<section class="release" id="v${esc(n.version)}"><h2>${esc(title)}</h2>
        <p style="color:var(--muted)">${T.version} ${esc(n.version)} · ${date}</p>
        <ul>${items.join('')}</ul></section>`;
    }).join('');
  })
  .catch(() => { box.innerHTML = `<p>${T.failed}</p>`; });
