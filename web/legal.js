// E-Mail-Adresse erst im Browser zusammensetzen: Im Quelltext steht sie nur rückwärts und geteilt
// (data-mail="<name rückwärts>|<domain rückwärts>"), damit einfache Adress-Sammler sie nicht finden.
// Ohne JavaScript bleibt der Ersatztext im Element stehen („name [at] domain“).
for (const el of document.querySelectorAll('[data-mail]')) {
  const [user, domain] = el.dataset.mail.split('|').map((s) => [...s].reverse().join(''));
  const a = document.createElement('a');
  a.href = `mailto:${user}@${domain}`;
  a.textContent = `${user}@${domain}`;
  el.replaceChildren(a);
}
