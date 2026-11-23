# Spielkonzept

Lebendes Dokument: Hier stehen die Ideen und Entscheidungen zum Spiel. Es wird fortgeschrieben,
sobald etwas neu entschieden oder umgesetzt ist.

**Status:** ✅ umgesetzt · 🟡 entschieden, noch nicht umgesetzt · ❓ offen / Idee

Arbeitstitel: *Trainsimulator* (Name und Domain stehen noch aus).

---

## 1. Grundidee

Ein Browser-Multiplayerspiel auf dem **echten Gleisnetz aus OpenStreetMap**. Alle Spieler fahren auf
einem gemeinsamen, öffentlichen Netz. Inspiriert vom Genre von TrainLord, aber mit eigenem Konzept:

- ✅ **Gleise gehören niemandem** („öffentliche Hand“). Spieler kaufen keine Strecken, sondern
  zahlen Trassengebühren für deren Nutzung (🟡).
- ✅ **Eisenbahn, Straßenbahn und Schmalspur** in einem Netz; Spurweite und Gleisart entscheiden,
  wer wo fahren darf.
- ✅ Testgebiet **Thüringen** (mit 20 km Puffer).
- 🟡 **Konkurrenz** um Fahrgäste und Waren – aber auch Zusammenarbeit, weil Umsteiger zwischen den
  Linien verschiedener Spieler entstehen (Umsteigebonus).

## 2. Gleisnetz und Daten

- ✅ Import aus OSM (Geofabrik-Extrakt → osmium-Filter → Go-Importer → PostGIS).
- ✅ **Pfade** enden an Weichen, Kreuzungen, Haltepositionen, Gleisenden und Attributwechseln.
  Erlaubte **Übergänge** je Knoten (keine Spitzkehren; an Kreuzungen läuft der OSM-Way durch).
- ✅ **Abstell-, Rangier- und Anschlussgleise** sind befahrbar, bekommen aber keine erzeugten
  Haltepositionen.
- ✅ **Haltepositionen** über eine Fallback-Kette: OSM-`stop_position` → Bahnsteig auf angrenzende
  Gleise projiziert → Bahnhofspunkt auf nahe Streckengleise (gleiche Gleisart).
  Sonderfälle: Bus-`stop_area`s, falsch getaggte Bussteige, Duplikate gleichen Namens, benachbarte
  Stationen werden erkannt.
- ✅ **Signale:** OSM-Haupt-/Kombinationssignale plus virtuelle Blocksignale vor Weichen und hinter
  Haltepositionen (nicht bei Straßenbahnen – Fahren auf Sicht).
- ✅ **Bahnhofsbereiche (Vorfeld-Zonen)** aus der Weichendichte: Weichen < 300 m auseinander,
  Bahnsteiggleise bis 1 500 m; Rangier-/Anschlussgleise trennen Zonen, ein Gleis mit Halt verbindet
  immer.
- ✅ Zwei Datenschichten: abgeleitete OSM-Daten (bei jedem Import neu) und eigene Ergänzungen/
  Korrekturen (`custom`) bzw. Spielstand (`game`), die Neuimporte überleben.
  **In der OSM-Datenbank selbst wird nichts geändert.**
- ❓ **Stillgelegte Strecken** (Reaktivierung): Anschluss ans Netz und fehlende Stationen müssten
  in unseren Daten ergänzt werden.

## 3. Zugläufe planen

- ✅ **Keine automatische Wegsuche auf freier Strecke:** Der Spieler entscheidet an jeder Weiche.
- ✅ **In Bahnhofsbereichen** wählt er nur Halt (festes Gleis, **beliebiges Gleis** oder Durchfahrt)
  und Ausfahrt; den Weg durch die Weichen sucht eine Wegsuche (später: der Betrieb dynamisch).
  Gleis fest ist Standard – das Gleis kann die Weiterfahrt bestimmen (z. B. Jena-Göschwitz).
