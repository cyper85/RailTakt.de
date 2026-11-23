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
  zahlen Trassengebühren für deren Nutzung (✅).
- ✅ **Eisenbahn, Straßenbahn und Schmalspur** in einem Netz; Spurweite und Gleisart entscheiden,
  wer wo fahren darf.
- ✅ Testgebiet **Thüringen** (mit 20 km Puffer).
- ✅ **Konkurrenz** um Fahrgäste (Waren folgen) – aber auch Zusammenarbeit, weil Umsteiger zwischen den
  Linien verschiedener Spieler entstehen: Jede Teilstrecke zahlt an den Spieler, der sie fährt.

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
- ✅ **Einstieg:** Die erste Basis ist kostenlos, aber nur an einer kleinen Station (Klasse 6–7, Bahn
  oder Straßenbahn) → günstiger Einsteigerzug (Schienenbus 8.000 €, alte Straßenbahn 6.000 €) aus dem
  Startkapital von 20.000 € → Zuglauf planen → losschicken (Trassengebühr vorher) → Rückfahrt planen.
  Kurze Hinweise im Reiter „Basen“.
- 🟡 **Fahrpläne / Takt** sind eine Freischaltung (Züge 1–24 h, Straßenbahn 10–60 min).

## 6. Wirtschaft ✅

✅ **Geld (Euro)** ersetzt die Kontingente. Startkapital 20.000 €. Alle Buchungen stehen im Reiter
„Konto“. Regeln in `internal/game/economy.go`.

**Ausgaben**
- ✅ **Fahrzeuge** mit Neupreis je Einheit (Schienenbus 8.000 €, Elektrotriebzug 70.000 €, …).
  Umbauen: angehängte Fahrzeuge zum Neupreis, abgehängte bringen 60 %. Verkaufen (nur an der Basis):
  60 % des Neupreises.
- ✅ **Basen** – Preis nach Größenklasse: Klasse 7: 5.000 € … Klasse 1: 400.000 € (Straßenbahn die
  Hälfte, Schmalspur 60 %). Die erste Basis ist an Klasse 6–7 kostenlos.
- ✅ **Stellplätze:** Jede Basis hat anfangs 2; jeder Zug belegt einen Stellplatz seiner Heimatbasis
  (dort gekauft). Ein weiterer Stellplatz kostet 30 % des Basispreises (mindestens 2.000 €).
- ✅ **Trassengebühr** vor jeder Fahrt; reicht das Geld nicht, fährt der Zug nicht. Der Planer zeigt sie
  vor dem Losschicken an.
  - Strecke: Zugkilometer × Streckensatz × Zugfaktor. Satz je km: Nebenbahn/unbekannt 1,20 €,
    Hauptbahn (`usage=main`) 2,00 €, ab 200 km/h 3,50 €, Schmalspur 0,80 €, Straßenbahn 0,60 €.
    Zugfaktor = √(Masse / 100 t), mindestens 0,4 – ein Schienenbus zahlt gut die Hälfte, ein
    Intercity etwa das Doppelte eines Regionaltriebzugs.
  - Stationsentgelt je Halt nach Größenklasse: Klasse 1: 40 € … Klasse 7: 0,50 € (Straßenbahn ein
    Fünftel). Große Bahnhöfe sind lukrativ, aber teuer.
  - Die Gebühr geht an niemanden – das Netz bleibt öffentlich.
- 🟡 Reparaturen
- 🟡 **Freischaltungen:** regelmäßige Starts (Takt), Güterverkehr, Schnellzüge, Elektrozüge, Akkuzüge,
  historische Züge, automatische Reparatur an der Basis

**Einnahmen**
- ✅ **Fahrgeld** je Fahrgast und Teilstrecke: 0,60 € + 0,20 € je km **Luftlinie** (Umwege bringen
  nichts – Fahrgäste zahlen für ihr Ziel). Bezahlt wird beim Aussteigen, gutgeschrieben Halt für Halt.
- 🟡 Waren entsprechend
- 🟡 **Historische Züge / Sonderzüge** sind langsamer, bringen aber mehr Gewinn

**Abstimmung** (mit `cmd/econsim`, echte Stationsdaten, eingeschwungener Zustand): alte Straßenbahn
auf der Jenaer Linie Zwätzen–Göschwitz ≈ 160–230 € Gewinn je Fahrt, Schienenbus auf einer 16-km-
Nebenbahn mit Kleinstadt am Ende ≈ 160 €. Die ersten Fahrten bringen deutlich weniger (Versorgung 10 %).

## 7. Fahrgäste ✅

