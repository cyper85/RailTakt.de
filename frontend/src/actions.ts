// Zentrale Ereignisverteilung für Panel und Fenster: Handler werden einmal je Selektor registriert und
// über einen Listener je Wurzel (Panel, Fenster) aufgerufen – statt nach jedem Neuzeichnen an jedes
// Element neu gebunden zu werden. Die Reihenfolge entspricht dem Bubbling: vom angeklickten Element
// nach außen, je Element in Registrierungsreihenfolge.

type Handler = (el: HTMLElement, ev: Event) => void;

const handlers: { type: string; sel: string; fn: Handler }[] = [];
const stops: string[] = [];
const TYPES = ['click', 'input', 'change', 'submit'];

/** Handler für ein Ereignis an Elementen, die auf sel passen (auch an später gezeichneten). */
export function onEvent(type: string, sel: string, fn: Handler) {
  handlers.push({ type, sel, fn });
}

/** Klick-Handler (Kurzform). */
export function on(sel: string, fn: Handler) {
  onEvent('click', sel, fn);
}

/** Klicks auf diese Elemente nicht an äußere Elemente weiterreichen (z. B. „Löschen“ in einer Zeile,
 *  die selbst anklickbar ist). */
export function stopAt(sel: string) {
  stops.push(sel);
}

/** Ereignisse unterhalb von root verteilen (einmal je Wurzel aufrufen). */
export function delegate(root: HTMLElement) {
  for (const type of TYPES) {
    root.addEventListener(type, (ev) => {
      const list = handlers.filter((h) => h.type === type);
      for (let el = ev.target as HTMLElement | null; el && el !== root; el = el.parentElement) {
        for (const h of list) if (el.matches(h.sel)) h.fn(el, ev);
        if (type === 'click' && stops.some((s) => el!.matches(s))) return;
      }
    });
  }
}