- ✅ Ausfahrten zum gleichen Ziel (parallele Gleise) werden zu einer Option zusammengefasst.
- ✅ Wenden an Haltepositionen und Gleisenden.
- ✅ **Stabile Speicherung:** gespeichert werden nur die Absichten (Weiche X Richtung Y, Zone: Halt +
  Ausfahrt), verankert an OSM-Nodes. Nach einem Neuimport wird der Zuglauf nachgebaut; klappt das
  nicht, wird er mit Begründung als „prüfen“ markiert.
- 🟡 Die **Rückfahrt ist ein eigener Zuglauf** (bewusst so, siehe Abschnitt 5).
- ❓ Manuelles Festlegen des Weges durch einen Bahnhofsbereich – vielleicht später.

## 4. Züge

- ✅ Züge werden aus **Einheiten** zusammengestellt: Loks, Triebzüge, Wagen, Steuerwagen
  (aktuell 18 Typen und 11 Vorlagen).
- ✅ **Umbauen** (an-/abhängen, umsortieren), **Verkaufen** und **neue Züge** nur an einer Basis.
- ✅ **Einfache Physik:** Anfahren mit min(Haftreibung, Leistung / (Masse · v)), konstante Bremsung,
  Höchstgeschwindigkeit = langsamstes Fahrzeug bzw. Strecke (OSM-`maxspeed`). Steigungen bewusst
  nicht (selten getaggt).
- ✅ **Regeln:** mindestens ein Antrieb; elektrische Züge nur unter Fahrdraht (`electrified=no`
  sperrt, fehlende Angabe nicht); Wenden direkt mit Führerstand an beiden Enden, sonst Lok
  umsetzen – nur in Bahnhofsbereichen.
- ✅ **Draufsichten** als SVG je Fahrzeugtyp (echter Maßstab), ab Zoomstufe 15 auf der Karte.
- ❓ Ausrichtung eines Zuges zwischen zwei Fahrten (steht die Lok vorne?) wird noch nicht gespeichert.
- ❓ Prüfung der Bahnsteiglänge (passt der Zug an den Bahnsteig?).

## 5. Spielablauf

- ✅ **Basen** sind Bahnhöfe einer Verkehrsart (aus dem Gleis der gewählten Halteposition). Nur dort
  bekommt, verkauft und baut man Züge um.
- ✅ Züge stehen im **Inventar** des Bahnhofs, an dem sie angekommen sind – nie im Gleisfeld.
  Losfahren geht von jedem Gleis desselben Bahnhofs bzw. Bahnhofsbereichs.
- ✅ **Losschicken von Hand:** Zug + gespeicherter Zuglauf, der am Standort beginnt → Abfahrt sofort.
- ✅ Die **Zugmitte** hält an der Halteposition – Züge stehen mittig am Bahnsteig.
- ✅ **Spielzeit läuft 4× so schnell** wie echte Zeit, für alle gleich.
- ✅ Live-Karte mit den Zügen aller Spieler, **Verfolgen-Kamera**, eigene Basen orange markiert.
- 🟡 **Einstieg:** Startbasis an einem kleinen Bahnhof auf dem Land oder an einer
  Straßenbahnhaltestelle (große Bahnhöfe zunächst zu teuer) → kleiner günstiger Zug → erste kurze
  Linie (Trassengebühren vor Abfahrt begrenzen die Länge) → Fahrt von Hand auslösen → Rückfahrt planen.
- 🟡 **Fahrpläne / Takt** sind eine Freischaltung (Züge 1–24 h, Straßenbahn 10–60 min).

## 6. Wirtschaft 🟡

Kontingente (Anzahl Züge/Basen) werden durch **Geld** ersetzt.

**Ausgaben**
- Fahrzeuge (bessere Fahrzeuge kosten mehr)
- Basen – Preis je nach Bahnhofsgröße; **Vergrößerung** erhöht die Zahl der Stellplätze
  (Fahrzeuglimit je Basis)
- **Trassengebühr** vor jeder Fahrt: etwa Länge × Streckenklasse × Zuggewicht/-länge.
  Einsteigerzüge kosten (fast) nichts, bringen aber auch wenig.