**Bahnhofsgröße** (nicht aus der Weichenanzahl – das überschätzt Umsteige- und Rangierbahnhöfe
wie Bebra). Entschieden: **nur OSM**, damit es auch außerhalb Deutschlands funktioniert.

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
- ✅ **Straßenbahn mit eigenen Schwellen** (19.000 / 11.500 / 8.300 / 6.900 / 5.100 / 2.000), so
  gewählt, dass sich die Haltestellen genauso auf die Klassen verteilen wie die Bahnhöfe. Mit den
  Bahn-Schwellen wären fast alle Haltestellen Klasse 6–7 gewesen.

Werte werden beim Import berechnet und im Netz-Inspektor prüfbar gemacht; im Spiel zeigt ein Klick
auf eine Halteposition Größe, Versorgung und Wartende nach Ziel.

**Erzeugung** ✅ (Gravitationsmodell, `internal/traffic`):

- ✅ **Nur zwischen verbundenen Stationen:** Ein gespeicherter Zuglauf **irgendeines Spielers**
  verbindet jeden seiner Halte mit allen späteren (Richtung zählt – die Rückfahrt ist ein eigener
  Zuglauf). Nur für diese Paare entstehen Fahrgäste.
- ✅ Station A „könnte“ α · Größe(A) Fahrten am Tag erzeugen, wenn sie überallhin verbunden wäre;
  Ziel D bekommt davon den Anteil, den seine Anziehung × Entfernungsfaktor an der Anziehung aller
  Stationen derselben Verkehrsart hat. Neue Verbindungen zu großen Zielen bringen also viel.
- ✅ **Fahrtzwecke mit Tagesgang:** Wohnen → Arbeit (morgens), Arbeit → Wohnen (nachmittags),
  Wohnen → Freizeit/Einkauf und zurück (tagsüber, am Wochenende doppelt), nachts fast nichts.
  Die Spielzeit (4×) hat Wochentage: Tag 0 ist ein Montag; ein Spieltag dauert 6 echte Stunden.
- ✅ **Entfernung:** sehr kurze Wege fährt kaum jemand mit der Bahn, lange werden seltener
  (Straßenbahn auf kürzere Wege abgestimmt).
- ✅ **Versorgung:** anfangs 10 % des Möglichen; jede Abfahrt an der Station hebt sie, volle
  Versorgung ab etwa 8 Abfahrten je Spieltag. Ohne Bedienung sinkt sie über einen Spieltag wieder.
- ✅ **Wartende verfallen** mit einer Zeitkonstante von 3 Spielstunden.
- ✅ **Einsteigen:** Ein Zug nimmt Wartende zu allen seinen späteren Halten mit, bis er voll ist
  (Sitz- + Stehplätze); reicht der Platz nicht, anteilig je Ziel.
- ✅ **Konkurrenz:** Wartende sind gemeinsam für alle Spieler – wer zuerst kommt, nimmt sie mit.
- ✅ **Umsteigen, auch zwischen Bahn und Straßenbahn:** Stationen im Umkreis von 300 m bilden einen
  Umsteigeknoten. Von den Ankommenden steigen 50 % (ein mögliches Ziel) bis 70 % (zehn und mehr) um
  und warten dann an der Station des Knotens, von der ihr neues Ziel erreichbar ist – nie zu einem
  Halt des Zuges, mit dem sie gekommen sind. Höchstens zweimal umsteigen.
  Vereinfachung: Die Vorgeschichte wird nur eine Fahrt weit gemerkt.
- ❓ **Zufriedenheit** der Fahrgäste

Technisch: *rechnen statt simulieren* – je Paar (A → Ziel) nur Anzahl und Zeitpunkt; nachgeführt
wird mit W(t) = W₀·e^(−Δt/τ) + r·τ·(1 − e^(−Δt/τ)) stundenweise. Ein Takt im Server (alle 2 s)
rechnet alle fälligen Halte aller Fahrten in zeitlicher Reihenfolge ab und bucht die Einnahmen. Der
Zustand wird jede Minute und beim Beenden in der Datenbank gesichert.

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
| 5 | Bahnhofsgröße (Einwohner, Flächennutzung, Freizeit, Preisklasse) | ✅ |
| 6 | Geld, Trassengebühr, Fahrgastmodell, Einsteiger-Ablauf | ✅ |
| 7 | Trassen und Konflikte, Störungen und Verschleiß | 🟡 als Nächstes |
| 8 | Freischaltungen (Takt, Güterverkehr, …) | 🟡 |
| – | Anmeldung über OAuth | 🟡 sobald Name/Domain feststehen |