- Reparaturen
- **Freischaltungen:** regelmäßige Starts (Takt), Güterverkehr, Schnellzüge, Elektrozüge, Akkuzüge,
  historische Züge, automatische Reparatur an der Basis

**Einnahmen**
- Fahrgäste × Entfernung × Tarif, Waren entsprechend
- **Historische Züge / Sonderzüge** sind langsamer, bringen aber mehr Gewinn

## 7. Fahrgäste 🟡

**Bahnhofsgröße** (nicht aus der Weichenanzahl – das überschätzt Umsteige- und Rangierbahnhöfe
wie Bebra). 🟡 Entschieden: **nur OSM**, damit es auch außerhalb Deutschlands funktioniert.

- **Einwohner aus Gebäuden, nicht aus Flächen:** Geschossfläche = Grundfläche × Geschosse
  (`building:levels`, sonst Standardwert je Gebäudeart). Reine Wohnfläche würde Plattenbau und
  Einfamilienhaus gleich behandeln – in Jena haben Lobeda-West und Jena Ost fast gleich viel
  Wohnfläche, aber fast dreimal so viel Geschossfläche. Die Einwohnerzahl eines Ortes
  (`place=*` + `population`) wird auf seine Wohngebäude verteilt.
  Grenze: Wo Geschossangaben fehlen (z. B. Jena Ost: 3 %), wird geschätzt.
- **Arbeitsplätze:** Geschossfläche von Gewerbe-, Büro-, Handels- und Industriegebäuden, dazu
  Krankenhäuser und Hochschulen.
- **Freizeit:** `tourism=zoo/theme_park/attraction/museum`, `leisure=stadium`, Gipfel nur direkt am
  Halt (Brocken); Objekte mit Wikidata-Eintrag zählen voll, andere gering.
- Jedes Gebäude/Ziel gehört zur **nächstgelegenen Station derselben Verkehrsart** im Umkreis
  (Bahn 1,5 km, Straßenbahn 500 m; Freizeit 800 m bzw. 300 m) – niemand wird doppelt gezählt.
- **DB-Preisklasse** (`railway:station_category`) nur zum Kalibrieren, nicht in der Formel – sie
  enthält Umsteiger, die bei uns die Fahrgastlogik erzeugt.
- ❓ Später für Deutschland: **Zensus 2022** (Einwohner je 100-m-Rasterzelle) als genauere Quelle.
- ✅ **Umgesetzt** (`internal/demand`): Größenklasse 1–7 je Station aus
  Score = Einwohner + 0,8 · Arbeitsplätze + Freizeit. Die Schwellen sind an den DB-Preisklassen der
  Thüringer Bahnhöfe kalibriert (gleiche Verteilung): 51 % treffen die Preisklasse genau, 89 %
  höchstens eine Klasse daneben. Analysewerkzeug zum Nachprüfen einzelner Orte: `cmd/buildingstats`.
- ❓ Straßenbahnhaltestellen landen mit denselben Schwellen fast alle in Klasse 6–7 (kleines
  Einzugsgebiet, dichte Haltestellenfolge) – eigene Schwellen für die Straßenbahn?

Werte werden beim Import berechnet und im Netz-Inspektor prüfbar gemacht.

**Erzeugung** (Gravitationsmodell): Nachfrage A → B ∝ Größe(A) · Anziehung(B) / Entfernungsfaktor.

- Nur für Ziele, die tatsächlich mit Zügen erreichbar sind
- Je größer A, desto mehr Fahrgäste; Anteil je Ziel nach Größe von B
- **Tageszeit:** morgens Wohnen → Arbeit, nachmittags umgekehrt, am Wochenende mehr Freizeit,
  nachts wenig
- **Versorgung:** anfangs 10 % des Möglichen; gute Abfuhr und Ankunft steigern das Aufkommen
- **Umsteigen:** 50–70 % der an Umsteigepunkten ankommenden Fahrgäste werden zu neuen Fahrgästen
  mit anderem Ziel – nie in Richtung einer Station, die schon auf ihrem bisherigen Weg lag
- Fahrgäste **verfallen** nach einigen Stunden
- ❓ **Zufriedenheit** der Fahrgäste
- Fahrgäste und Waren einer Station sind **gemeinsam für alle Spieler** (Konkurrenz)

Technisch: *rechnen statt simulieren* – wie viele Fahrgäste seit dem letzten Abruf entstanden bzw.
verfallen sind, ergibt sich aus Rate × Zeit; Ein-/Ausstieg aus den Halt-Zeiten der Fahrten.

## 8. Störungen und Verschleiß 🟡

- Fahrzeuge verschleißen; **Einsteigerzüge** werden mit der Laufzeit störanfälliger.
- **Störung:** Zug bleibt **10 Minuten echte Zeit** stehen. Der Spieler kann entstören. Tut er es
  nicht, wird der Zug aus dem Lauf genommen, erscheint wieder an seiner Basis und muss repariert
  werden.
- Ob und wann eine Störung eintritt, wird beim Losschicken festgelegt (abhängig vom Verschleiß,
  für den Spieler unsichtbar) – reproduzierbar und trotzdem überraschend.
- ❓ **Entstören bei Deadlocks:** zurücksetzen, auf ein Abstellgleis fahren und Gegenzug abwarten,
  auf einen anderen Zuglauf umbuchen – und was, wenn der Zug nicht zurückfahren kann? Gehört zur
  Phase „Trassen und Konflikte“.

## 9. Güterverkehr ❓

- Industrieanlagen und Güterbahnhöfe sind oft nicht gemappt – aber **Anschlussgleise
  (`service=spur`)** sind es meist, und sie führen zu echten Kunden. Das Gelände an ihrem Ende
  (`landuse=industrial`, oft mit Namen oder `product=*`) wäre ein Güterkunde; wo nichts erkennbar
  ist, ein generischer Kunde.
- Anfangs einfache Warengruppen passend zu den Wagentypen (Schüttgut, Container, Flüssiggut).
- Offen: feste Lieferketten (Quelle → Verarbeitung → Ziel, wie Simutrans/Transport Tycoon) oder nur
  Verbrauch ohne feste Quelle?

## 10. Betrieb: Trassen und Konflikte 🟡

- Feste Blockteilung (Signale), Richtungssperren auf eingleisigen Strecken.
- **Hybrid:** Trassen werden bei der Planung/Abfahrt gebucht, Signale sichern zur Laufzeit.
- In Bahnhofsbereichen wählt der Betrieb das Gleis bzw. den Weg dynamisch.
- Störungen wirken sich dann auch auf andere Züge aus.

## 11. Anmeldung 🟡

Kein eigenes Login-System: Anmeldung über **OAuth etablierter Anbieter** (OpenStreetMap, GitHub,
Google). Kommt erst, wenn das Spiel einen Namen und eine Domain hat; bis dahin Namens-Login ohne
Passwort für die Entwicklung.

## 12. Fahrplan der Entwicklung

| Phase | Inhalt | Status |
|---|---|---|
| 1 | OSM-Import, Netz-Inspektor | ✅ |
| 2 | Zugläufe planen, Bahnhofsbereiche | ✅ |
| 3 | Basen, Züge, Fahrten, Live-Karte | ✅ |
| 4 | Zugbildung, Draufsichten, Halt mittig am Bahnsteig | ✅ |
| 5 | Bahnhofsgröße (Einwohner, Flächennutzung, Freizeit, Preisklasse) | 🟡 als Nächstes |
| 6 | Geld, Trassengebühr, Fahrgastmodell, Einsteiger-Ablauf | 🟡 |
| 7 | Trassen und Konflikte, Störungen und Verschleiß | 🟡 |
| 8 | Freischaltungen (Takt, Güterverkehr, …) | 🟡 |
| – | Anmeldung über OAuth | 🟡 sobald Name/Domain feststehen |
