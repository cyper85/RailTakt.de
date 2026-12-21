# Spielkonzept

Lebendes Dokument: Hier stehen die Ideen und Entscheidungen zum Spiel. Es wird fortgeschrieben,
sobald etwas neu entschieden oder umgesetzt ist.

**Status:** ✅ umgesetzt · 🟡 entschieden, noch nicht umgesetzt · ❓ offen / Idee

Name: **RailTakt** (Nov. 2026; vorher Arbeitstitel *Trainsimulator*). Geprüft: keine bestehende Nutzung als
Firma, Spiel oder App gefunden; Domains `railtakt.de`, `.com`, `.eu`, `.game` (auch `rail-takt.*`) ohne
DNS-Einträge, also vermutlich frei – noch registrieren. Markenrecherche (DPMA, EUIPO) steht aus.
Im Code (Go-Modul, Repository, npm-Paket) bleibt der technische Name `trainsimulator`.
Logo: **Kreuzungsbahnhof** – ein eingleisiges Gleis teilt sich in zwei und läuft wieder zusammen, auf
jedem Gleis ein Zug (weiß und orange): die Begegnung, die man im Takt plant. Dunkelblauer Grund (#1e3a8a),
Akzent Orange (#f97316); Schriftzug „Rail“ dunkelblau (auf dunklem Grund weiß), „Takt“ fett orange.
Dateien in `web/` und `frontend/public/`: `icon.svg`, `favicon.svg` (dickere Striche für kleine Größen),
`logo.svg` / `logo-dark.svg` (mit Schriftzug), PNG `favicon-32.png`, `apple-touch-icon.png` (180 px),
`icon-512.png`. Verworfen: Gleiskreis als Zifferblatt (zu nah an Ein/Aus-Symbol) und Lok-Silhouetten
(als reiner Umriss nicht eindeutig als Bahn lesbar).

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
- ✅ **Stillgelegte, aufgelassene und im Bau befindliche Gleise** (`railway=disused|abandoned|construction|preserved`
  bzw. `disused:railway=*` usw.) kommen mit durch den osmium-Filter, werden aber nicht als Gleis importiert.
  Sie zählen nur an Weichen mit: Eine Weiche, deren Abzweig stillgelegt ist, ist in OSM richtig erfasst und
  keine Auffälligkeit `switch_degree` mehr (Dez. 2026: 716 → 82 Meldungen; bei den übrigen fehlt der Abzweig
  in OSM ganz oder trägt einen anderen Tag – noch nicht einzeln geprüft).
- ✅ **Baustellengleise befahrbar (Dez. 2026, „Variante B“, `internal/topology/construction.go`):**
  `railway=construction` + `construction=<Gleisart>` bzw. `construction:railway=<Gleisart>` werden als
  Gleis importiert, als **Baustelle** gekennzeichnet (`net.path.construction`, eigener Pfad durch einen
  Attributwechsel-Knoten) und mit **Langsamfahrstelle** (Straßenbahn/Stadtbahn 20, Schmalspur 30,
  Eisenbahn 40 km/h; höhere OSM-`maxspeed` wird begrenzt). Grund: In OSM sehen Sanierungen wie
  Neubauten aus; ohne sie zerfiel z. B. das Leipziger Straßenbahnnetz. Haltestellen auf Baustellengleisen
  zählen auch mit Präfix (`disused:`/`construction:` für railway, public_transport, name, ref …) –
  nur dort, damit echte stillgelegte Haltepunkte draußen bleiben. Karte und Inspektor: gestrichelt;
  Planer: „🚧 Baustelle“ an der Option. Thüringen-Rechteck (mit Leipzig): 82 Pfade, 21 km.
- ✅ Netz-Inspektor: Nur OSM-IDs sind Links (`osm_id`, `node_id`, `from_node`/`to_node`, `id` nur bei Knoten) –
  die eigene Nummer einer Auffälligkeit, eines Pfads oder einer Station führte sonst auf einen fremden OSM-Punkt.
- ✅ **Standseilbahnen** (Nov. 2026, `railway=funicular`, z. B. Oberweißbacher Bergbahn Obstfelderschmiede –
  Lichtenhain): importiert und auf der Karte gestrichelt (türkis), im Inspektor als „Standseilbahn“. Für
  Züge nicht befahrbar (keine Übergänge, keine Haltepositionen, keine Basen). Ausgelassen: private
  Anlagen, Schlittenbahnen, Schrägaufzüge für Fußgänger. Sie **verbinden ihre Tal- und Bergstation**
  (`network.FunicularLinks`: nächste Fahrgaststation bis 300 m am jeweiligen Ende):
  - Fahrgäste: beide Stationen bilden einen Umsteigeknoten wie Nachbarbahnhöfe (Fahrzeit der Bergbahn
    nicht eingerechnet) – so ist die Flachstrecke Lichtenhain–Cursdorf an die Schwarzatalbahn angebunden.
  - Güter: wie eine Umladestelle (9c), aber ohne Spurwechsel – der Wagen fährt auf der Güterbühne mit:
    30 Spielminuten, keine Umladegebühr; nur wenn die beiden Stationen in verschiedenen Güternetzen liegen.
  - Offen: Zahnradbahnen (`rack=*`) sind normale Gleise – dort sollten nur Zahnradfahrzeuge fahren
    dürfen. Eigene Zahnradbahn-Züge gibt es seit Dez. 2026 (Wendelstein, Zugspitze), die Zahnstange
    selbst prüft das Spiel noch nicht.
- ✅ **Haltepositionen** über eine Fallback-Kette: OSM-`stop_position` → Bahnsteig auf angrenzende
  Gleise projiziert → Bahnhofspunkt auf nahe Streckengleise (gleiche Gleisart).
  Sonderfälle: Bus-`stop_area`s, falsch getaggte Bussteige, Duplikate gleichen Namens, benachbarte
  Stationen werden erkannt.
- ✅ **Stationsnamen** (Dez. 2026, `groupName` in `internal/topology/stations.go`): maßgeblich ist
  der `name` des Bahnhofsobjekts (`railway=station`/`halt`, `public_transport=station`), ohne
  Bahnhofsobjekt der häufigste Name der Haltepositionen, erst zuletzt der Name der `stop_area`. Die
  `stop_area`-Namen stammen oft von Verkehrsverbünden in eigener Schreibweise – „Hp. Freital-Deuben“,
  „Cloppenburg, Bahnhof“, „Berlin, S Wedding“ oder nur „Hauptbahnhof“ für Chemnitz Hbf –, bis dahin
  hatten sie Vorrang (gut 1 000 Bahnhöfe falsch benannt). Kommt der Name aus der `stop_area`, fallen
  Zusätze wie „Hp.“, „Bf.“, „Bhf.“, „Haltepunkt“, „Bahnhof“ vorn und „, Bahnhof“, „ Bf“ hinten weg.
  Steht so ein Zusatz am Bahnhofsobjekt selbst („Hp Gitterseer Straße“), bleibt der Name – das ist in
  OSM zu korrigieren; der Netz-Inspektor meldet es als Auffälligkeit `station_name_marker`. Örtliche
  Namen, die in OSM wirklich so heißen (U-Bahnhof „Hauptbahnhof“ in Frankfurt, „Wedding“), bleiben.
  Basen ziehen nach einem Import den aktuellen Stationsnamen nach.
- ✅ **Verkehrsart einer Station:** `station=train` bzw. `train=yes` (ohne `tram`, `light_rail`,
  `subway`) am Bahnhofsobjekt macht sie zum Eisenbahn-Bahnhof, auch wenn die `stop_area` zuerst einen
  Straßenbahnhalt nennt; bis Dez. 2026 entschied dann die erste Halteposition, und Chemnitz Hbf,
  Jena-Göschwitz, Jena Paradies, Augsburg Haunstetterstraße und Reinhardsbrunn-Friedrichroda waren
  Straßenbahn-Stationen. Haltepositionen an Straßenbahngleisen eines Bahnhofs bilden eine eigene,
  gleichnamige bzw. nach ihren Haltepositionen benannte Straßenbahn-Station (im Netz 60 Fälle).
  Straßenbahnhalte an Eisenbahngleisen (Kölner Rheinuferbahn) bleiben Straßenbahn. Eine Stadtbahnstation
  (`station=light_rail`) mit `tram=yes` ist nur dann Straßenbahn, wenn auch eine ihrer Haltepositionen es
  sagt (Bonn, Köln); sonst richtet sie sich nach dem Gleis wie ihre Nachbarn (Dez. 2026: Stuttgart
  Hölderlinplatz und Plieningen waren als einzige Straßenbahnhalte zwischen lauter Stadtbahn-Bahnhöfen
  eingestuft, bekamen so das Einzugsgebiet für sich allein und Hölderlinplatz Klasse 1).
- ✅ **Gleisnummern** der Haltepositionen aus `railway:track_ref` oder `local_ref`; steht sie nur in
  `ref` (sieht aus wie ein Gleis: „2“, „12a“), wird sie übernommen – das betrifft gut 800 Bahn-
  Haltepositionen (z. B. Jena West Gleis 2). Der Netz-Inspektor meldet das als Auffälligkeit
  `track_ref_in_ref` (in OSM besser `local_ref`), außerdem `track_ref_missing`: Halteposition ohne
  Gleisnummer, obwohl andere desselben Bahnhofs eine haben (Haltepunkte an einem Gleis mit je einer
  Halteposition pro Richtung brauchen keine und werden nicht gemeldet).
- ✅ **Gleichnamige Stationen** derselben Verkehrs- und Gleisart bis 300 m Abstand werden eine
  Station (wie der Umsteigeradius) – typisch je Fahrtrichtung ein eigener Haltestellenbereich
  (Erfurt Universität 106 m, Baumerstraße 138 m; im Netz 39 solche Paare). Sonst bekäme jede
  Richtungshälfte nur ihr halbes Einzugsgebiet und damit je Richtung nur die halbe Nachfrage.
  Verschieden benannte Stationen werden weiterhin nur sehr nah (Straßenbahn 100 m) zusammengefasst.
- ✅ **Signale:** OSM-Haupt-/Kombinationssignale plus virtuelle Blocksignale vor Weichen und hinter
  Haltepositionen (nicht bei Straßenbahnen – Fahren auf Sicht). Virtuelle Signale stehen 50 m vor
  der Weiche, also vor dem Grenzzeichen (vorher 10 m – zur Anzeige; der Betrieb rechnet selbst, s. §10).
- ✅ **Bahnhofsbereiche (Vorfeld-Zonen)** aus der Weichendichte: Weichen < 300 m auseinander,
  Bahnsteiggleise bis 1 500 m; Rangier-/Anschlussgleise trennen Zonen, ein Gleis mit Halt verbindet
  immer. Ein Bahnsteiggleis legt nur Weichen derselben Station zusammen: gleicher Name oder ein
  Zusatz für Gleise oder Ebene („Gl. 27-36“, „(tief)“, „Bahnhof“). Andere Zusätze sind eigene
  Stationen – „Norddeich Mole“ ist nicht „Norddeich“ (Dez. 2026: der bloße Namensanfang hatte beide
  in eine Zone gelegt, mit nur einem Halt pro Zone).
- ✅ Zwei Datenschichten: abgeleitete OSM-Daten (bei jedem Import neu) und eigene Ergänzungen/
  Korrekturen (`custom`) bzw. Spielstand (`game`), die Neuimporte überleben.
  **In der OSM-Datenbank selbst wird nichts geändert.**
- ❓ **Stillgelegte Strecken** (Reaktivierung): Anschluss ans Netz und fehlende Stationen müssten
  in unseren Daten ergänzt werden.

## 3. Zugläufe planen

- ✅ **Keine automatische Wegsuche auf freier Strecke:** Der Spieler entscheidet an jeder Weiche.
- ✅ **In Bahnhofsbereichen** wählt er nur Halt (festes Gleis, **beliebiges Gleis** oder Durchfahrt)
  und Ausfahrt; den Weg durch die Weichen sucht eine Wegsuche (später: der Betrieb dynamisch).
  Seit Dez. 2026 ist **„Gleis egal“ Standard** für neue Zugläufe: Start und Halte, die in der Karte
  angeklickt werden, bekommen es, sofern die Station im Bereich mehrere Gleise hat. Ein festes Gleis wählt
  man in der Liste („Halten an … Gleis 2“) oder mit „festes Gleis“ – etwa, wenn das Gleis die Weiterfahrt
  bestimmt (z. B. Jena-Göschwitz). Bestehende Zugläufe wurden nicht umgestellt.
- ✅ **„Gleis egal“ (dynamisches Gleis)** an Start, Ziel und Halten im Bahnhofsbereich, sofern
  die Station dort mehrere Gleise hat. Die Stationsliste des Planers zeigt wie das Bearbeiten auch die
  im Bereich nur durchfahrenen Stationen (je Station und Durchfahrt ein Eintrag, der gewählte Halt hat
  Vorrang), damit man dort nachträglich einen Halt setzen kann. Umschalten in der Stationsliste des Planers („Gleis egal“
  bzw. „festes Gleis“) oder beim Halt über „beliebiges Gleis“. Der Plan merkt es sich, auch am
  Start, damit es einen Neuimport übersteht. Im Betrieb (`network.TrackVariants`; Einzelfahrten:
  `planTracks` bei der Abfahrt, Umläufe: einmal beim Speichern im Umlaufplan, siehe 3 – dann gegen den
  Fahrplan statt gegen die aktuelle Belegung):
  - **Start:** Der Zug fährt von dem Gleis ab, auf dem er steht, zur geplanten Ausfahrt.
  - **Halt unterwegs und Ziel:** Für jedes Gleis der Station wird der Weg mit gleicher Einfahrt und
    Ausfahrt gebucht. Gefahren wird die Variante mit der frühesten Ankunft, bei Gleichstand das
    geplante Gleis.
  - **Im Umlauf:** Beginnt der nächste Zuglauf auf festem Gleis im selben Bahnhof, zählt dieses
    Gleis am Ziel 10 Minuten Vorteil – dort wendet der Zug direkt. Beginnt er auf „Gleis egal“,
    fährt er einfach vom Ankunftsgleis ab. So finden endender und beginnender Zuglauf ein
    gemeinsames Gleis.
  - Die Fahrt speichert den tatsächlich gefahrenen Weg (Anzeige, Standort, nächste Abfahrt).
  - **Bedingung für jedes andere Gleis** (Dez. 2026, `Graph.haltVariants`): gleiche Station im selben
    Bereich, gleiche Einfahrt, gleiche Ausfahrt – und gewendet wird dort nur, wenn der Zuglauf auch am
    geplanten Gleis wendet. Vorher ließ „Gleis egal“ auch ein Gleis zu, das nur mit einer Wende zur
    Ausfahrt führte.
- ✅ Ausfahrten: je Ausfahrtsgleis eine Option (der Weg durch die Weichen bis dorthin ist der
  kürzeste). Führen parallele Gleise zum selben Ziel, steht „rechtes Gleis“ / „linkes Gleis“ (in
  Fahrtrichtung) dabei, das rechte zuerst (bei drei und mehr: „ganz rechts“, „2. Gleis von
  rechts“, …). Früher wurden sie zusammengefasst – dann landete man u. U. auf dem Gegengleis, was
  mit der Trassenbuchung Gegenverkehr blockiert. Auch Ausfahrten, die gleich wieder in denselben
  Bereich führen (der Bereich umschließt ein Gleisstück), werden angeboten.
- ✅ **Durchfahrt über ein bestimmtes Gleis** (30. 11. 2026, z. B. Bad Berka über das Überholgleis):
  Führen bis zu 4 Wege durch den Bereich zur selben Ausfahrt (`Graph.zoneRoutesTo`, ohne bloße Umwege),
  bietet der Planer je Gleis eine Option („über Gleis 2“, „über Gleis ohne Bahnsteig (Überholgleis)“) und
  **„Gleis egal“**: Der Betrieb nimmt das freie Gleis (`Route.AnyPass` = Einfahrtsposition,
  `network.passVariants`; wie beim Halt mit beliebigem Gleis bei der Abfahrt bzw. im Umlaufplan gewählt).
- ✅ **Weg selbst wählen** (in jedem Bahnhofsbereich, gedacht für große Bahnhöfe mit mehr als 4 Wegen):
  im Bereich Weiche für Weiche wie auf freier Strecke; an Haltepositionen „Hier halten“ oder Haken in
  der Liste; „zurück zur Auswahl“ kehrt zu Halt und Ausfahrt zurück.
- ✅ **Rangierwende** (Dez. 2026, `Graph.CanShunt`): Rangierfahrten nur in Bahnhofsgleisen – wie in der
  Wirklichkeit. Beim selbst gewählten Weg darf an **jedem Knoten eines Bahnhofsbereichs** gewendet werden
  (der Planer hält dort an jedem Knoten an), außerdem an Knoten, an denen nur **Nebengleise** zusammenkommen –
  Rangier-, Abstell- und **Anschlussgleise** (`service=yard|siding|spur`): Gütergleise am Rand erfasst der Bereich
  nicht immer, und Anschlussbahnen mit eigenen Weichen im Werk werden ohnehin rangiert (z. B. Nordbrand
  Nordhausen: vier Werksweichen außerhalb des Bahnhofsbereichs). Nie an einem Knoten mit Streckengleis; dort wie
  bisher nur an Haltepositionen und Gleisenden. Damit geht die **Sägefahrt**: über die Weiche hinaus, wenden, ins rückwärts abzweigende
  Ladegleis drücken (Schiebefahrt bis 3 km, 25 km/h); auf dem Rückweg setzt die Lok im Bahnhofsbereich um.
  Beim Losschicken prüft das Spiel, ob der **ganze Zug hinter der Weiche** steht, an der er nach dem Wenden
  abbiegt („Rangierwende in Leinefelde: Der Zug (180 m) passt nicht hinter die Weiche – dort sind nur 120 m
  Platz“). Rangierwenden sind Betrieb, kein Halt (die Regel „Wenden im Bereich nur am Halt“ gilt nur an
  Haltepositionen). Automatische Wegsuchen wenden weiterhin nur an Haltepositionen und Gleisenden.
- ✅ **Umsetzen in der Gleisharfe** (Dez. 2026, `Graph.CanRunAround`): Die Lok setzt nicht nur im Bahnhofsbereich um,
  sondern auch an einer Weiche, an der nur Nebengleise zusammenkommen (das Nachbargleis dient als Umfahrgleis) –
  für Ladestellen ohne Personenbahnhof wie Ebeleben (Gütergleise, kein Bahnhofsbereich). Fährt ein geschobener
  Zug auf die Strecke oder würde er weiter als 3 km geschoben, setzt die Lok in der zuletzt passierten
  Gleisharfe um (8 min); gibt es keine, bleibt die Meldung „Schiebefahrt … keine Stelle zum Umsetzen“.
- ✅ **Betriebshalt** (1. 12. 2026, `Route.OpHalts`, rotes Achteck wie ein Stoppschild): im Fenster „Zuglauf
  bearbeiten“ per Klick auf den Fahrweg in einem Bahnhofsbereich setzen (auch auf einem Überholgleis ohne
  Bahnsteig), erneuter Klick entfernt ihn. Der Zug hält dort **ohne Fahrgast- und Güterwechsel, ohne
  Stationsentgelt und ohne Haltezeit** – nur, um zu warten (Kreuzung, Überholung). Technisch ein Halt mit
  Kennzeichen: Wartezeiten, Bildfahrplan und Trassenbuchung funktionieren wie an jedem Halt. Je Durchfahrt
  eines Bereichs ein Halt (Bahnsteig- oder Betriebshalt), nie Start oder Ziel, nicht „Gleis egal“. Der
  Fahrweg ändert sich nicht – deshalb auch bei Zugläufen in einem Umlauf erlaubt. Im Plan als `OpHalt` am
  Bereich (übersteht den Neuimport), in der Halteliste als „Betriebshalt <Bereich>“.
  Der Klick trifft das **Gleisstück** des Fahrwegs (ein Überholgleis hat meist keine Zwischenknoten); der
  Halt gehört zum Knoten an seinem Ende – meist die Ausfahrweiche. Der Zug hält deshalb **davor**: Zugspitze
  50 m vor dem Knoten (`opHaltClear`), höchstens bis zum Anfang des Gleisstücks – die Weiche bleibt frei.
  Das Achteck steht in der Mitte des Gleisstücks.
- ✅ **Kreuzungsstellen im Bildfahrplan:** ein Bahnhofsbereich mit zwei Bahnsteiggleisen **oder** mit
  mindestens zwei Weichen (Überholgleis ohne Bahnsteig). Dort lassen sich Wartezeiten an Halten und
  Betriebshalten ziehen. Vorher zählten nur Bereiche mit zwei Haltepositionen.
- ✅ **Gewählter Weg übersteht den Neuimport:** Weicht der Weg durch einen Bereich vom kürzesten ab
  (bestimmtes Gleis, selbst gewählt), steht er Schritt für Schritt im Plan (`Item.Via`); lässt er sich
  nicht mehr nachfahren, gilt der kürzeste. Vorher wurde aus jeder Durchfahrt beim Nachbau
  stillschweigend der kürzeste Weg.
- ✅ **Keine Scheinentscheidungen:** Gibt es nur eine Möglichkeit – auf freier Strecke oder in einem
  Bahnhofsbereich mit nur einer Ausfahrt und ohne Halt –, fährt der Planer selbst weiter bis zur
  nächsten echten Entscheidung. „Rückgängig“ nimmt das zusammen mit dem eigenen Klick zurück.
- ✅ Wenden an Haltepositionen und Gleisenden.
- ✅ **Darstellung:** Der schon gewählte Weg ist dunkel und schmal und liegt unter den farbigen
  Optionen – so bleiben die Vorschläge auch bei Rundläufen (Weg und Option auf demselben Gleis) gut
  erkennbar; die hervorgehobene Option liegt ganz oben.
- ✅ **Stabile Speicherung:** gespeichert werden nur die Absichten (Weiche X Richtung Y, Zone: Halt +
  Ausfahrt), verankert an OSM-Nodes. Nach einem Neuimport wird der Zuglauf nachgebaut; klappt das
  nicht, wird er mit Begründung als „prüfen“ markiert. Der Ersatz-Nachbau über die Wegpunkte
  (`ResolveLoose`) findet eine gespeicherte Ausfahrt auch mitten in einem Gleisstück – verschieben
  sich Bereichsgrenzen, endet dort womöglich keins mehr (Norddeich, Dez. 2026). Halte sind dabei
  Pflicht, Weichenrichtungen, Ausfahrten und Wendepunkte nur Hinweise: Ein unerreichbarer Hinweis wird
  ausgelassen, statt den Zuglauf aufzugeben – ob der Weg derselbe blieb, entscheidet der
  Längenvergleich (±5 %). Ist eine gespeicherte Halteposition verschwunden (in OSM ersetzt), kommen die
  gleichnamigen im Umkreis von 300 m in Frage; welche, entscheidet der Weg. Halte „beliebiges
  Gleis“ finden ihre Gleise über den Namen und über die Station der gespeicherten Halteposition –
  Namen ändern sich bei einem Import (Emden Hauptbahnhof → Emden Hbf). Findet auch er keinen
  Weg, legt ⤳ den Fahrweg im Planer ab dem bisherigen Starthalt neu an (`start_node` in der
  Zuglauf-Liste, die bisherigen Halte als Vorlage); im Umlauf mit gleich vielen Halten. Gibt es den
  Starthalt nicht mehr, springt die Karte zu seiner alten Lage und der Spieler klickt einen neuen an –
  bearbeitbar ist jeder Zuglauf auf „prüfen“. Der Umlauf steht still, bis der Spieler korrigiert hat
  (bewusst: kein Weiterfahren auf einem Vorschlag, Entscheidung Dez. 2026).
- ✅ **Bearbeiten** (✎ in der Zugläufe-Liste, Seitenfenster): Name ändern und Halte auf dem
  bestehenden Fahrweg ein- und ausschalten – das Fenster listet alle Haltestellen auf dem Weg mit
  km ab Start, Start und Ziel bleiben fest. Der Server baut Plan und Zuglauf neu
  (`Graph.WithHalts`, `PATCH /api/routes/{id}`): Durch Bahnhofsbereiche führt der Weg mit Halt zum
  gewählten Gleis, ohne Halt den kürzesten Weg zur selben Ausfahrt. Je Durchfahrt durch einen
  Bereich ist nur ein Halt möglich – das wird am Ergebnis geprüft und sonst abgelehnt. Gilt ab
  der nächsten Abfahrt. Anlass: ein im Planer versehentlich durchfahrener Halt (Erfurt Klinikum).
- ✅ **Fahrweg nachbearbeiten** (⤳ in der Zugläufe-Liste): öffnet den Zuglauf im Planer. Dort
  lässt er sich an der Spitze verlängern, und jeder Halt hat ✂ „ab hier neu planen“ (alles
  danach wird verworfen, rückgängig machbar). Zum Speichern gibt es zwei Wege:
  - **Speichern** überschreibt den Zuglauf (`PUT /api/routes/{id}`). Die ID bleibt, damit auch
    Statistik und Zuordnung. Gilt ab der nächsten Abfahrt.
  - **Als neue Variante speichern** legt einen zusätzlichen Zuglauf an, das Original bleibt.
    Bei unverändertem Namen wird „(Variante)“ angehängt.
- ✅ **Zugläufe in Umläufen:** Die Liste zeigt bei jedem Zuglauf, in welchen Umläufen er fährt;
  ein Link öffnet den Umlauf im Reiter Takt.
  - Der Fahrweg solcher Zugläufe ist gesperrt, weil der Umlauf mit seinen Anschlüssen und seiner
    Umlaufzeit darauf geprüft ist. Der Server lehnt das Überschreiben ab.
  - Möglich bleibt ⧉ „als Variante bearbeiten“: Die Variante lässt sich danach im Umlauf
    austauschen.
  - Name und Halte (✎) bleiben auch im Umlauf änderbar.
- 🟡 Die **Rückfahrt ist ein eigener Zuglauf** (bewusst so, siehe Abschnitt 5).
- ✅ Manuelles Festlegen des Weges durch einen Bahnhofsbereich: „Weg selbst wählen“ (Weiche für Weiche) und
  bei der Durchfahrt die Wahl des Gleises bzw. „Gleis egal“ – siehe oben bei der Planung im Bahnhofsbereich.

## 4. Züge

- ✅ Züge werden aus **Einheiten** zusammengestellt: Loks, Triebzüge, Wagen, Steuerwagen
  (aktuell 123 Typen bzw. Teile und 90 Vorlagen; die Güterwagen siehe Abschnitt 9).
- ✅ **Nur noch reale Personenfahrzeuge (Nov. 2026):** Einsteigerzug der Eisenbahn ist das
  **Ferkeltaxi (DR VT 2.09)** – 13,55 m, 21,7 t, 132 kW, 90 km/h, 55 Sitzplätze, bis Doppeltraktion,
  vierfacher Verschleiß wie T57/B57 (ersetzt den Schienenbus). Entfernt: Standard-Niederflur-
  Straßenbahn samt Beiwagen und die Vorlagen „Regionalexpress (Wendezug)“ und „Intercity“. Der
  allgemeine Diesel- bzw. Elektrotriebzug heißt jetzt nach seinem Vorbild **Alstom Coradia LINT 41
  (BR 648)** bzw. **Stadler FLIRT** (gleiche Werte; LINT-Leistung auf reale 2 × 335 kW). Bestand wird
  beim Serverstart übersetzt (`replacedUnits`: Schienenbus → Ferkeltaxi, Niederflurbahn → Variobahn).
  Die allgemeinen Loks und Wagen (E-Lok Regional/Fernverkehr, Doppelstock-, Reisezugwagen) bleiben
  als Bausteine.
- ✅ **Regionalfahrzeuge (Nov. 2026):** Werte aus Hersteller-/Betreiberdaten, wo nicht belegt
  Erfahrungswerte (im Code markiert).

  | Fahrzeug | Bauart | Länge | Leistung | km/h | Freischaltung |
  |---|---|---|---|---|---|
  | Stadler Regio-Shuttle RS1 (BR 650) | einteilig, Diesel, bis 5-fach | 25,5 m | 514 kW | 120 | – |
  | Alstom Coradia A TER (BR 641) | einteilig, Diesel, bis 3-fach | 28,9 m | 514 kW | 120 | – |
  | Bombardier RegioSwinger (BR 612) | 2-teilig, Diesel, bis 3-fach | 51,75 m | 1.120 kW | 160 | – |
  | Bombardier Talent 2 (BR 442) | 2- bis 6-teilig, Gelenk | 40,1–104,5 m | 2.880 kW (5-tlg.) | 160 | Elektro |
  | Bombardier Talent 3 | 3- bis 6-teilig, Gelenk | 56,2–104,5 m | 2.020 kW (3-tlg.) | 160 | Elektro |
  | Siemens Mireo | 3- bis 5-teilig, Gelenk | 69,9–116,5 m | 2.600 kW (3-tlg.) | 160 | Elektro |
  | Siemens Mireo Plus B | 2-teilig, Akku | 46,6 m | 1.700 kW | 160 | Elektro |
  | Twindexx Vario Mittel-/Steuerwagen | Doppelstock | 26,8 / 27,3 m | – | 160 | – |

  Der Akkuzug (`Traction: "battery"`) fährt auch ohne Fahrdraht, höchstens 80 km am Stück
  (`BatteryKm`, siehe „Stromsysteme“ unten); die Neigetechnik der BR 612 bildet das Spiel nicht ab. Vorlagen: je Länge,
  dazu „Regionalexpress Twindexx Vario (Wendezug)“ (E-Lok + 4 Mittelwagen + Steuerwagen) und
  „Regio-Shuttle RS1 in Doppeltraktion“. Die klassischen Doppelstockwagen gab es schon.
- ✅ **Schnellzüge (Nov. 2026, Freischaltung „Schnellzüge“):**

  | Fahrzeug | Bauart | Länge | Plätze | Leistung | km/h |
  |---|---|---|---|---|---|
  | Siemens ICE 4 (BR 412) | 7, 12 oder 13 Wagen, bis 2× 7-teilig | 201 / 345 / 374 m | 553–1.027 | 9,9 MW (12-tlg.) | 250 |
  | Hitachi Frecciarossa 1000 | 8 Wagen, bis 2-fach | 202 m | ≈ 490 | 9,8 MW | 300 |
  | Eurostar e320 (Siemens Velaro) | 16 Wagen | 398 m | ≈ 960 | 16 MW | 320 |
  | Stadler Smile (SBB Giruno) | 11 Wagen, bis 2-fach | 202 m | ≈ 480 | 6 MW | 250 |
  | Alstom TGV M (Duplex) | 2 Triebköpfe + 5/7/9 Doppelstock-Mittelwagen, bis 2-fach | 154–246 m | 560–1.010 | 8 MW | 320 |
  | Talgo 230 | Gelenkwagenzug, 13 oder 17 Wagen + Lok (wie ICE L) | 190 / 242 m mit Lok | ≈ 455 / 595 | Lok | 230 |
  | ÖBB Railjet | Taurus + 6 Wagen + Steuerwagen | 205 m | ≈ 410 | 6,4 MW | 230 |

  Neue Loks: Siemens Vectron AC (BR 193) und Siemens Taurus (ÖBB 1116), je 6,4 MW, 230 km/h.
  Neu im Modell: **Triebköpfe** (`PowerEnds`: nur die Endteile haben Antrieb und keine Plätze) und
  **lokbespannte Gelenkwagenzüge** (`Hauled`: Wagen + Steuerwagen, eine gewöhnliche Lok darf davor).
  Massen von TGV M und Talgo sowie die Railjet-Wagen sind Erfahrungswerte. „TGV M einfach und
  duplex“: den TGV M gibt es nur als Doppelstockzug – „einfach“ ist hier die Einzeltraktion, dazu
  eine Vorlage in Doppeltraktion (ebenso ICE 4 2× 7-teilig).
- ✅ **Moderne Dieselloks:** Bombardier TRAXX P160 DE (BR 246: 2.200 kW, 84 t, 18,9 m, 160 km/h) und
  die Zweikraftlok Siemens Vectron Dual Mode (BR 248: 2.400 kW, 90 t, 20 m, 160 km/h; `Traction:
  "dual"` – braucht keinen Fahrdraht). Vorlagen „Regionalexpress Diesel (TRAXX P160 DE, Wendezug)“
  und „Intercity mit Vectron Dual Mode“.
- ✅ **Umbauen** (an-/abhängen, umsortieren), **Verkaufen** und **neue Züge** nur an einer Basis.
- ✅ **Kaufen an der Basis:** Direkt in der Auswahl stehen nur wenige **fertige Züge** je Verkehrsart
  (Einsteiger und typische Züge, Feld `Shop` der Vorlage) und die eigene **Schnellauswahl** („Meine
  Züge“). Alles andere stellt man im **Zug-Editor** („Zug zusammenstellen …“) aus einzelnen Fahrzeugen
  zusammen – mit Live-Prüfung (Kupplung, Länge, Antrieb über `POST /api/trains/check`), Kennzahlen und
  Preis. Aus dem Editor kauft man direkt (er bleibt für weitere Käufe offen) oder speichert die
  Zusammenstellung als Schnellauswahl (`game.player_preset`, höchstens 40, nur für den Spieler selbst
  sichtbar; auch aus dem Umbau-Editor). Die übrigen Vorlagen bleiben für die Zugnamen.
- ✅ **Fahrzeugkatalog im Editor** (Kauf und Umbau): scrollbare Liste statt Dropdown – oben die
  Vorlagen (ganzer Zug, „übernehmen“), darunter die einzelnen Fahrzeuge mit Draufsicht, Kennzahlen und
  Knöpfen „◀ +“ / „+ ▶“ (vorne/hinten anhängen). Kennzeichen: **↔ Zweirichtung**, **→ Einrichtung**,
  Beiwagen/Wagen/Teil ohne Führerstand, Lok, Steuerwagen; je Zug **↔ wendefähig** bzw. **→ nur
  Wendeschleifen** (Eisenbahn: Wendezug / Lok muss umsetzen) – auch in der Schnellkauf-Auswahl der
  Basis. Filter: Suche, Richtung, Hersteller, **Antrieb** (⚡ mit Fahrdraht / ohne Fahrdraht – Diesel, Dampf,
  Zweikraft, Akku; Wagen passen zu beidem), nur verfügbare, **nur Güterzüge** (Vorlagen mit Güterwagen, Loks,
  Güterwagen) – sie bleiben beim Neuzeichnen erhalten.
- ✅ **Gelenkfahrzeuge aus Teilen** (`internal/game/modules.go`): Kopfteil (Führerstand vorn),
  Mittelteile, Endteil. Die Karte zeichnet jedes Teil einzeln ohne Abstand → die Fahrzeuge knicken in
  Kurven an den Gelenken; beim Wenden drehen sich die Teile mit. Familien und **reale Längen**:

  | Familie | Teile | Länge | Endteil |
  |---|---|---|---|
  | Gotha G4-65 | 2 | 21,7 m | ohne Führerstand |
  | Tatra KT4D (bis 3-fach) | 2 | 19 m | ohne Führerstand |
  | Tatra KT8D5 (bis 2-fach) | 3 | 30,3 m | mit Führerstand |
  | Stadler Variobahn | 5 / 7 | 31,5 / 42 m | wählbar |
  | Stadler Tina (Darmstadt, Gera) | 5 | 44 m | wählbar (real: Einrichtung) |
  | Stadler Tango (bis 2-fach) | 3 / 5 | 28,2 / 46,2 m | wählbar |
  | Alstom Citadis (302 / 402) | 5 / 7 | 32,4 / 44 m | wählbar |
  | Alstom Flexity Classic (Dresden D8DD / D12DD) | 3 / 5 | 30 / 45 m | wählbar |
  | Alstom Coradia LINT 41 (BR 648, bis 3-fach) | 2 | 41,8 m | mit Führerstand |
  | Stadler FLIRT (bis 2-fach) | 3–6 | 58,6–106,9 m | mit Führerstand |
  | Schwebebahn Wuppertal Generation 15 / GTW 72 | 3 | 24 m | mit Führerstand |

  - **Regel für neue Fahrzeuge** (Dez. 2026): Ein Gelenkfahrzeug – Teile auf einem Gelenk oder
    Jakobs-Drehgestell, im Betrieb nicht trennbar (Gelenkstraßenbahn, Gelenktriebwagen der Schwebebahn,
    Triebzug) – kommt immer als Familie in den Baukasten, auch bei nur einer realen Länge. Einzelne
    Wagen, die gekuppelt fahren (Trieb- mit Beiwagen, Doppelkabine), sind je ein eigenes Fahrzeug mit
    einer Vorlage für den Verband. Nie mehrere Wagen oder Teile als ein Fahrzeug mit einem Bild: Die
    Karte zeichnet jedes Teil einzeln, nur so knickt der Zug in Kurven und sieht echt aus.
  - Plätze, Masse, Leistung und Preis je Meter aus einer Referenzausführung verteilt.
  - **Endteil mit Führerstand** (Zweirichtung): −6 Sitz-, +3 Stehplätze, +20 % Preis, +0,5 t.
    Türseiten/Bahnsteigseite bilden wir bewusst nicht ab.
  - Prüfung: je Fahrzeug Kopfteil + Mittelteile + Endteil in einer realen Länge, Mehrfachtraktion je
    Familie begrenzt. Straßenbahnen halten mit der Mitte des ersten Wagens – bei Gelenkwagen des Kopfteils.
  - **Vorlagen** für jede Länge und Richtung („Stadler Variobahn (7-teilig, Einrichtung)“); die
    Standardausführung behält die alte Vorlagen-ID.
  - **Bestand:** Beim Serverstart werden frühere Einzel-Einheiten in Fahrzeugen und Schnellauswahl
    einmalig in Teile übersetzt (`ExpandLegacy`, `store.MigrateCompositions`): Tina/Flexity
    Einrichtung, Variobahn/Citadis/Tango/KT8D5/Niederflur Zweirichtung, Regio-Triebzüge 2- bzw.
    4-teilig.
  - Grafiken der Teile: `go run ./cmd/unitsvg` (aus den Familiendaten erzeugt).
- ✅ **Umbau mit Teilen** (Dez. 2026, `internal/game/rebuild.go`, `frontend/src/parts.ts`): Im Umbau-Editor
  steht unter „Teile umbauen“ je Gelenkfahrzeug **Länge** (nur reale Teilzahlen) und **Endteil** (mit/ohne
  Führerstand, wo es beide gibt); die Mittelteile setzt das Spiel an die richtige Stelle.
  - Kosten: neue Teile zum Neupreis, ausgebaute zum Restwert (60 %) – wie jeder Umbau (`RebuildCost`);
    Endteil tauschen = neues voll, altes zum Restwert. Dazu **Werkstattgebühr 5 % des Neupreises** des
    umgebauten Fahrzeugs (`PartsFee`, eigene Buchung „Werkstatt: Umbau …“, ohne Ereignisrabatt).
  - **Werkstattzeit** wie nach einem Ausfall (`RepairDuration`, Zustand bleibt); so lange kein Losschicken
    und kein weiterer Teile-Umbau.
  - **Nicht im Umlauf** (Server lehnt ab, Editor warnt).
  - Als Teile-Umbau zählt: Gelenkfahrzeuge, die nicht unverändert in alt und neu vorkommen, je Familie
    paarweise (`PartsRebuild`) – ganze Fahrzeuge an-/abkuppeln oder umsortieren kostet keine Gebühr.
  - Familien für den Editor: `/api/units` → `families`, `parts_fee_share`. Tests: `rebuild_test.go`,
    `parts.test.ts`.
- ✅ **Basen-Übersicht:** Jede Basis ist einklappbar (bei einer Basis offen); die Kaufauswahl merkt
  sich je Basis den zuletzt gewählten Zug.
- ✅ **Zugnamen** folgen der Zusammenstellung: Name der passenden Vorlage, sonst die Fahrzeuge kurz
  aufgezählt („Gotha T57 + 2× Gotha B57“), plus laufende Nummer. Nach einem Umbau passt sich der Name
  an, die Nummer bleibt („Gotha G4-65 7“ → „Gotha T57 + 2 B57 + T57 7“).
- ✅ **Einfache Physik:** Anfahren mit min(Haftreibung, Leistung / (Masse · v)), konstante Bremsung,
  Höchstgeschwindigkeit = langsamstes Fahrzeug bzw. Strecke (OSM-`maxspeed`). Steigungen bewusst
  nicht (selten getaggt).
- ✅ **Streckengeschwindigkeit genauer** (29. 11. 2026, neuer Import):
  - **Je Abschnitt und Richtung:** Jedes Gleisstück hat einen Geschwindigkeitsverlauf (`net.path.speeds`)
    aus jedem OSM-Weg – vorher galt die maxspeed des ersten Wegs für das ganze Stück zwischen zwei Weichen
    (1.783 Gleisstücke haben jetzt mehrere Abschnitte). `maxspeed:forward/backward` zählt in der
    jeweiligen Richtung (504 Gleisstücke). Neigetechnik (`maxspeed:tilting`) bewusst nicht.
  - **Ohne Angabe nach Streckenart** (`usage`): Hauptbahn 120, Nebenbahn 80, Museumsbahn 50, Industrie
    und Militär 40, sonst 100 km/h (vorher pauschal 100; betraf rund 1.590 km Hauptgleis in Thüringen).
  - **Ganzer Zug:** Eine Beschränkung gilt, bevor die Spitze sie erreicht, bis das Zugende sie verlassen
    hat (vorher nur für die Zugmitte).
  - **Weichen:** Im abzweigenden Strang (Übergang mehr als 3° krummer als der gerade Strang derselben
    Weiche) 40 km/h, je 25 m vor und hinter dem Weichenknoten.
  - Folge: Fahrzeiten werden länger, Umlaufpläne und Takttrassen werden neu gerechnet (Takttrassen vom
    alten Netzstand storniert und erstattet). Nach dem Import reichte bei „Erfurt – Rennsteig – Themar“
    die Zahl der Züge nicht mehr (250 min Umlauf, 2-h-Takt, 2 statt 3 Züge).
- ✅ **Regeln:** mindestens ein Antrieb; elektrische Züge nur unter passendem Fahrdraht (siehe
  „Stromsysteme“); Wenden direkt mit Führerstand an beiden Enden, sonst Lok
  umsetzen – nur in Bahnhofsbereichen – oder schieben (nächster Punkt).
- ✅ **Spurklassen (Nov. 2026, `network.GaugeClass`):** Spurweiten werden nur grob unterschieden,
  damit der Fahrzeugkatalog klein bleibt – eine Lok gehört ohnehin in genau eine Klasse:

  | Klasse | Spurweiten | Beispiele |
  |---|---|---|
  | Regelspur | ab 1350 mm (1435 und alle Breitspuren 1520/1600/1668/1676 – bewusst vereinheitlicht) | DB, später Europa |
  | Meterspur | 900–1349 mm (1000, 1067) | HSB, Schweiz, Japan |
  | Schmalspur | 700–899 mm (750, 760, 785) | Sachsen, Rügen, Österreich |
  | Feldbahn | unter 700 mm | nicht spielbar |

  Gleis und Zug passen, wenn eine Klasse übereinstimmt (unbekannt passt immer). Fahrzeuge mit fester
  Spurweite (Eisenbahn, historische Schmalspurloks, HSB-Triebwagen) bestimmen die des Zuges und müssen
  zueinander passen; Wagen ohne Angabe nehmen die der Basis. Eine Basis kauft nur Fahrzeuge ihrer
  Klasse (Katalog und Vorlagen gefiltert, Server prüft). Straßenbahnen bleiben bei der Spurweite frei.
  **Feldbahnen** (Thüringen und Umgebung: rund 37 km in 25 Park-, Museums- und Grubenbahnen, je
  1–2 km, ohne Verkehrsbedarf) sind nicht spielbar – an ihnen lässt sich keine Basis gründen. Im
  Hinterkopf behalten, falls eine Region mit ernsthaftem Feldbahnnetz dazukommt.
  OSM-Korrektur (`network.EffectiveRailway`, beim Laden, im Import, in Karte und Planer): Ein Gleis mit
  `railway=rail`, aber nur Meter- oder Schmalspurweite, gilt als Schmalspurgleis – z. B. die Brücke
  „Ilfelder Viadukt“ der Harzquerbahn (35 m), an der sonst jeder Zuglauf Nordhausen – Brocken scheiterte.
  Dreischienengleise mit Regelspur-Anteil bleiben Eisenbahn. Der Netz-Inspektor meldet solche Ways als
  Auffälligkeit `railway_gauge` (zum Korrigieren in OSM; der Importer erfasst sie künftig selbst, für
  ältere Importe ergänzt der Server sie aus `net.path`). Derzeit 3 Stellen: Ilfelder Viadukt und ein
  750-mm-Way im Vogtland (zwei Gleisstücke).
- ✅ **Stromsysteme (Nov. 2026, `network.PowerSystems`, `Train.Check`):** vereinfacht auf
  **Gleichstrom** (Straßen-/Stadtbahn, unter 1 kV) und **Bahnstrom** (Wechselstrom, 15 kV und 25 kV wie
  die Rübelandbahn). Eisenbahn-Elektrofahrzeuge fahren mit Bahnstrom, Straßenbahnen mit Gleichstrom,
  Zweisystemfahrzeuge mit beidem (`Systems`). Seit Dez. 2026 eigene Systeme für **Bahn-Gleichstrom**
  am Fahrdraht: `dc_1500` (ab 1 kV: Niederlande, Zugspitz-/Wendelsteinbahn) und `dc_3000` (ab 2,2 kV:
  Tschechien, Polen, Belgien) – nur für Mehrsystemloks: Taurus 3 (ÖBB/ČD 1216, Wechselstrom + 3 kV,
  230 km/h, Vorlage „ČD Railjet“) und Vectron MS (alle Systeme, 200 km/h) – sowie die Zahnradbahn-Züge
  (1,5 kV, Meterspur): Wendelsteinbahn 1912 und Zugspitzbahn 1929 als Museumszüge, HGe 2/2 (2022) und
  Stadler-Doppeltriebwagen (2006) als heutige; Vorstellwagen zählen als Steuerwagen. Abschnitte ohne passenden Fahrdraht befahren:
  Diesel-, Dampf- und Zweikraftfahrzeuge unbegrenzt, **Akkufahrzeuge** höchstens `BatteryKm` am Stück
  (geladen wird unter passendem Fahrdraht; Mireo Plus B 80 km, Citadis-Akku 3 km), reine
  Elektrofahrzeuge gar nicht. Fehlende Angaben (Fahrdraht oder Spannung unbekannt) zählen als passend.
  Im Planer zeigt eine Zeile unter der Länge, ob der Fahrweg durchgehend Fahrdraht hat, und warnt bei
  Abschnitten ohne Fahrdraht oder mit fremdem Stromsystem, welche Fahrzeuge dort fahren können
  (`/api/graph` liefert dafür je Gleis den Fahrdraht). Im Kauf- und Umbaufenster (Katalog, Vorlagen,
  Schnellkauf an der Basis, Zugdaten) zeigt ein kleines Symbol den Antrieb: ⚡ braucht Fahrdraht,
  🔋 Akku (Reichweite im Tooltip), ⚡⛽ Zweikraft, ⛽ Diesel, ♨ Dampf; Wagen ohne Antrieb ohne Symbol.
- ✅ **Stadtbahn (Tram-Train, Nov. 2026, Freischaltung „Stadtbahn“ 50.000 €, setzt Elektrozüge voraus):**
  Straßenbahnen, die auch Eisenbahn- und Schmalspurgleise befahren dürfen (wenn die Spurklasse passt).
  Sie bleiben an der Straßenbahn-Basis; auf Eisenbahn- und Schmalspurgleisen gelten deren Regeln
  (Blockabstand, 40 m Sicherheitsabstand an Weichen, Trassenpreis der Strecke, volles Stationsentgelt
  an Eisenbahnhalten), auf Straßenbahngleisen Fahren auf Sicht (`tramRules`). Fahrgäste an
  Eisenbahnhalten zählen mit deren Einzugsbereich.

  | Fahrzeug | Vorbild | Antrieb | Länge | Plätze | km/h |
  |---|---|---|---|---|---|
  | Siemens Combino Duo | Nordhausen, Linie 10 auf der HSB nach Ilfeld | Zweikraft (Gleichstrom + Diesel) | ≈ 26 m (geschätzt) | 54 + 100 | 70 |
  | Stadler Citylink | Chemnitzer Modell (Burgstädt, Mittweida, Hainichen) | Zweikraft | 37,2 m | 88 + 141 | 100 |
  | Karlsruher GT8-100D/2S-M | Stadtbahn Karlsruhe | Zweisystem (750 V + 15 kV) | 37,6 m | 100 + 123 | 100 |
  | Alstom Citadis (Akku) | Nizza (Place Masséna) | Akku, 3 km ohne Fahrdraht | 32–44 m | 56 + 160 | 70 |

  In Nordhausen sind Straßenbahn und HSB über ein Verbindungsgleis ohne Fahrdraht (138 m) verbunden,
  die HSB bis Ilfeld hat keinen Fahrdraht – dort fährt nur der Combino Duo (wie real). Im
  Importgebiet liegen außerdem die Lossetalbahn bei Kassel (600 V) und die Strecke Chemnitz–Stollberg
  (750 V) als Stadtbahnstrecken auf Eisenbahngleisen.
- ✅ **Schiebefahrt (Rangierfahrt, nur Eisenbahn, Nov. 2026, `internal/game/push.go`):** Ein Zug ohne
  Führerstand am Zugende kann auch wenden, ohne dass die Lok umsetzt („Kopf machen“) – dann läuft er
  **geschoben** (Lok hinten, vorn ein Rangierer): höchstens **25 km/h**, höchstens **3 km** am Stück,
  nur auf **Nebengleisen** (Anschluss-, Abstell-, Rangiergleise, Gleisverbindungen) und in
  **Bahnhofsbereichen**. So werden Anschlussgleise (Stichgleise) bedient:
  - Kommt der Zug gezogen an und wendet, schiebt er – im Bahnhof aber nur, wenn er geschoben bis zum
    nächsten Wenden bzw. Ziel kommt (sonst setzt die Lok dort wie bisher um, 8 min).
  - Ein geschobener Zug, der wendet, wird wieder gezogen (2 min).
  - Muss ein geschobener Zug auf die freie Strecke, setzt die Lok im Bahnhofsbereich davor um (8 min,
    ohne Richtungswechsel); ohne Bahnhof davor lehnt die Prüfung den Zuglauf ab.
  - Der Zustand „Lok hinten“ gilt über Zugläufe hinweg: Jede Fahrt speichert `push_start`; beim
    Losschicken folgt er aus der letzten Fahrt (wer hineingeschoben hat, zieht wieder heraus). Ein
    Umlauf muss mit der Lok am selben Ende enden, wie er begann – üblich „Lok vorn“; ein Lokzug zwischen
    zwei Kopfbahnhöfen (z. B. Nordhausen Nord – Brocken) schiebt im Zielbahnhof aber lieber und setzt
    erst vor der Ausfahrt um, endet also mit der Lok hinten. Dann gilt der Umlauf als „beginnt mit der
    Lok hinten“ (Umlaufprüfung und Umlaufplan rechnen gleich, Nov. 2026). Abgelehnt wird nur ein Umlauf,
    bei dem die Lok jede Runde das Ende wechselt.
  - Die Karte zeichnet die Lok beim Schieben hinten (Profil: `arounds`, `push_start`).
  - Straßenbahnen schieben nicht (nur im Notbetrieb). Die frühere Ausnahme „an Ladestellen darf die
    Lok umsetzen“ ist entfallen – am Prellbock gibt es kein Umfahrgleis.
- ✅ **Straßenbahnen wenden nie durch Umsetzen:** Ohne Führerstand am Zugende (Beiwagen hinten oder
  Einrichtungswagen) fahren sie nur durch Wendeschleifen – oder man hängt hinten einen
  Zweirichtungs-Triebwagen an.
- ✅ **Gothawagen** (VEB Waggonbau Gotha, in Thüringen u. a. Erfurt, Gera, Gotha, Jena, Nordhausen;
  Werte nach Wikipedia, fehlende geschätzt). Kupplungsfamilien: Fahrzeuge passen nur untereinander.
  - **T57** (Zweirichtungs-Zweiachser, 22 Sitz- + 65 Stehplätze, 50 km/h, 6.000 €) ist die
    **Einsteiger-Straßenbahn**; Beiwagen **B57** (2.500 €). Höchstens 2 Triebwagen + 2 Beiwagen;
    T57 + B57 + B57 + T57 ist wendefähig.
  - **T4-62** (Großraumwagen, Einrichtung, 11.000 €) mit Beiwagen **B4-62** (5.000 €), ebenfalls
    höchstens 2 + 2.
  - **G4-65** (Gelenkwagen, Einrichtung): zwei fest gekuppelte Hälften (je 7.000 €, vorn mit
    Führerstand) – nur genau diese beiden, nichts anhängen.
  - Die frühere „alte Straßenbahn“ wurde beim Serverstart zum T57 umgestellt (ihre Beiwagen zu B57).
- ✅ **Tatra** (frei): T4D mit Beiwagen B4D (Großzug 2 Tw + 1 Bw), KT4D (Kurzgelenkwagen, bis
  Dreifachtraktion wie in Erfurt), T6A2 mit B6A2 (2 Tw + 1 Bw), KT8D5 (Zweirichtungs-Gelenkwagen,
  Doppeltraktion). Alle außer KT8D5 sind Einrichtungswagen → nur Wendeschleifen. Spurweite frei wie
  bei allen Straßenbahnen (real gab es T6A2 und KT8D5 nicht in Meterspur).
- ✅ **Moderne Niederflurbahnen** (Freischaltung Elektrozüge, je nur einzeln): Stadler Variobahn
  (Zweirichtung), Stadler Tina (Einrichtung, seit 2026 in Gera), Stadler Tango (Stadtbahn,
  Zweirichtung, Doppeltraktion), Alstom Citadis (Zweirichtung), Alstom Flexity Classic XXL
  (Einrichtung). Werte nach Wikipedia; was dort fehlt (Citadis, Flexity, Tango-Plätze), geschätzt.
- ✅ **DR-Baureihe 479.2** (Nov. 2026, Freischaltung Historische Züge, 9.000 €): elektrische Triebwagen der
  Flachstrecke Lichtenhain – Cursdorf der Oberweißbacher Bergbahn (Neubauten 1982/84, RAW Berlin-Schöneweide;
  11,6 m, 19,5 t, 2 × 60 kW, 50 km/h, 24 + 84 Plätze). Eisenbahn, aber **600 V Gleichstrom** (`Systems: "dc"`) –
  fährt nur unter Gleichstrom-Fahrdraht, also auf der Flachstrecke. Einzeln oder im Zweierverband.
- ✅ **Schmalspur (Nov. 2026):** Einsteiger ist das **„Fischstäbchen“ HSB 187 011/013** (Talbot 1955 für
  die Kreis Altenaer Eisenbahn, seit 1996 im Harz; 16,2 m, 28,2 t, 206 kW, 50 km/h, 48 + 45 Plätze,
  Meterspur) – es ersetzt den allgemeinen Schmalspur-Triebwagen (gleiche ID, Bestand bleibt). An einer
  750-mm-Basis gibt es als Einsteiger den Schmalspur-Dampfzug. Neu (Werte nach Wikipedia; Leistung =
  indizierte Leistung, Masse = Dienstmasse, Breiten der 750-mm-Loks geschätzt):

  | Fahrzeug | Spur | Länge | Masse | Leistung | km/h | Freischaltung |
  |---|---|---|---|---|---|---|
  | DR-Baureihe 99.73–76 (Sächsische Einheitslok) | 750 mm | 10,5 m | 56,7 t | 441 kW | 30 | Historische Züge |
  | DR-Baureihe 99.77–79 (Neubaulok) | 750 mm | 11,3 m | 55 t | 425 kW | 30 | Historische Züge |
  | DR-Baureihe 99.23–24 (Brockenlok) | Meterspur | 12,5 m | 60,5 t | 515 kW | 40 | Historische Züge |
  | Sächsische IV K (DR 99.51–60) | 750 mm | 9,0 m | 28 t | 154 kW | 30 | Historische Züge |
  | 99 4011 (O&K 1931, Mansfelder Bergwerksbahn Nr. 7, heute Rügensche Bäderbahn) | 750 mm | 9,0 m | 38 t | 331 kW | 35 | Historische Züge |
  | HSB 187 016–019 (Halberstädter Neubautriebwagen 1999) | Meterspur | 17,3 m | 34 t | 242 kW | 50 | – (22.000 €) |

  Wagen ohne feste Spurweite (passen sich der Basis an): Personenwagen mit offenen Bühnen und **Packwagen
  mit Bremserhaus** (geschätzt 9,5 m, 9 t). Vorlagen: Brockenzug, Sächsischer Dampfzug, Neubaulok-,
  IV-K- und 99-4011-Zug, je mit Packwagen. Der Spitzname „Panzer“ für 99 4011 ließ sich nicht belegen
  und wird nicht verwendet.
- ✅ **Draufsichten** als SVG je Fahrzeugtyp (echter Maßstab), ab Zoomstufe 15 auf der Karte.
- ✅ **Bildleiste** (Kaufübersicht, Zugbildung, Zuglisten): **vorne ist links**, der Zug liest sich von links nach
  rechts (Dez. 2026; vom 29. 11. bis dahin lag die Spitze rechts wie auf der Karte – dabei passten Text und
  Anhängeknöpfe nicht mehr). Die Zeichnungen schauen mit der Front nach rechts und werden gespiegelt, außer
  Steuerwagen und Dampflok mit Tender in der hinteren Zughälfte – so zeigen Führerstände immer nach außen.
  Steuerwagen richten sich dabei nach ihren Nachbarn (Dez. 2026): Der Führerstand zeigt weg von den eigenen
  Wagen, in einer Doppeltraktion aus zwei Wendezügen also der mittlere zur Lok des anderen Zugteils (Karte
  und Bildleiste, `facesRear` in `live.ts`). Einzelne Fahrzeuge in der Auswahlliste des Editors stehen
  ebenfalls mit der Front nach links.
  Im Editor: ◀ = nach vorne, ▶ = nach hinten, „◀ +“ vorne anhängen, „+ ▶“ hinten anhängen.
- ✅ **Zugliste gruppiert** (Dez. 2026): Bei vielen Zügen und langen Umlaufnamen wurde die flache Liste
  unlesbar. Jetzt zuerst die Züge ohne Umlauf je Verkehrsart der Heimatbasis (aufgeklappt – mit ihnen hat
  man meist gerade etwas vor), dann je Umlauf eine Gruppe, alphabetisch und zugeklappt; der Kopf zeigt Zahl
  der Züge und ⚠ für gestörte/defekte. Der Umlaufname steht nur im Gruppenkopf. Auf-/Zuklappen merkt sich
  die Sitzung. Bewusst (noch) keine zusätzliche Ebene nach Verkehrsart über den Umläufen.
- ✅ **Ausrichtung zwischen zwei Fahrten** (Nov. 2026): Lok-Züge merken sich „geschoben“ (Lok hinten,
  `push_start`). Züge mit Führerstand an beiden Enden (Wendezug, Triebzug) merken sich „umgedreht“
  (`flip_start` im Fahrtverlauf): wie die vorige Fahrt begann, je Richtungswechsel unterwegs umgedreht, und
  noch einmal, wenn der Zug im selben Bahnhof in die Gegenrichtung abfährt (Fahrtrichtung bei Ankunft
  gegen Abfahrt, auch von einem anderen Gleis). So fährt ein Wendezug nach dem Wenden mit dem Steuerwagen
  voraus – vorher stand bei jeder neuen Fahrt wieder die Lok vorn. Nur Darstellung.
- ❓ Prüfung der Bahnsteiglänge (passt der Zug an den Bahnsteig?).
- ✅ **Flügelzug** (Dez. 2026, Vorbild RB 23/46 Erfurt–Arnstadt–Saalfeld/Ilmenau, TGV Paris–Bordeaux–Hendaye).
  Zugteile sind eigene Fahrzeuge, die zeitweise gekuppelt fahren – keine Basis am Ort der größten Länge nötig.
  - ✅ **Stufe 1, Kern:** Beim Losschicken lassen sich bis zu 3 eigene Züge ankuppeln, die am selben Ort
    bereitstehen (gleiche Verkehrsart und Spurweite, nicht defekt, nicht in der Werkstatt, nicht im Umlauf).
    Die Kupplung prüft `game.NewTrain` über alle Teile (Kupplungsart, Höchstlänge). Die Reihenfolge im Zug
    spielt keine Rolle. Gemeinsam: eine Trasse (Blockbuchung mit der ganzen Zuglänge), **eine Gebühr**, die
    Plätze aller Teile, Karte mit der ganzen Zugbildung, Name „A + B“. Verschleiß trägt jeder Teil nach
    seinem eigenen Zug. Ausfall wird je Teil nach seinem Zustand ausgewürfelt, der erste hält den ganzen Zug
    an. Beim Abschleppen ist nur dieser Teil defekt, alle stehen an ihrer eigenen Basis. Am Ziel stehen
    die Teile wieder einzeln und fahren getrennt weiter („Flügeln“ von Hand) oder wieder gekuppelt.
    Technik: `game.run.attached` (weitere Fahrzeuge), `composition` (Zugbildung der Fahrt) und
    `breakdown_vehicle`. `POST /api/runs {attach}`, `GET /api/vehicles/{id}/quotes?attach=…`. Die
    Ausrichtung (geschoben/umgedreht) merkt sich nur der führende Teil.
  - ✅ **Stufe 2, Umlauf mit Zugteilen** (`cmd/server/fluegel.go`, `frontend/src/fluegel.ts`, Freischaltung
    „Flügelzug“ 30.000 €): Spalten je Zugteil (A–D) × Zeilen je Zuglauf mit Häkchen (`schedule.parts`,
    `schedule_vehicle.part`). Regeln: Alle Teile fahren die erste Zeile (Taktabfahrt); die Zeilen jedes Teils
    schließen aneinander an und führen zum Start zurück (je Teil `checkCycle`); jeder Teil hat einen eigenen
    Pool und braucht genug Züge für seine eigene Umlaufzeit. Daraus folgen:
    - **Flügeln** (3 min): Die Teile einer Zeile fahren danach verschiedene Zeilen, parallel.
    - **Vereinigen** (7 min): Teile aus verschiedenen Zeilen fahren gemeinsam weiter.
    - **Dauerhalt:** Ein Teil ohne Häkchen wartet, wo er steht. Mehrfaches Flügeln ist möglich.

    Der Umlaufplan rechnet je Zeile mit dem gekuppelten Zug aus den Teilen (je Teil der Zug mit der längsten
    Runde, Belegung mit der Summe der größten Längen). Eine Zeile fährt ab, wenn alle ihre Teile
    angekommen sind und gewendet, geflügelt bzw. vereinigt haben; das ist ein Abhängigkeitsgraph statt
    einer Kette. Takttrassen verschieben sich mit dem späteren Vorgänger.

    **Vereinigen über Taktfahrten** (Dez. 2026, `joinLags`): Vorher vereinigten nur Teile derselben
    Taktfahrt – ein Teil, der stehen bleibt, während der andere weit weiterfährt (IC 61: A bleibt in
    Nürnberg, B fährt nach Leipzig und zurück), wartete Stunden auf „seinen“ Partner und brauchte so viele
    Züge wie der lange Teil. Jetzt gibt der zuletzt bereite Teil die Taktfahrt vor; ein früher bereiter
    Teil vereinigt mit einer um `lag` Takte früheren Taktfahrt, so dass er weniger als einen Takt wartet
    (automatisch, nicht einstellbar). Die Abfahrt der vereinigten Zeile bleibt gleich, die Umlaufzeit des
    frühen Teils sinkt um `lag` Takte (`shift` aufsummiert je Teil, `partCycles`). Im Betrieb ordnet
    `rowSlot` den Zug der Taktfahrt `Slot − lag` zu; Takttrassen, Fahrgast-Weiterfahrten (`rowGap`),
    Wartung und Bildfahrplan rechnen mit derselben Zuordnung. Die Verspätung eines Teils aus einer anderen
    Taktfahrt verschiebt die Takttrasse nicht (er hat ohnehin bis zu einem Takt Luft). Rand der
    Betriebszeit: Das erste frühe Teil findet keinen Partner, das letzte späte keinen – beide fahren nach
    10 min allein. Rechenaufwand: je Vereinigung eine Division beim Planen, im Takt eine Subtraktion je Zug.

    Im Betrieb werden die Teile je Zeile und Taktfahrt gesammelt. Fehlt einer, wartet der pünktliche bis
    höchstens **10 min** nach der geplanten Abfahrt und fährt dann allein; der verspätete folgt allein.
    Nachgeschärft (Dez. 2026, `joinWaits`): Die 7 min Vereinigen sind die Planzeit; ein Teil, der bis
    **5 min** zu spät kommt (`joinLate`), kuppelt schneller (mindestens 2 min), und der Zug fährt zur
    geplanten Zeit – schneller nur, um die Planzeit zu halten. Die 10 min Wartezeit zählen ab der geplanten
    Abfahrt **oder, wenn die ganze Taktfahrt verspätet ist, ab der Bereitschaft der wartenden Teile**:
    Vorher fuhr bei einer insgesamt verspäteten Taktfahrt der erste Teil sofort allein (Plan + 10 min schon
    vorbei) und der zweite kurz danach – zwei Züge hintereinander auf der gemeinsamen Strecke, im Protokoll
    der Umläufe Halle–Werdau/Gößnitz fast stündlich. Ist der fehlende Teil schon allein weg, wartet der
    späte nicht.
    Fehlt bei der Taktabfahrt ein Teil, fahren die anderen ohne ihn. Die Ausrichtung („geschoben“) bleibt
    beim Flügelzug außen vor: Zugteile sind in der Regel Triebwagen.

    Getestet mit einem Testspieler auf RB 23/46 Erfurt–Arnstadt–Saalfeld/Ilmenau: gekuppelte
    Taktabfahrt, Flügeln in Arnstadt, Warten auf den späteren Teil, Vereinigen, Allein-Weiterfahrt nach
    10 min. Beide Teile müssen in Arnstadt das Abfahrtsgleis erreichen (sonst meldet die Prüfung die
    fehlende Verbindung; „Gleis egal“ hilft).
  - ✅ **Stufe 3, Bildfahrplan je Zugteil:** Die Taktvorschau zeichnet je Zugteil eine Linie entlang seiner
    Zeilen (vorher alle Zeilen hintereinander – ein Flügelzug sprang dabei von Saalfeld nach Arnstadt).
    Gekuppelte Zeilen zeichnet nur der erste beteiligte Teil (Beschriftung „Teil A, gekuppelt A+B“), die
    anderen haben dort eine Lücke. Reservierte Takttrassen nennen die Teile („· A+B“). Im bearbeiteten
    Umlauf steht der Buchstabe am Anfang jedes Linienstücks. Wartezeiten und Startminute lassen sich wie
    gewohnt ziehen (je Zeile).
  - ✅ **Stufe 4, durchgehende Fahrgäste** (`cmd/server/paxahead.go`, Dez. 2026, auch im gewöhnlichen
    Umlauf): Fährt derselbe Zug(teil) nach dem Ende eines Zuglaufs mit höchstens 15 min Standzeit (laut
    Umlaufplan, zurück zur ersten Zeile mit dem Warten auf die nächste Taktfahrt) weiter, bekommt das
    Fahrgastmodell die zusammengesetzte Halteliste als Verbindung (Nachfrage wie ein Zuglauf) und jede
    Fahrt die Halte ihrer Weiterfahrten (`run.pax_ahead`, beim Flügelzug je beteiligtem Teil). Einsteigen
    auch für Ziele der Weiterfahrt; am Endhalt werden die noch Sitzenden ohne Umsteigeverlust in den
    Warte-Pool des Halts übergeben (`pool.Th`) und von der Weiterfahrt mitgenommen – so landen sie im
    richtigen Zugteil, und fehlt ein Teil, warten sie einfach. Grundpreis nur einmal (am Übergang nur die
    Strecke). Ziele enden an der ersten Station, die der Zug seit dem Einsteigen schon angefahren hat (kein
    Umweg, keine Gegenrichtung nach der Wende). Fahrgastfluss: Spalte „durch“ (`stat_halt.through`), nicht
    bei ein/aus. Höchstens 150 Halte je Weiterfahrt.
  - ❓ Kurswagen (Zugteil ohne Antrieb) sind im Datenmodell mitgedacht, aber noch nicht gebaut – eigene
    bezahlte Freischaltung (Wunsch Dez. 2026). **Zurückgestellt** (Dez. 2026): Der Nutzen ist zu gering
    für Aufwand und Rechenleistung. Nötig wären ein Fahrzeug ohne Antrieb (`game.NewTrain` lehnt das ab)
    und die Ausrichtung (Umsetzen, Wendezug, Schiebefahrt) im Flügelzug für Lokzüge; den Regionalverkehr
    deckt der Flügelzug mit Triebwagen schon ab.
  - ✅ Freischaltung „Flügelzug“ setzt **Takt und Bildfahrplan** voraus (wie alle Takt-Erweiterungen dieser
    Art, Wunsch Dez. 2026).

## 5. Spielablauf

- ✅ **Statusleiste** oben rechts (neben den Zoom-Knöpfen, scrollt nicht mit dem Panel): Spielzeit,
  Kontostand (Klick → Reiter Finanzen), Nutzerkonto, abmelden.
- ✅ **Störungsmeldung:** Bleibt ein eigener Zug liegen, erscheint in der Statusleiste ein rot
  pulsierendes „⚠ n“ und ein kurzer Warnton (Zweiklang; Browser spielen Ton erst nach einer ersten
  Nutzeraktion). Überfahren mit der Maus zeigt Zug, Ort (vor welchem Halt, welcher Zuglauf) und die
  Zeit bis zum Abschleppen; ein Klick fährt die Karte hin und öffnet das Zugfenster mit „Entstören“.

- ✅ **Basen** sind Bahnhöfe einer Verkehrsart (aus dem Gleis der gewählten Halteposition). Nur dort
  bekommt, verkauft und baut man Züge um.
- ✅ Züge stehen im **Inventar** des Bahnhofs, an dem sie angekommen sind – nie im Gleisfeld.
  Losfahren geht von jedem Gleis desselben Bahnhofs bzw. Bahnhofsbereichs.
- ✅ **Losschicken von Hand:** Zug + gespeicherter Zuglauf, der am Standort beginnt → Abfahrt sofort.
- ✅ **Halteposition:** Eisenbahnen halten mit der **Zugmitte** dort (OSM-Haltepositionen liegen meist
  in Bahnsteigmitte). **Straßenbahnen** halten mit der **Mitte des ersten Wagens** (bei Gelenkwagen: Kopfteil) dort (Haltestellen-
  schild), der Rest steht dahinter; die Zugmitte steht also (Zuglänge − erstes Fahrzeug) / 2 zurück,
  am Start auch hinter dem ersten Gleis. Technisch rechnet die Fahrzeitrechnung mit diesem Bezugs-
  punkt (Geschwindigkeitsgrenzen gelten ab dort) und verschiebt den Fahrtverlauf danach auf die
  Zugmitte (`Profile.Offset`), sodass Buchung, Wartehalte und Darstellung unverändert bleiben.
  Ausnahme: Straßenbahn-Zugläufe mit Richtungswechsel (Zweirichter am Stumpfgleis) halten weiter
  mittig – dort wechselt das erste Fahrzeug.
- ✅ **Spielzeit läuft 4× so schnell** wie echte Zeit, für alle gleich.
  - **Uhrzeiten immer in Spielzeit** (Dez. 2026): Jede absolute Zeitangabe zeigt die Spieluhr
    („Mo 07:30“) – Abfahrten, Werkstattende, Kontoauszug, „Stand“ im Bildfahrplan. Kommt vom Server ein
    echter Zeitstempel, rechnet das Frontend ihn um (`gameClockAt` in `format.ts`; die Spielzeit ist eine
    feste Umrechnung der echten Zeit). Der Kontoauszug zeigt die echte Zeit zusätzlich als Tooltip.
    Ausnahmen: Kalenderdaten außerhalb des Spiels (Datum einer Auslieferung, „Spielt seit“). Restzeiten
    bis zu etwas, worauf der Spieler wartet (Ankunft in …, Abschleppen in …, noch … min Werkstatt),
    laufen weiter in echter Zeit – so lange wartet er wirklich.
- ✅ **Meldungsleiste** (Dez. 2026): Das Ergebnis einer Aktion (Fehler, Bestätigung) steht in einer festen
  Leiste über allem – unten mittig über der Karte, auf dem Handy oben –, nicht oben im Spielfenster: Dort
  lag es bei langen Listen außer Sicht, und Knöpfe in Fenstern oder am Ende langer Formulare (Entstören,
  Umlauf speichern) schienen nichts zu tun. Gilt für jede Aktion: Ergebnis über `message` melden
  (`act()` tut das schon), nie als eigener Absatz irgendwo im Formular. Fehler bleiben bis ✕ oder zur
  nächsten Meldung, Bestätigungen verschwinden nach 6 s. Zusätzlich darf ein Hinweis an Ort und Stelle
  stehen, wenn er dort zum Beheben hilft (z. B. „Speichern fehlgeschlagen“ im Planer).
- ✅ Live-Karte mit den Zügen aller Spieler, **Verfolgen-Kamera**, eigene Basen orange markiert.
- ✅ **Fahrtzustand** (Nov. 2026) in der Detailansicht eines fahrenden Zuges und im Zug-Popup der Karte,
  sekündlich aktualisiert: aktuelle Geschwindigkeit (km/h in der Spielwelt, aus dem Fahrtverlauf) und
  nächster Halt mit Ankunft – hält der Zug gerade, die Abfahrt (`LiveTrains.motion`).
- ✅ **Einstieg:** Die erste Basis ist kostenlos, aber nur an einer kleinen Station (Klasse 6–7, Bahn
  oder Straßenbahn) und kommt **mit einem Einsteigerzug** ihrer Verkehrsart (Ferkeltaxi DR VT 2.09, Gotha
  T57 bzw. „Fischstäbchen“, an 750-mm-Bahnen Schmalspur-Dampfzug); das Startkapital von 20.000 € bleibt für weitere Züge,
  Basen und Gebühren → Zuglauf planen → losschicken (Trassengebühr vorher) → Rückfahrt planen.
  Kurze Hinweise im Reiter „Basen“.
- ✅ **Takt** wird freigespielt (1.000 beförderte Fahrgäste): **Umläufe** = Folge von Zugläufen, die
  zum Start zurückführt. Der erste Zuglauf fährt im festen Takt der Spieluhr (Eisenbahn 1 h–24 h,
  Straßenbahn 10 min–8 h, Versatz wählbar; Takt und Versatz werden in **Stunden + Minuten** eingegeben und
  angezeigt, z. B. „alle 8 h, Versatz 3 h 39 min“); danach fährt der Zug die übrigen Zugläufe gleich
  weiter und wartet am Start auf die nächste Taktabfahrt. Mehrere Züge fahren reihum. Jede Abfahrt
  wird gebucht und bezahlt wie von Hand; fehlt Geld, Zug oder Trasse, fällt sie aus (Protokoll im
  Reiter „Takt“). Verpasste Abfahrten werden nicht nachgeholt. Züge im Umlauf lassen sich nicht von
  Hand losschicken.
  - ✅ **Übergänge zwischen Zugläufen:** Der nächste Zuglauf muss vom Endpunkt des vorigen aus
    wirklich fahrbar sein, sonst ließe sich das Wendeverbot umgehen (Zuglauf bis zur Haltestelle,
    nächster Zuglauf in Gegenrichtung oder vom Gegengleis). Je Übergang und Zug:
    - gleicher Punkt, gleiche Richtung → ohne Zuschlag;
    - Verbindungsfahrt ohne Wenden (z. B. durch eine Wendeschleife, bis 1 km) → Fahrzeit dieser Fahrt
      mit Anfahren und Bremsen;
    - Wenden am Endpunkt (ggf. mit anschließender Verbindungsfahrt) → nur, wenn der Zug dort wenden
      darf (wie im Zuglauf: Straßenbahn nur mit Führerstand hinten, Eisenbahn ohne Steuerwagen nur im
      Bahnhofsbereich); Zuschlag 2 min für den Führerstandswechsel (abrüsten, ums Fahrzeug, aufrüsten)
      bzw. 8 min für das Umsetzen der Lok;
    - „Gleis egal“ am Endpunkt bzw. Start im Bahnhofsbereich → das Gleis wählt erst die Abfahrt
      (siehe Abschnitt 3), der Übergang zählt als Wenden im Bahnhof – auch am Ende des Umlaufs, so
      entfällt die Bereitstellung über die Abstellung;
    - sonst (Sprung aufs Gegengleis, Wenden ohne Wendemöglichkeit) → Umlauf lässt sich nicht speichern;
    - **Ausnahme am Ende des Umlaufs** (letzter → erster Zuglauf, gleicher Bahnhof): Bis zur nächsten
      Taktabfahrt fährt der Zug über die Abstellung ans richtige Gleis – **15 Spielminuten
      Bereitstellung** in der Umlaufzeit, danach Lok vorn (Nov. 2026; Anlass: Saalfeld, Ende an
      Gleis 5, Start an Gleis 6).
    Im Betrieb fährt der Zug erst nach Ankunft + Übergangszeit weiter. Bestehende Umläufe, deren
    Übergang nicht passt, fahren nicht mehr weiter (Grund im Protokoll), bis sie angepasst sind. Die
    Verbindungsfahrt selbst wird (noch) nicht gebucht oder gezeichnet – der Zug steht dafür am Endpunkt.
  - ✅ **Genug Züge:** Umlaufzeit = Summe der Fahrzeiten aller Zugläufe (langsamster Zug, mit Halte-
    und Wendezeiten) plus die Übergänge. Der Takt braucht mindestens ⌈Umlaufzeit / Takt⌉ Züge (54 min Umlauf bei
    30-min-Takt → 2 Züge). Das Formular zeigt es live an, mit zu wenigen Zügen lässt sich nicht speichern.
  - ✅ **Übersicht:** Der Reiter Takt zeigt eine kompakte Liste (Name, Takt, nächste Abfahrt, Zahl der
    Züge, ⚠ bei Problemen); ein Klick öffnet das Seitenfenster mit Zugläufen, Zügen, Protokoll und
    Anhalten/Löschen. Dort ist auch der Editor („Bearbeiten“), ebenso für „+ Neuer Umlauf“.
  - ✅ **Finanzen je Umlauf** (Dez. 2026, `store.ScheduleFinances`): im Seitenfenster die letzten 24 Spielstunden
    zusammengefasst – Fahrten, Fahrgäste, Einnahmen (Fahrgeld, Fracht), Trassengebühren, Takttrassen,
    Betriebszuschlag historischer Züge, Entstören, Ergebnis. Zugeordnet über die Takttrassen (jede Fahrt des
    Umlaufs hängt an ihrer Reservierung); Werkstattbesuche ohne Fahrtbezug fehlen.
  - ✅ **Sprung aus dem Zug:** Die Zugdetailansicht zeigt den Umlauf als Link („Brocken öffnen“) – er öffnet
    den Reiter Takt mit dem Seitenfenster des Umlaufs.
  - ✅ **Bearbeiten:** Name, Zugläufe, Takt, Startminute und Züge lassen sich ändern. Die Abfahrten
    werden neu gezählt (nächste Taktabfahrt, nichts wird nachgeholt). Steht ein Zug nicht am Start
    seines nächsten Zuglaufs (Umlauf geändert, Zug umgesetzt), nimmt er den Zuglauf des Umlaufs, der
    an seinem Standort beginnt; beim ersten wartet er auf den Takt.
  - ✅ **Nur anschließende Zugläufe:** Ab dem zweiten Zuglauf bietet das Formular nur Zugläufe an, die
    dort beginnen, wo der vorige endet (gleicher Bahnhof bzw. Bahnhofsbereich, wie bei der Prüfung
    des Umlaufs); solche, die zum Start zurückführen, stehen vorn und sind mit ↩ markiert.
  - ✅ **Anzahl:** Der erste Umlauf kommt mit 1.000 beförderten Fahrgästen, jeder weitere mit 10.000
    mehr (2. ab 10.000, 3. ab 20.000, 4. ab 30.000 …). Bestehende Umläufe bleiben immer erhalten.
  - ✅ **Betriebszeiten** (Freischaltung 15.000 €): Umlauf nur von–bis Uhr (Spielzeit); Bis kleiner als
    Von = über Mitternacht (Nachtlinie 22–5 Uhr, Abfahrten nach Mitternacht zählen zum Vortag).
  - ✅ **Betriebstage** (Freischaltung 10.000 €): Umlauf nur an gewählten Wochentagen.
    Taktabfahrten außerhalb entfallen planmäßig (ohne Eintrag im Protokoll); Züge mitten im Umlauf
    fahren ihn zu Ende. „Nächste Abfahrt“ überspringt die Ruhezeit.
- **Taktplanung mit Bildfahrplan** (Nov. 2026): Auf größtenteils eingleisigen Strecken (z. B. Arnstadt –
  Rottenbach – Saalfeld) müssen Züge in den Takt passen und dafür manchmal an Kreuzungs- oder
  Wendestellen länger warten. Vorgehen in zwei Stufen:
  - ✅ **Freischaltung** „Bildfahrplan“ (20.000 €, nach Takt): Neue Spieler sollen nicht gleich mit
    allen Möglichkeiten überfordert werden – ohne sie gibt es keinen Knopf am Umlauf, und der Server lehnt
    Diagramm, Wartezeiten und Startverschiebung ab. Schon gesetzte Wartezeiten gelten weiter.
  - ✅ **A – Planungshilfe** (`cmd/server/timetable.go`, `frontend/src/timetable.ts`): Knopf
    „Bildfahrplan“ am Umlauf öffnet über der Karte ein **Zeit-Weg-Diagramm**. Waagerecht die Stationen
    eines Zuglaufs des Umlaufs (wählbar; Bahnhofsbereiche und Haltepunkte, maßstäblich; gleichnamige
    Haltepunkte dicht hintereinander zählen als eine Station; ebenso ein Bahnhof, den der Zug nach
    höchstens 2 km nur über Weichenbereiche gleich wieder erreicht, etwa ein zweiter Halt hinter der
    Weiche am Start der U-Bahn in München Sendlinger Tor – vorher endete die Achse dort nach 63 m.
    Erst eine echte Wiederholung, also Wende oder Ring, beendet die Achse), senkrecht die Zeit nach unten. Jede Fahrt
    ist eine Linie aus Stationsbesuchen (Einfahrt bis Ausfahrt, senkrecht = Aufenthalt). Gezeigt werden
    laufende Fahrten **aller Spieler** (durchgezogen) und die **Vorschau** künftiger Taktfahrten aller
    aktiven Umläufe (gestrichelt; ohne Trassenkonflikte gerechnet, schon abgefahrene Zugläufe zeigt die
    laufende Fahrt). Farben: dieser Umlauf, eigene, andere Spieler. Zeitfenster 2–12 h, verschiebbar;
    aktualisiert sich alle 15 s.
  - ✅ **Kreuzungshalte:** Ein Halt, an dem Züge sich begegnen oder überholen können, hat im
    Bahnhofsbereich mindestens **zwei Haltepositionen** (stop_positions, also zwei Bahnsteiggleise).
    Im Diagramm fett mit kräftiger Linie; einfache Haltepunkte gepunktet, Weichenbereiche ohne Halt
    gestrichelt und grau.
  - ✅ **Zweigleisige Abschnitte** sind grün hinterlegt – dort dürfen sich Züge auf der Strecke
    begegnen. Erkennung zwischen zwei benachbarten Bahnhofsbereichen der Achse (Haltepunkte dazwischen
    teilen das Ergebnis): Gibt es von hinten nach vorn einen Weg, der keinen Block des Achsen-Zuglaufs
    benutzt und höchstens 1,5-mal so lang ist (+1 km), hat die Gegenrichtung ein eigenes Gleis – genau
    dann lässt die Trassenbuchung Begegnungen zu. Teilweise zweigleisige Abschnitte gelten als eingleisig.
  - ✅ **Konflikte:** Für jede Vorschaufahrt rechnet der Server die Belegungen wie die Trassenbuchung
    (Blöcke, Unterblöcke, Weichen mit Grenzzeichen) und vergleicht sie mit allen laufenden Fahrten und
    den übrigen Vorschaufahrten. Wo einer warten müsste, ist die Linie rot unterlegt (Tooltip: mit wem);
    im Kopf steht, wie viele Taktfahrten des Umlaufs betroffen sind. Ein laufender Zuglauf und die
    Vorschau der folgenden Zugläufe desselben Takts gelten als derselbe Zug.
  - ✅ **Planmäßige Wartezeit:** An jedem Kreuzungshalt des eigenen Umlaufs (Vorschau) sitzt ein
    Anfasser ○ an der Abfahrt (auch der Server lehnt sie an anderen Halten ab) – nach unten ziehen = länger warten (ganze Minuten, 0–60 min). Die Vorschau zeigt beim
    Ziehen live die Verschiebung. Gilt für jede Taktfahrt dieses Umlaufs, nur für eigene Umläufe.
    Gespeichert im Umlauf (`holds`: Zuglauf-Index, Zuglauf-ID zur Kontrolle, Halt, Sekunden), nicht im
    Zuglauf – derselbe Zuglauf kann in mehreren Umläufen anders warten. Am Start eines späteren Zuglaufs
    (Halt 0) verlängert sie den Übergang (der Zug fährt erst nach Wenden + Wartezeit los); am Start des
    ersten Zuglaufs gilt die Startminute des Takts, am Ziel geht keine.
  - ✅ **Startminute verschieben:** Am Start des ersten Zuglaufs sitzt ein Anfasser ◇ – nach oben oder
    unten ziehen verschiebt die Startminute des Takts (höchstens um einen Takt; `PUT
    /api/schedules/{id}/offset`). Das ist keine Wartezeit: Alle Taktfahrten fahren früher bzw. später.
    Die Abfahrten werden wie beim Bearbeiten neu gezählt, nichts wird nachgeholt.
  - ✅ **Andere eigene Umläufe anpassen:** Ein Klick auf die Linie eines anderen eigenen Umlaufs macht
    ihn zum bearbeiteten Umlauf (blau, mit Anfassern) – die Achse bleibt, so lässt sich ein Umlauf
    verschieben, damit ein anderer besser durchkommt. Im Kopf: „zurück“ und „Bildfahrplan von …“
    (dessen eigene Achse). Fremde Umläufe sind nur zu sehen.
  - ✅ **Keine Verspätung:** Die Wartezeit ist Teil des Fahrplans – sie verlängert die Haltezeit im
    Fahrtverlauf (`network.Route.Holds`, an der Fahrt gespeichert), ist aber kein Wartehalt der
    Trassenbuchung und zählt nicht zur Pünktlichkeit bzw. Wartezeit je Fahrt. Umlaufzeit und nötige
    Züge rechnen sie mit; reicht die Zahl der Züge nicht mehr, wird die Wartezeit abgelehnt.
  - ✅ **B – Takttrassen vorab buchen** (`cmd/server/reservations.go`, Tabelle `game.reservation`):
    - Der Betrieb reserviert jede Taktfahrt aktiver Umläufe, sobald sie **weniger als 2 Spielstunden**
      entfernt ist – alle Zugläufe nacheinander (mit Wartezeiten und Übergängen, gerechnet mit dem
      langsamsten Zug des Umlaufs, belegt mit der größten Zuglänge), gebucht gegen laufende Fahrten und ältere Reservierungen. Wer früher
      reserviert, hat Vorrang; muss eine Reservierung ausweichen, bekommt sie Wartezeiten (im Bildfahrplan
      sichtbar und mit eigenen Wartezeiten bzw. der Startminute auflösbar).
    - **Vorrang:** Reservierte Trassen gelten für alle späteren Buchungen als belegt – spontane Fahrten,
      fremde Takte und die Neuplanung nach Störungen. Ausnahme: die Trassen der eigenen Taktfahrt (ein Zug
      wartet nie auf seine eigenen weiteren Zugläufe) und der Notfall (ein laufender Zug findet sonst
      keine Lösung – dann geht er vor).
    - **Feste Abfahrten:** Auch spätere Zugläufe fahren zur reservierten Zeit, nicht mehr „sobald
      gewendet“; der Zug fährt genau den reservierten Weg (Gleise schon gewählt). Welche Taktfahrt ein Zug
      gerade fährt, merkt sich `schedule_vehicle.slot`.
    - **Gebühr:** 20 % der Trassengebühr beim Reservieren (Kontoauszug „Takttrasse“, Statistik bei den
      Trassen, Infrastrukturkasse) – zusätzlich zur Trassengebühr beim Losfahren. Malus gegenüber
      manuellen Fahrten.
    - **Verfall:** Ist der Zug mehr als **5 Spielminuten** zu spät, verfällt die Reservierung ohne
      Erstattung (Protokoll); er fährt dann ohne Vorrang. Fällt eine Taktfahrt aus, werden ihre Trassen frei.
    - ✅ **Trassenkonflikte** (20. 12. 2026, `cmd/server/conflicts.go`, Tabelle
      `game.schedule_conflict`): Spieler merkten Konflikte nur, wenn sie den Bildfahrplan hatten und
      hineinsahen; dabei kosten wiederkehrende Konflikte bei jeder Taktfahrt Rechenzeit (Buchung mit
      Wartehalten und Gleiswechsel-Versuchen, Neuplanungen bei Verspätung).
      - **Was zählt:** Wartezeit, die die Trassenbuchung einem Zuglauf beim Reservieren wegen der Takttrasse
        eines **anderen Umlaufs** gibt (auch eine verschobene Abfahrt), ab **5 Spielminuten** je Zuglauf.
        Nicht: planmäßige Wartezeiten aus dem Bildfahrplan (Teil des Fahrplans, nötig in Netzen mit vielen
        eingleisigen Strecken), Wartezeit hinter laufenden Fahrten (Störungen, spontane Fahrten). Ein Zug,
        der zu lang für das Kreuzungsgleis ist, zeigt sich genauso (die Buchung kann dort nicht kreuzen).
      - **Wer lösen muss:** der jüngere der beiden Umläufe, gemessen an der **letzten Änderung** durch den
        Spieler (`schedule.changed_at`: Bearbeiten, Wartezeit, Startminute, Symmetrieminute, Fortsetzen;
        sonst Anlegen) – egal, welcher wartet. Wer zuerst plant, hat Vorrang; wer umbaut, ist Verursacher.
      - **Ablauf:** Hinweis beim Besuch (Begrüßung), ⚠ am Reiter Takt, Markierung und Erklärung am Umlauf.
        Die **Frist** beginnt mit der ersten Anzeige (`/api/me`), nicht mit dem Auftreten – wer selten
        spielt, verliert nichts unbemerkt. Nach **24 h** (echte Zeit) ungelöst: **Konfliktzuschlag**, die
        Takttrassen des Umlaufs kosten das Dreifache (Zuschlag 2 × Reservierungsgebühr, im Kontoauszug als
        eigene Zeile, in die Infrastrukturkasse). Nach weiteren **24 h**: Der Umlauf **ruht** (Grund
        `conflict`, Takttrassen erstattet, Nachricht). Aufwecken wie sonst; tritt der Konflikt wieder auf,
        beginnt eine neue Frist.
      - **Gelöst:** 2 h (echte Zeit) lang bei keiner Reservierung mehr gesehen. Eine Änderung am Umlauf
        setzt die Frist nicht zurück (sonst ließe sie sich durch Bearbeiten aufschieben); bis der Konflikt
        nach der Änderung wieder auftritt, wird nicht bestraft („wird geprüft“).
      - **Startminute per Klick:** Der Server probiert Verschiebungen um 1, −1, 2, −2 … Minuten bis zu
        einem **halben Takt** (Vorgabe Nutzer) und rechnet die Taktfahrten im Vorlauf wie das Reservieren
        gegen laufende Fahrten und fremde Takttrassen (höchstens 4 s). Vorgeschlagen wird nur eine
        Verschiebung, mit der **kein** Zuglauf 5 min oder länger wartet. Übernehmen geht nur mit dem
        zuletzt vorgeschlagenen Wert (10 min gültig) – sonst wäre es das Ziehen der Startminute, eine
        Freischaltung.
      - **Wen es trifft:** mit Bildfahrplan immer; ohne nur, wenn es eine solche Verschiebung gibt (in
        verwickelten Netzen braucht es Wartezeiten mitten im Zuglauf – das geht nur im Bildfahrplan). Ohne
        Lösung: kein Zuschlag, nach einem Tag erneut prüfen. Konflikte zwischen eigenen Umläufen: nur
        Hinweis.
    - **Storno mit Erstattung:** Bearbeiten, Wartezeit, Startminute, Anhalten oder Löschen storniert die
      offenen Reservierungen des Umlaufs und erstattet die Gebühr – Planen wird nicht bestraft; beim
      nächsten Takt reserviert der Betrieb neu.
    - **Neuer Netzstand:** Nach einem Import werden alle offenen Takttrassen storniert (erstattet, alle
      Umläufe in einer Transaktion) und neu reserviert. Reserviert wird je Umlauf in einer Transaktion
      (jede Trasse in einem Savepoint: fehlt das Geld für eine, bleiben die vorigen) und höchstens
      **5 s je Takt** (`reserveBudget`); der Rest folgt in den nächsten Takten. Vorher eine Transaktion je
      Trasse: Der erste Takt nach dem Import im Dez. 2026 brauchte 37 s (534 Trassen, 665 Commits), und
      Spieleraktionen warteten so lange (Entstören brach nach 20 s ab).
      Das Budget wurde bis 20. 12. 2026 nur zwischen Umläufen geprüft; ein Umlauf mit vielen fälligen
      Taktfahrten über volle Fernstrecken (jede mit Gleiswechsel-Versuchen, je Versuch eine ganze
      Buchung) hielt den Takt bis zu 12 min auf. Seitdem auch zwischen Taktfahrten und Zugläufen (ein
      Zuglauf je Taktfahrt immer, damit es vorangeht; die übrigen schließen im nächsten Takt an die
      schon reservierten an). Dazu rechnet die Buchung die Zellen eines Zuglaufs nur noch einmal statt
      bei jedem Wartehalt-Schritt: ein Gleiswechsel-Durchgang über 1 267 Abschnitte von 71 s auf unter
      1 s, der Takt von Minuten auf etwa 3 s (lokal mit Kopie der Produktionsdaten gemessen).
      Zweite Stufe: Die Fahrzeitrechnung rechnet ab dem ersten geänderten Stopp weiter statt von vorn
      (bitgenau gleich, `profileBase.last`), und der Gleiswechsel probiert nur Bereiche mit Konflikt.
      Alle offenen Takttrassen neu reservieren (lokal, je 4 min): Reservierzeit zusammen 116 s → 17 s,
      längster Takt 44 s → 6 s.
    - **Bildfahrplan:** reservierte Fahrten dünn durchgezogen („reserviert“), Vorschau gestrichelt.
      Fremde Takte sind zu sehen, ändern kann man nur eigene.
    - **Im Betrieb geprüft (28. 11. 2026):** 334 Takttrassen verbraucht, 71 verfallen (meist „kein Zug
      bereit“), Erstattung beim Ändern greift. Aufgefallen: Auf den Erfurter Straßenbahnlinien mit
      gemischter Flotte fuhren Bahnen bis zu 1,8 Stunden nach ihrer Takttrasse ab – reserviert war mit
      der längsten (schnelleren) Bahn, die langsamere lief in die nächsten Reservierungen. Behoben:
      Reservierung mit dem langsamsten Zug, Belegung mit der größten Länge.
  - ✅ **Umlaufplan beim Speichern** (`cmd/server/umlaufplan.go`): Zug (der langsamste des Umlaufs, Belegung mit der größten Zuglänge – bei gemischter Flotte
    kam sonst eine langsamere Bahn hinter ihrer Takttrasse her und lief in die nächste),
    Gleiswahl an „Gleis egal“-Halten, Fahrtverläufe mit Wartezeiten, Übergänge (Wenden, Verbindungsfahrten,
    Abstellung) und Abfahrten relativ zur Taktabfahrt werden einmal gerechnet – beim Speichern des Umlaufs,
    beim Ändern einer Wartezeit, nach einem Import oder Neustart (Schlüssel: Netzstand, Zugläufe,
    Wartezeiten, Züge; Zugumbau oder -verkauf verwirft die Pläne). Takt, Wendeprüfung, Reservierung und
    Bildfahrplan lesen nur noch den Plan; vorher rechnete der Server das alle 2 Sekunden je Umlauf neu.
    **Gleis egal im Umlauf** wird damit beim Planen entschieden: unterwegs und am Ziel die schnellste
    Variante, am Ziel bevorzugt das Gleis, auf dem der nächste Zuglauf fest beginnt; am Start das Gleis,
    auf dem der vorige Zuglauf ankommt (bzw. wo der Zug steht). Es reagiert nicht mehr auf die aktuelle
    Belegung – mit Takttrassen ist die Trasse ohnehin 2 Stunden vorher fest. Einzelfahrten ohne Umlauf
    wählen weiter beim Losschicken.
  - ✅ **Symmetrieminute** (Freischaltung 25.000 €, setzt Takt und Bildfahrplan voraus, Dez. 2026):
    Im integralen Taktfahrplan liegen Hin- und Rückfahrten spiegelbildlich zu einer Minute s – an jedem
    Bahnhof gilt Ankunft der einen + Abfahrt der anderen Richtung = 2·s (modulo Takt). Dann passen
    Anschlüsse in beiden Richtungen, und mehrere Takte lassen sich an Knoten aufeinander abstimmen.
    - Die Minute gilt je Spieler (Netz, Standard :00, `game.player.sym_minute`); ein Umlauf kann eine
      eigene haben (`game.schedule.sym_minute`, „eigene für diesen Umlauf“).
    - Bildfahrplan: gestrichelte **Symmetrieachsen** bei s und s + Takt/2 (ziehen verschiebt die Minute),
      über jeder Station, die der Umlauf in beiden Richtungen bedient, die **Abweichung** (✓ oder
      ±Minuten; gemessen an der Mitte des Aufenthalts, halbiert = so weit müsste jede Richtung rücken),
      Knopf **„Symmetrisch ausrichten“** verschiebt die Startminute um die mittlere Abweichung.
    - Reines Planungswerkzeug, kein Einfluss auf Fahrgäste. API `PUT /api/schedules/{id}/symmetry`
      (`scope`: network, schedule, reset); Rechnung in `cmd/server/symmetry.go`.
  - ✅ **Taktplaner Plus** (Freischaltung 15.000 €, setzt Takt und Bildfahrplan voraus, Dez. 2026):
    Beim Feinplanen im Bildfahrplan fehlt oft ein Zug – bisher hieß das: Basis, Zug kaufen, Umlauf
    bearbeiten, Bildfahrplan wieder öffnen. Jetzt:
    - Formular: **„Speichern & Bildfahrplan“**; hinter jedem Zug **„duplizieren (Preis)“** – kauft einen
      gleichen Zug an dessen Heimatbasis und hakt ihn an (Flügelzug: gleicher Zugteil). Ist die Basis voll,
      heißt der Knopf **„Stellplatz + Zug“** und kauft beides mit einem Klick.
    - Bildfahrplan: Zeile **„Züge im Umlauf“** (je Zugteil) mit **„+ Zug“** – kauft und ordnet sofort zu
      (Umlauf wird gespeichert, gilt ab der nächsten Taktabfahrt) – und **„Umlauf bearbeiten“** zurück ins Formular.
    - Ohne Freischaltung bleibt alles wie bisher, damit neue Spieler nicht überfordert sind.
      API `POST /api/vehicles/{id}/duplicate {slot}`.
  - ✅ **Planungsansicht, Abschnitte, Wartungsfenster** (Dez. 2026). Anlass: eine IC-Linie über 1 000 km
    passte nicht auf den Bildschirm, das Nachladen alle 15 s ließ komplexe Pläne beim Bearbeiten
    springen, und lange Aufenthalte am Endbahnhof (für die Werkstatt) waren nur mühsam einzustellen.
    - **Planung** (Standard) gegen **Live:** Die Planungsansicht zeigt alle Umläufe auf der Strecke –
      auch fremde – nur als Taktlinien nach Plan, ohne gebuchte und laufende Fahrten, ab morgen zur
      selben vollen Stunde (`GET /api/schedules/{id}/graph?mode=plan`). Sie lädt nicht von selbst nach:
      Das Bild ändert sich nur durch eigene Änderungen oder „↻“. Live ist die bisherige Ansicht mit
      Nachladen. Planung betrifft nur künftige Fahrten; schon gebuchte Trassen bleiben, wie sie sind.
    - **Abschnitte** statt seitlichen Scrollens: Zugläufe ab etwa 200 km werden geteilt, geschnitten
      bevorzugt an Fernverkehrsbahnhöfen (innerhalb von ±40 % um die Zielmarke), sonst am nächsten
      Halt. ◀ ▶ blättert, „ganzer Zuglauf“ zeigt alles. Das Zeitfenster folgt einer Fahrt des eigenen
      Umlaufs (Ankunft/Abfahrt je Station kommt als `own_times` mit), damit man im Abschnitt die
      eigene Linie sieht statt eines leeren Fensters.
    - **Wartezeit eintippen:** Klick auf einen Anfasser (ohne Ziehen) öffnet ein Minutenfeld. Kreuzungs-
      halte bis 60 min, Aufenthalt vor einem Zuglauf (am Endbahnhof des vorigen) bis **12 h**.
    - **Wartungsfenster:** Liegt so ein Aufenthalt an einer eigenen Basis und hat der Spieler die
      Automatische Wartung, zeigt 🔧, ob Wenden + Aufenthalt für eine Wartung reichen. Geschätzt wird
      der Verschleiß eines Umlaufs (km × Verschleiß je km, mindestens bis 95 %). Ausland: Übergabebahnhöfe
      erlauben keine Basen, dort gibt es (vorerst) kein Wartungsfenster.
- ✅ **Statistik** (Reiter „Statistik“, Nov. 2026): Im Panel Kennzahlen (Fahrgäste,
  Betriebsergebnis = Fahrgeld + Fracht − Trassen − Werkstatt, Investitionen, Fahrten, Auslastung,
  zurückgelassen, Wartezeit je Fahrt, Störungen) und **Engpässe und Hinweise**; im Fenster daneben
  Verlauf (Fahrgäste, Güterwagen, Einnahmen nach oben / Ausgaben nach unten; Tooltip je Säule mit
  Aufschlüsselung), Tabelle **Zugläufe** (Fahrten, Fahrgäste, Ø Auslastung, Spitze samt Abschnitt,
  Stehende, zurückgelassen, Ergebnis, Wartezeit/Fahrt, Störungen; auffällige Werte rot) und
  **Stationen** Top 10 (meiste Fahrgäste) / Bottom 10 (zurückgelassen). Umschaltbar: 48
  Spielstunden (Tabellen über 24 h) bzw. 30 Spieltage (Tabellen über 7 Tage).
  - Erfassung (`game.stat_route`, `game.stat_station`, je Spielstunde, 30 Spieltage aufbewahrt):
    Abfahrt (Fahrt, Gebühr, gebuchte Wartezeit, Einsteiger-Material), Halt (Ein-, Aus-,
    Zurückgelassene; Personen-/Platzkilometer bis zum nächsten Halt, Stehende, Spitze; Fahrgeld,
    Fracht, Wagen), Störung, Neuplanung (Änderung der Wartezeit). Werkstatt und Investitionen aus dem
    Kontoauszug (ab Beginn der Statistik).
  - Hinweise: voller Zuglauf (Spitze ≥ 95 % und > 5 % zurückgelassen), viele Stehende (> 30 %),
    ≥ 2 Störungen, > 5 min Wartezeit je Fahrt, schwach ausgelastet (< 12 %), Verlust; Stationen mit
    vielen Zurückgelassenen (> 10 %). Nach Wirkung sortiert, höchstens 12.
  - ✅ **Tagesverlauf** (Dez. 2026): Fahrgäste und Zurückgelassene je Tagesstunde (Mittel je Tag über
    den gewählten Zeitraum), darunter der Anteil Stehender – wann es voll ist.
  - ✅ **Fahrgastfluss je Umlauf** (Dez. 2026, `game.stat_halt`, je Umlauf × Zuglauf × Halt ×
    Spielstunde, 7 Spieltage aufbewahrt): Ø Ein-, Aus- und Zurückgelassene je Fahrt und die
    Besetzung bis zum nächsten Halt als Balken (Strich = Sitzplätze; orange = es wird gestanden,
    rot = ≥ 95 %). Filter Tageszeit: ganzer Tag, Berufsverkehr früh (6–9) / nachmittags (15–19),
    einzelne Stunde. Im Statistik-Fenster mit Auswahl (Umläufe und Zugläufe ohne Umlauf), im
    Umlauf-Fenster für diesen Umlauf. API `GET /api/statistics/flow?target=s:ID|r:ID&hours=…`.
- ✅ **Nächste Abfahrten in der Bahnhofsinfo** (Dez. 2026): die nächsten drei Abfahrten aller
  Betreiber (fahrende Züge, die dort noch halten, und reservierte Takttrassen der nächsten Stunden),
  mit Uhrzeit und Ziel; eigene Züge mit Zuglauf und Verweis auf den Umlauf.

## 6. Wirtschaft ✅

✅ **Geld (Euro)** ersetzt die Kontingente. Startkapital 20.000 €. Alle Buchungen stehen im Reiter
„Konto“. Regeln in `internal/game/economy.go`.

**Ausgaben**
- ✅ **Fahrzeuge** mit Neupreis je Einheit (Ferkeltaxi 8.000 €, Stadler FLIRT 4-teilig 70.000 €, …).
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
    Zugfaktor = √(Masse / 100 t), mindestens 0,4 – ein Ferkeltaxi zahlt knapp die Hälfte, ein
    Intercity etwa das Doppelte eines Regionaltriebzugs.
  - Stationsentgelt je Halt nach Größenklasse: Klasse 1: 40 € … Klasse 7: 0,50 € (Straßenbahn ein
    Fünftel). Große Bahnhöfe sind lukrativ, aber teuer.
  - Die Gebühr geht an niemanden – das Netz bleibt öffentlich.
- ✅ Reparaturen (siehe Abschnitt 8)
- ✅ **Freischaltungen** (`internal/game/unlocks.go`, Reiter „Konto“) – teils durch Spielfortschritt,
  teils mit Geld. Fahrzeuge, die man schon besitzt, bleiben nutzbar; gesperrt ist nur Kaufen/Anhängen.

  | Freischaltung | Weg | Inhalt |
  |---|---|---|
  | Takt | 1.000 beförderte Fahrgäste | Umläufe mit festen Abfahrten (weitere je 10.000 Fahrgäste) |
  | Betriebszeiten | 15.000 € (nach Takt) | Umläufe nur zu bestimmten Uhrzeiten, auch Nachtlinien |
  | Betriebstage | 10.000 € (nach Takt) | Umläufe nur an bestimmten Wochentagen |
  | Bildfahrplan | 20.000 € (nach Takt) | Zeit-Weg-Diagramm je Umlauf, Konflikte, Wartezeiten und Startminute per Ziehen (siehe 3) |
  | Taktplaner Plus | 15.000 € (nach Takt und Bildfahrplan) | Umlauf ↔ Bildfahrplan springen, Züge duplizieren (samt Stellplatz) im Formular und im Bildfahrplan (siehe 5) |
  | Symmetrieminute | 25.000 € (nach Takt und Bildfahrplan) | Symmetrieachsen und Abweichung im Bildfahrplan, Umlauf symmetrisch ausrichten (siehe 5) |
  | Elektrozüge | 30.000 € | E-Lok (Regio), Elektrotriebzug, Niederflur-Straßenbahn, schnelle Doppelstock-Triebzüge mit ETCS (KISS 200, Desiro HC 190, Coradia Max 200, CRRC DDEMU2 200) |
  | Schnellzüge | 80.000 € (nach Elektrozügen) | E-Lok (Fernverkehr), Reisezugwagen, Doppelstockwagen 200 km/h und Doppelstock-Steuerwagen mit ETCS (Vorlage re_vectron_etcs) |
  | Historische Züge | 40.000 € | Dampfloks (auch Schmalspur: 99.73–76, 99.77–79, 99.23–24, 99.32 Molli, IV K, 99 4011), Triebwagen 479.2, Donnerbüchse, SVT Görlitz (VT 18.16), Zahnradbahn-Züge 1912/1929, Kaiserwagen der Wuppertaler Schwebebahn; international: Selkirk, Krokodil, Flying Scotsman, K-36 mit ihren Wagen |
  | Stadtbahn (Tram-Train) | 50.000 € | Combino Duo, Citylink, Karlsruher Zweisystemwagen, Akku-Citadis (setzt Elektrozüge voraus) |
  | Güterverkehr | 60.000 € | Güterlok und alle Güterwagen (Kunden an Anschlussgleisen, siehe 9) |
  | Schwebebahn | 30.000 € (nach Elektrozügen) | Basen an Schwebebahnhöfen, Fahrzeuge für Wuppertal, H-Bahn und Dresden (siehe 11g) |
  | ETCS | 40.000 € | Strecken nur mit ETCS (VDE 8.1/8.2, Wendlingen–Ulm) mit ETCS-Fahrzeugen befahren, auch Güterzüge (siehe 6, Zugsicherung) |
| Automatische Wartung | 25.000 € | Züge an einer eigenen Basis gehen von selbst in die Werkstatt: defekt oder dringend (≤ 60 %) sofort, fällig (≤ 80 %) nur, wenn der Umlauf es zulässt (siehe 8) |

  Frei ohne Freischaltung: Einsteigerfahrzeuge, Dieselloks (auch TRAXX P160 DE und Vectron Dual Mode), Dieseltriebwagen, Doppelstockwagen,
  Straßenbahn-Beiwagen, Schmalspur-Triebwagen (Fischstäbchen, HSB 187 016–019) und -Wagen.
- ❓ Höherer Tarif für Schnellzüge – noch offen. (Historische Züge: siehe unten, Stufen A–D.)

**Schnellfahrstrecken (Dez. 2026)** – `game.HighSpeedTrack`: Eisenbahngleis mit `maxspeed` ≥ 200
(dieselbe Grenze wie der Streckensatz 3,5 €/km). Zug-vmax (langsamste Einheit) < 120 km/h → `Train.Check`
verweigert den Zuglauf. Zuschlag auf den Streckensatz dort: 200 / vmax (ab 200 km/h ×1).
OSM-Prüfung (Overpass, 12.12.2026): Alle Gleise über 160 km/h in Deutschland tragen `highspeed=yes`;
über 99 % haben `railway:lzb=yes` oder `railway:etcs=2` (Lücken: ca. 36 km Gleis, Kinzigtalbahn,
Berlin–Hamburg). Nur ETCS ohne LZB/PZB: VDE 8.1/8.2 und Wendlingen–Ulm, Teile Karlsruhe–Basel.
Thüringen: alle 294 km Gleis über 160 km/h `railway:etcs=2`.

**Zugsicherung (Dez. 2026)** – `internal/network/signals.go`, `internal/game/signals.go`. Import:
`railway:etcs` (≠ no), `railway:lzb=yes`, `railway:pzb=yes` → Spalte `net.path.protection` ("etcs;lzb;pzb"),
Teil des topoKey. Gleis über 160 km/h ohne LZB/ETCS-Angabe zählt als LZB (Ersatzregel, auch für alte
Importe). **Nur ETCS** = ETCS, kein LZB/PZB, über 160 km/h (Importgebiet Thüringen: 361 Gleis-km).
Fahrzeuge: `UnitType.Signal` leer = PZB, `lzb`, `etcs` (ETCS: ICE 4, TGV M, Frecciarossa, e320, Smile,
Talgo 230, Vectron AC/DM, Taurus, Railjet-Steuerwagen, KISS, Desiro HC, Coradia Max, DDEMU2,
Doppelstock-Steuerwagen ETCS; LZB: E-Lok Fernverkehr). Schnelle Doppelstock-Triebzüge: immer die
schnelle Ausführung; beide Ausführungen nur, wenn die langsame ein Extra hat (z. B. Akku). Coradia
Duplex (SNCF TER 2N NG, 160 km/h) nicht aufgenommen: keine schnelle Ausführung, keine belastbaren Daten. Zug = schwächstes
Fahrzeug außer Wagen. ETCS zählt nur mit Freischaltung **ETCS** (40.000 €, `Train.ETCS`, gesetzt in
`trainOf` über `etcsAllowed`); ohne fährt ein ETCS-Fahrzeug wie mit LZB (Bestandsschutz). Regeln:
Nur-ETCS-Gleis ohne ETCS → `Train.Check` verweigert; über 160 km/h ohne gemeinsames LZB/ETCS → in der
Fahrzeit höchstens 160 km/h.

**Einnahmen**
- ✅ **Fahrgeld** je Fahrgast und Teilstrecke: 2,50 € + 0,80 € je km **Luftlinie** (Umwege bringen
  nichts – Fahrgäste zahlen für ihr Ziel). Bezahlt wird beim Aussteigen, gutgeschrieben Halt für Halt.
- 🟡 Waren entsprechend
- 🟡 **Historische Züge, Ausflugsziele und Sonderzüge** (entschieden 1. 12. 2026) – langsamer, aber mehr Gewinn,
  ohne den Alltagsverkehr zu verfälschen (die HSB ist größtenteils normaler Nahverkehr; nur Drei Annen Hohne –
  Brocken hat ein eigenes Ticket). Umsetzung in Stufen:
  - ✅ **A – Historischer Zug** (`internal/game/historic.go`): nur, wenn **alle** Fahrzeuge historisch sind (Lok
    und Wagen) – Dampfloks, 479.2, Schmalspurwagen mit offenen Bühnen und Packwagen, neu die **Donnerbüchse**
    (DRG Ci-28: 13,92 m, 58 Sitzplätze, 90 km/h) und die **Molli-Lok 99.32** (O&K 1932, 900 mm, 338 kW, 43,7 t, 50 km/h).
    Vorlagen: Brockenzug, **Bäderbahn Molli**, **Rasender Roland** (99.77–79, 750 mm), **Dampf-Sonderzug mit
    Donnerbüchsen** (vorher mit modernen Reisezugwagen). Im Katalog Kennzeichen „historisch“; ein gemischter Zug
    bekommt den Hinweis, welche Fahrzeuge modern sind. **SVT Görlitz** (DR VT 18.16, Dez. 2026): Gelenkfamilie
    `svt_goerlitz` (4/5/6-teilig, 98,06/121,58/145,10 m, 2 × 736 kW, 160 km/h; 6-teilig real nur 140 km/h).
    **International** (für spätere Netze, schon jetzt kaufbar): Canadian Pacific T1 **„Selkirk“** (2-10-4) mit
    nordamerikanischen Heavyweight-Wagen, SBB Ce 6/8 II **„Krokodil“** mit Leichtstahlwagen C4ü, **Flying Scotsman**
    (LNER A3) mit Gresley-Teakwagen, **Durango & Silverton** (D&RGW K-36, 3 ft = 914 mm, Meterspur-Klasse) mit
    Wagen mit offenen Bühnen. Fehlende Daten (z. B. Leistung der Dampfloks, Längen, Breiten) sind im Code als
    geschätzt markiert. Nicht aufgenommen: Ffestiniog (597 mm) und Darjeeling (610 mm) – Feldbahn-Klasse, noch nicht spielbar.
    **Kosten +100 %:** Betriebszuschlag (Kohle, Wasser, Personal) in Höhe der Trassengebühr – eigene Zeile im
    Kontoauszug, in der Zuglauf-Statistik bei den Gebühren – und doppelter Verschleiß.
    **Ansehen:** bis zu **+5 Punkte** auf die Kundenzufriedenheit („Traditionspflege“), voll ab 10 % der Fahrten mit
    historischen Zügen (darunter anteilig, Zählung `stat_route.historic_runs`); ohne historische Züge fehlt nichts.
    Dieser Hinweis gehört in Hilfe/FAQ, nicht in die Oberfläche (dort nur „Traditionspflege: +x Punkte“).
  - ✅ **Nostalgiezüge** (entschieden 3. 12. 2026): Auch die Einsteigerfahrzeuge **Ferkeltaxi (VT 2.09)** und
    **Gotha T57/B57**, dazu **Gotha T4-62/B4-62** und die **Tatra-Bahnen T4D/B4D, T6A2/B6A2** sind historisch
    (Katalog: „nostalgisch“). Sie zählen gleich viel für das Ansehen und ziehen Ausflügler an, zahlen aber
    **keinen Betriebszuschlag** und haben keinen doppelten Verschleiß – Ferkeltaxi und T57/B57 verschleißen als
    Einsteigerfahrzeuge ohnehin viermal so schnell; die Tatra-Bahnen werden jetzt genauso behandelt (vierfacher
    Verschleiß, zählen bei der Zufriedenheit als Einsteigermaterial). Ein Zug aus Museums- und Nostalgiefahrzeugen
    gilt als Nostalgiezug. Sonderzug-Aufträge (Stufe D) gibt es weiter nur für Museumszüge.
  - ✅ **B – Ausflugsziele mit Erlebnistarif** (`internal/traffic/excursion.go`): automatisch erkannt sind
    Bahnstationen (keine Straßenbahn – dort wären es Stadtparks und Zoos) mit Freizeitgewicht ≥ 1.000, Einwohnern
    ≤ 10 % und Arbeitsplätzen ≤ 20 % davon – in Thüringen und Umgebung genau der **Brocken** (Schierke mit 504
    Einwohnern nicht, wie beim echten Ticket). Dazu eine kuratierte Liste (Name + Lage, 2 km) für Ziele, die die
    Automatik nicht findet, mit eigenem **Ausflugsgewicht** (ersetzt ein zu niedriges Freizeitgewicht): Brocken und
    **Bahnhof Rennsteig** – dort zählt das Freizeitmodell nichts, weil der Rennsteig als Wanderweg in OSM eine Route
    und kein Ort ist (Ausflugsgewicht 1.000; samstags Dampfzug Ilmenau – Rennsteig 277 € je Fahrt gegenüber 145 €
    mit drei Regio-Shuttles). Fahrten von und zu einem Ausflugsziel zahlen **doppeltes Fahrgeld** – mit jedem Zug.
    Das Stations-Popup zeigt „⛰ Ausflugsziel“.
  - ✅ **C – Ausflügler:** zusätzliche Fahrgäste auf Relationen, die historische Züge direkt bedienen – die Hälfte
    des Freizeitverkehrs (hin und zurück), zu einem Ausflugsziel doppelt so viele; Freizeit-Tagesgang, am
    Wochenende doppelt; ihr Umfang folgt dem Takt der historischen Züge (ohne historischen Zug keine). Sie steigen
    nur in historische Züge, steigen nicht um und zahlen **×1,5** (Nostalgiezuschlag), zum Ausflugsziel also ×3.
    Ein moderner Zug lässt sie stehen, ohne dass das als „zurückgelassen“ zählt. Das Stations-Popup zeigt die
    wartenden Ausflügler. Alle anderen Fahrgäste fahren im historischen Zug zum Normaltarif.
    **Abstimmung** (`cmd/econsim`, neu mit `-weekday`; 2-h-Takt, Gewinn je Fahrt nach Gebühr und Zuschlag):

    | Strecke | moderner Zug | historischer Zug |
    |---|---|---|
    | Nordhausen – Brocken, werktags | 3× HSB 187: 1.169 € | Brockenzug: 1.821 € (+56 %) |
    | Nordhausen – Brocken, Samstag | 1.578 € | 2.955 € (+87 %) |
    | Saalfeld – Katzhütte, werktags | 3× RS1: 279 € | Dampflok + 5 Donnerbüchsen: 226 € |
    | Saalfeld – Katzhütte, Samstag | 185 € | 206 € |

    Historische Züge lohnen sich also an Ausflugszielen und am Wochenende, nicht als Ersatz im Alltagsverkehr
    (doppelter Verschleiß ist in der Tabelle noch nicht eingerechnet).
  - ✅ **D – Sonderzug-Aufträge** (`cmd/server/charters.go`, Tabelle `game.charter`): Bestellungen über die
    Nachrichten (Eisenbahnverein, Hochzeitsgesellschaft, Firmenausflug …), höchstens zwei offene je Spieler, etwa
    alle 4 Spielstunden eine neue. **Machbar per Konstruktion:** Start und Ziel liegen auf einem eigenen Zuglauf, den
    einer der eigenen historischen Züge befahren kann (meist die ganze Strecke, sonst ein Abschnitt, mindestens 3 km).
    Abfahrt 1–2 Spieltage im Voraus zwischen 9 und 16 Uhr; **annehmen bis 6 Spielstunden vorher** (Reiter Züge,
    Abschnitt „Sonderzug-Aufträge“), sonst verfällt die Anfrage.
    **Erfüllung automatisch:** die erste Fahrt eines historischen Zuges, die in A im Zeitfenster (10 min zu früh …
    15 min zu spät) abfährt und danach B erreicht – spontan losgeschickt oder aus einem Umlauf. Sie fährt
    **geschlossen** (Charterzug: keine Fahrgäste, kein Fahrgeld; das Zug-Popup zeigt „Sonderzug: Besteller“).
    **Pauschale** 1.200 € + 45 € je km Luftlinie (×0,8…1,25, auf 50 € gerundet) bei Ankunft in B, bei einer
    Störung unterwegs die Hälfte; fährt kein passender Zug ab oder kommt er nie an: **Vertragsstrafe 25 %**.
    Zahlung und Strafe stehen im Kontoauszug („Sonderzug“) und in der Zuglauf-Statistik; Nachrichten bei Anfrage,
    Ankunft und Ausfall. Später: Plandampf-Wochenenden als Ereignis.

**Abstimmung** (mit `cmd/econsim`, echte Stationsdaten, eingeschwungener Zustand). Ziel: Ein
Einsteigerzug im regelmäßigen Betrieb fährt seinen Preis in **etwa 1–1,5 echten Stunden** ein.
- Alte Straßenbahn (jetzt Gotha T57) auf Jenaer Linie 1 (Zwätzen–Lobeda und zurück, durchgehend): ≈ 525 € Gewinn je
  Fahrt, ≈ 25.000 € je Spieltag = **≈ 4.200 € je echter Stunde** → zweite Bahn (6.000 €) nach ~1,4 h.
- Niederflur-Straßenbahn auf derselben Linie ≈ 6.100 € je echter Stunde.
- Einsteiger-Triebwagen (damals Schienenbus) auf einer 16-km-Nebenbahn mit Kleinstadt am Ende ≈ 580 € Fahrgeld je Fahrt.
- Die ersten Fahrten bringen deutlich weniger (der Takt einer neuen Verbindung beginnt bei 10 %).
- Erste Fassung (0,60 € + 0,20 €/km) war zu knapp: ~1.200 € je Stunde, 5 Stunden bis zur zweiten Bahn.

### Infrastrukturkasse, flexible Gebühren, Nachrichten und Ereignisse (Nov. 2026)

- ✅ **Infrastrukturkasse** (öffentliche Hand, gemeinsam für alle Spieler; `game/infra.go`,
  `cmd/server/infra.go`): alle Trassen- und Stationsentgelte fließen hinein (Start 1 Mio €).
  **Instandhaltung** geht laufend ab: Verschleiß je Fahrt (1,2 € × Zugkm × Streckensatz ×
  Zugfaktor – schwere Züge auf Hauptstrecken am teuersten) und Grundkosten je Spielstunde für jede
  in den letzten 7 Spieltagen genutzte Strecke (je km und Tag: Straßenbahn 80 €, Schmalspur 50 €,
  Nebenbahn 60 €, Hauptbahn 120 €, Schnellfahrstrecke 200 €) und Station (je Tag nach Klasse 1–7:
  4.000 / 2.000 / 1.000 / 400 / 200 / 80 / 30 €). Nie befahrene Strecken kosten nichts.
  Stand Nov. 2026: ≈ 83.000 € Gebühren gegen ≈ 52.000 € Strecken + 22.000 € Stationen + ≈ 60.000 €
  Verschleiß je Spieltag → die Gebühren steigen über den Regelkreis.
- ✅ **Regelkreis** (einmal je Spieltag, erst wenn ein ganzer Tag gemessen ist): Reserve = Kasse /
  Instandhaltung der letzten 24 h. Im Minus +15 %, unter 5 Tagen +7 %, über 20 Tagen −5 %
  (Faktor 0,5–5). Jede Änderung kommt als Nachricht.
- ✅ **Entnahme des Landes:** Reserve über 30 Tage → das Land nimmt die Hälfte über 15 Tagen und
  meldet es positiv („Erfolgreiches Jahr auf der Schiene: Freistaat investiert … in neue Radwege /
  Schulen und Kitas / Freibäder …“).
- ✅ **Größenzuschlag** auf die Gebühren nach dem höheren von Vermögen (Geld + Fahrzeugwert) und
  Umsatz der letzten 7 Spieltage: ×1 bis 1 Mio € bzw. 500.000 €, ×1,5 bei 10 Mio € bzw. 5 Mio €,
  ×2 ab 50 Mio € bzw. 20 Mio € (logarithmisch dazwischen). Gebühr = Grundgebühr × Netz × Größe ×
  Ereignis. Anzeige im Reiter Finanzen (Faktor, Aufschlüsselung, Kasse mit Verlauf).
- ✅ **Nachrichtenfenster** unten rechts (einklappbar, „n neu“; Klick auf eine Meldung mit Ort fährt
  die Karte hin): Veranstaltungen an Stationen der eigenen Zugläufe (nächste 2 Tage),
  Freischaltungen, Wachstum (Größenzuschlag in 0,1er-Stufen), Gebührenänderungen, Entnahmen,
  Zufallsereignisse. Tabelle `game.news` (global oder je Spieler, ohne Doppelte).
- ✅ **Zufallsereignisse** (einmal je Spieltag, ausgewürfelt mit dem Tag als Startwert):
  - global (60 %): Trassenpreise −20 % für 2 Tage bzw. +15 % für 1 Tag; Fahrzeuge −10 % bzw. +15 %
    für 3 Tage (Kauf und Umbau);
  - regional (50 %): Stadtfest, Weihnachtsmarkt, Großkonzert, Messe an einer bedienten Station der
    Klasse 1–4 – Nachfrage ×1,5 für einen Tag an allen Stationen bis 1,5 km darum
    (`game.demand_event`, im Fahrgastmodell `SetBoost`);
  - persönlich: Förderprämie bei Zufriedenheit ≥ 80 (30 %; 2 % des Wochenumsatzes, 5.000–200.000 €),
    Bußgeld ab 3 Störungen am Tag (1 % des Wochenumsatzes, mindestens 5.000 €).
  - Noch offen: mehr Güteraufkommen als Ereignis.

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
- **Freizeit** (Besucher pro Tag, grob; `internal/demand/leisure.go`):

  | OSM | bekannt (Wikidata) | sonst |
  |---|---|---|
  | `tourism=theme_park` | 3.000 | 300 |
  | `tourism=zoo` | 2.000 | 100 |
  | `natural=peak` (nur direkt am Halt, Brocken) | 1.500 | – |
  | `leisure=water_park` | 800 | 200 |
  | `amenity=exhibition_centre` (Messe) | 500 + Veranstaltungen | – |
  | `leisure=stadium` | 400 + Veranstaltungen | 100 |
  | `tourism=attraction` | 400 | 20 |
  | `amenity=events_venue`, `concert_hall` | 300 + Veranstaltungen | – |
  | `amenity=theatre`, `tourism=museum` | 300 | – bzw. 30 |
  | `leisure=park` | 60 je Hektar, höchstens 3.000 (egapark) | – |

  Messen, Hallen, Bühnen und Parks zählen **nur mit Wikidata-Eintrag** – sehr viele kleine Objekte
  sind genauso getaggt. Hat ein Objekt mehrere passende Tags, zählt der höchste Wert. Gemessen wird
  vom **Rand der Fläche** (nicht vom Schwerpunkt): Beim egapark lag der Schwerpunkt 435 m von der
  Haltestelle am Eingang, beim Zoopark 378 m – außerhalb der 300 m. **Eigene Korrekturen** je
  OSM-Objekt in `custom.leisure_override` (Freizeitwert, Art und Größe der Veranstaltungen, Name).
- Jedes Gebäude/Ziel gehört zur **nächstgelegenen Station derselben Verkehrsart** im Umkreis
  (Bahn 1,5 km, Straßenbahn 500 m; Freizeit 800 m bzw. 300 m) – niemand wird doppelt gezählt.
- ✅ **Veranstaltungen** (`internal/traffic/events.go`): Messe, Veranstaltungshallen und Stadien
  (mit Wikidata-Eintrag; Kapazität aus OSM `capacity`, sonst Messe 8.000, Halle 3.000 bzw. 1.500,
  Stadion 15.000) haben einen **vorhersagbaren Kalender** – aus einer Prüfsumme von Ort und Spieltag,
  für alle gleich, im Stationsfenster für die nächsten 7 Tage angezeigt:

  | Art | wann | Anreise | Abreise |
  |---|---|---|---|
  | Messe | ~2 von 3 Wochen ein Block von 2–4 Tagen, 9–18 Uhr | 8–13 Uhr | 13–18 Uhr |
  | Halle (Konzert …) | ~1,6 Abende/Woche, meist Do–Sa, 19–23 Uhr | 17–19 Uhr | 21–23 Uhr |
  | Stadion | jedes 2. Wochenende, Sa oder So 15 Uhr | 12–14 Uhr | 17–18 Uhr |
  | Kreuzfahrtterminal (kuratiert, 11h) | Anläufe je Woche nach Liste, gleich verteilt, 7–18 Uhr | 11–16 Uhr (neue Gäste) | 7–12 Uhr (alte Gäste) |
  | Fernfähre (kuratiert, 11h) | Fahrtage je Woche nach Liste (meist täglich), feste Zeiten | 2 und 1 h vor jeder Abfahrt | Stunde der Ankunft und die folgende |

  Ein Viertel der Besucher kommt mit Bahn/Straßenbahn (Kreuzfahrt: 15 %, Fernfähre: 5 %); verteilt auf die Herkunftsstationen wie im
  Gravitationsmodell (Einwohner × Entfernungsfaktor). Fahrgäste entstehen nur auf verbundenen
  Relationen – wer zur Messe fährt, braucht einen passenden Takt (Betriebszeiten/-tage).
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
auf eine Halteposition Größe, Takt je Ziel, Anbindung, Kapazität und Wartende nach Ziel.

**Erzeugung** ✅ (Gravitationsmodell, `internal/traffic`):

- ✅ **Nur zwischen verbundenen Stationen:** Ein gespeicherter Zuglauf **irgendeines Spielers**
  verbindet jeden seiner Halte mit allen späteren (Richtung zählt – die Rückfahrt ist ein eigener
  Zuglauf). Nur für diese Paare entstehen Fahrgäste.
- ✅ Station A „könnte“ α · Größe(A) Fahrten am Tag erzeugen, wenn sie überallhin verbunden wäre;
  Ziel D bekommt davon den Anteil, den seine Anziehung × Entfernungsfaktor an der Anziehung aller
  Stationen derselben Verkehrsart hat. Neue Verbindungen zu großen Zielen bringen also viel.
- ✅ **Fahrtzwecke mit Tagesgang:** Wohnen → Arbeit (morgens), Arbeit → Wohnen (nachmittags),
  Wohnen → Freizeit/Einkauf und zurück (tagsüber, am Wochenende doppelt), nachts nur Grundverkehr: jede Stunde mindestens 1,5 % des Tagesaufkommens (sonst wirkt die Nacht wie ein Fehler). Die Spieluhr zeigt nachts 🌙, das Stationsfenster einen Hinweis.
  Die Spielzeit (4×) hat Wochentage: Tag 0 ist ein Montag; ein Spieltag dauert 6 echte Stunden.
- ✅ **Entfernung:** sehr kurze Wege fährt kaum jemand mit der Bahn, lange werden seltener
  (Straßenbahn auf kürzere Wege abgestimmt).
- ✅ **Fernverkehr** (Dez. 2026): Zwischen zwei **Fernverkehrshalten** (DB-Preisklasse 1–3 bzw.
  Stationskategorie außerhalb Deutschlands, 11i; ohne Kategorie Größenklasse 1–3; Übergabebahnhöfe mit
  Fernverkehr) kommt zum Entfernungsfaktor ein
  Fernanteil `0,05 · (1 − e^(−km/40)) · e^(−km/250)` hinzu, bis 900 km – bei 150 km rund 50-mal so
  viel wie der Nahverkehrsfaktor allein (vorher fuhr praktisch niemand weiter als 100 km). Gilt auch
  für die Verteilung der Umsteiger: Wer mit Straßenbahn oder U-Bahn am Hauptbahnhof ankommt, fährt
  nun auch mit dem Fernzug weiter. Regionalzüge zwischen Fernverkehrshalten gewinnen wenig
  (RE Erfurt–Gera laut `cmd/econsim` +8 %).
  Nachjustiert (13.12.): Beim Umsteigen konkurrierte ein Fernziel mit jeder einzelnen
  Straßenbahnhaltestelle am Bahnhofsplatz – nur rund 1–2 % der Umsteiger kamen in den Fernzug.
  Jetzt fährt an einem Halt mit Fernzügen ein **fester Anteil von 20 %** der Umsteiger im
  Fernverkehr weiter (`LongTransferShare`, verteilt nach Größe × Fernanteil). Große Knoten
  (DB-Preisklasse 1–2) bekommen den Fernanteil **×1,5** (`HubBoost`).
- ✅ **Takt je Relation** (Nov. 2026, ersetzt die frühere Versorgung je Station): Die Nachfrage
  A → D hängt daran, wie oft ein Zug **direkt** von A nach D fährt – gleitende Zahl direkter
  Abfahrten, klingt über einen Spieltag ab (`internal/traffic/takt.go`). Ein gespeicherter
  Zuglauf, der kaum fährt, erzeugt kaum Fahrgäste; dichte Takte werden belohnt. Der Bonus wirkt nur
  auf die **Menge** der Fahrgäste, nicht auf den Fahrpreis. Dazwischen linear (Betriebstag ≈ 16 h):

  | direkte Abfahrten je Spieltag | Eisenbahn | Straßenbahn |
  |---|---|---|
  | nicht bedient | 10 % | 10 % |
  | Grundtakt | 100 % ab 8 (2-h-Takt) | 100 % ab 16 (60-min-Takt) |
  | dicht | 130 % bei 16 (60-min-Takt) | 130 % bei 48 (20-min-Takt) |
  | sehr dicht | 150 % ab 32 (30-min-Takt) | 150 % ab 96 (10-min-Takt) |

  Anlass: Ein selten gefahrener Zuglauf Erfurt Hbf → Erfurt Nord bekam die volle Nachfrage, weil
  der Hbf durch andere Linien „voll versorgt“ war – die Wartenden stauten sich. Das Stationsfenster
  zeigt den Takt je Ziel (Abfahrten/Tag und Faktor, schwach bediente markiert); „Takt“ in der
  Zusammenfassung ist das Mittel, gewichtet nach Nachfrage. Beim ersten Start nach der Umstellung
  wurden die Abfahrten des letzten Spieltags aus den gespeicherten Fahrten nachgetragen.
- ✅ **Anbindung (Bonus bis +50 %):** Je mehr Ziele ein Halt direkt erreicht, desto mehr Fahrgäste
  entstehen dort insgesamt – was „genug“ ist, hängt von der eigenen Größenklasse ab. Halb zählt der
  **Anschluss** an größere Bahnhöfe, halb die **Breite** (Zahl der Ziele):

  | eigene Klasse | Anschluss | Ziele |
  |---|---|---|
  | 7, 6 | 1× Klasse 3 oder größer | 10 bzw. 15 |
  | 5, 4 | 1× Klasse 2 oder größer | 20 bzw. 25 |
  | 3 | 2× Klasse 2 oder größer | 30 |
  | 2 | 1× Klasse 1 und 3× Klasse 2 oder größer | 40 |
  | 1 | 2× Klasse 1 | 50 |

  Ziel = Umsteigeknoten (Bahnsteige am selben Platz zählen einmal, Klasse = größte Station im
  Knoten), nur wenn ihn im letzten Spieltag ein Zug von hier **direkt** angefahren hat.
  Nachfrage × (1 + 0,5 · Anbindung). Später denkbar: Ziele mit einmal Umsteigen zählen halb.
- ✅ **Kapazität (Abzug bis −60 %):** Bleiben Fahrgäste stehen, weil der Zug voll ist, sinkt die
  Nachfrage: × (1 − 0,6 · Anteil der Zurückgelassenen), gleitend über etwa einen Spieltag – kommen
  wieder alle mit, erholt sie sich. Gemessen wird beim Einsteigen (wer zu diesem Zug wollte und
  nicht hineinpasste), nicht das bloße Verfallen: Das träfe auch seltene Takte, und die bestraft
  schon der Takt. Das Stationsfenster zeigt alle Faktoren (Nachfrage ×…, aufklappbar).
  Beispiel (econsim, Jena Linie 1, 20-min-Takt): T57 +16 %, voll besetzt; 2× T4D + B4D +38 %.
- ✅ **Kundenzufriedenheit (Nov. 2026, `internal/game/satisfaction.go`):** 0–100 je Spieler, gemessen
  über die letzten **72 Spielstunden** aus der Statistik (gleitend). Ohne Fahrten neutral 50.

  | Teil | Gewicht | 100 Punkte | 0 Punkte |
  |---|---|---|---|
  | Warten (zurückgelassen, Zug voll) | 30 | 0 % | ≥ 30 % |
  | Pünktlichkeit (Wartezeit gegenüber Plan je Fahrt) | 20 | 0 min | ≥ 15 min |
  | Störungen | 15 | keine | ≥ 10 je 100 Fahrten |
  | Fahrzeuge (Fahrten mit Einsteiger-Material: Ferkeltaxi, T57/B57) | 15 | 0 % | 100 % – erst ab Spieltag 7 |
  | Komfort (Anteil Stehender an den Personenkilometern, gewichtet nach Zugart) | 20 | 0 % | ≥ 50 % |

  Komfort-Gewichtung (Dez. 2026, `game.StandingWeight`): Stehen in Straßenbahn und U-Bahn zählt ¼,
  in Zügen in S-Bahn-Bauart (mindestens so viele Steh- wie Sitzplätze) ½, sonst voll. Die Statistik
  führt beides (`crowd_pkm` tatsächlich, `crowd_wpkm` gewertet). Warten und Komfort nennen im Text die
  Stunden, in denen es meist voll ist („meist 7–10 Uhr“: um die Spitze, solange ≥ halb so hoch). Die
  Anteile beziehen sich auf Fahrgäste bzw. Personenkilometer, nicht auf die Tageszeit – ein voller
  Berufsverkehr prägt sie deshalb stark.

  **Wirkung:** Nachfrage × 0,3 (0 Punkte) … × 1,0 (50) … × 1,5 (100), dazwischen linear. Sie gilt
  je Verbindung für die Spieler, die sie bedienen – gewichtet nach ihren direkten Abfahrten (das
  Fahrgastmodell merkt sich die Abfahrten je Relation und Spieler); Relationen ohne Abfahrten
  bleiben bei × 1. Der Server berechnet die Zufriedenheit jede Minute neu.
  **Ansehen außerhalb der Gewichte:** Bonus „Traditionspflege“ (historische Züge, bis +5) und Abzug
  **„Gleiswechsel“** (Dez. 2026, `game.TrackChangeMalus`): Halte mit festem Gleis, an denen der Zug wegen
  eines Konflikts auf ein anderes Gleis ausweicht (Abschnitt 10) – bis **−5 Punkte**, voll ab **10 %**
  der Halte (ohne Start und Betriebshalte), darunter anteilig. Statistik: `stat_route.halts` und
  `track_changes`. Halte mit „Gleis egal“ zählen nicht – wer flexibel plant, verliert nichts.
  **Anzeige:** Statusleiste „☺ 76“ (Farbe und Text nach Stufe: zufrieden ≥ 75, geht so ≥ 50,
  unzufrieden ≥ 25, verärgert; Klick → Statistik); Statistik mit Wert, Wirkung und den fünf Teilen als
  Balken; Top 10 / Bottom 10 der Stationen (Warten dort, die übrigen Teile aus den eigenen Zugläufen,
  die dort halten; ab 20 Fahrgästen) mit dem schwächsten Teil als Grund.
- ✅ **Bus-Zubringer (Bonus bis +40 %, fest je Station):** Wo Busse Gebiet abseits der Schiene
  erschließen, kommen mehr Fahrgäste zum Halt und fahren von dort mit dem Bus weiter – der Bonus
  wirkt deshalb auf Quelle **und** Ziel. Gezählt werden **Zubringer-Busse je Tag**: Busfahrten mit
  Halt im Umkreis von 300 m, die mindestens zwei Haltestellen anfahren, die weiter als 1,5 km von
  jeder Schienenstation liegen (bis 15 km). Stadt- und Parallelbusse fallen so heraus
  (Jena West: 516 Busse, aber nur 58 Zubringer; Eisenach Hbf 629, Kahla 76, Dorfhalte 0–30).

  | Klasse | höchster Bonus | voll ab Zubringer-Bussen/Tag |
  |---|---|---|
  | 1–2 | +40 % | 300 |
  | 3–4 | +25 % | 200 |
  | 5 | +15 % | 100 |
  | 6 | +15 % | 50 |
  | 7 | +5 % | 25 |

  **Daten** (`internal/busfeed`, nur beim Import bzw. `importer -bus-only`, Tabelle `net.station_bus`):
  - **GTFS-Fahrplan des VMT** (ganz Thüringen ohne DB): echte Fahrten an einem Stichtag – der
    Dienstag mit den meisten Busfahrten in den ersten acht Wochen der Gültigkeit (manche Unternehmen
    liefern nur wenige Monate; Ferien fallen so heraus). Gilt, wo bediente Haltestellen des Feeds
    im Umkreis von 1,5 km liegen.
  - **OSM-Buslinien** überall sonst (Nachbarländer). OSM ist lückenhaft gepflegt (Gotha 6 statt
    24 Linien, Sonneberg keine) und kennt keine Fahrtenzahl: Zubringer-Linien × 22 Busse/Tag,
    abgeglichen an 327 Stationen, für die beide Quellen Werte haben.
  - Lizenz der VMT-Daten: CC BY, Namensnennung „VMT GmbH“ (Verkehrsgemeinschaft Mittelthüringen).
    Der Lizenzlink auf deren Seite zeigt auf CC BY-ND 2.0; auf Nachfrage hat der VMT am 25.11.2026
    per E-Mail bestätigt, dass wir daraus Kennzahlen je Bahnhof ableiten dürfen (nur beim Datenaufbau,
    keine Weitergabe der Fahrplandaten). Die Quellenangabe steht im Impressum.
  - Später denkbar: DELFI-Feed (bundesweit) für die Nachbarländer.
  - Analyse und Abgleich: `cmd/busstats`.
- ✅ **Wartende verfallen** mit einer Zeitkonstante von 3 Spielstunden, Fernreisende erst nach 6
  (`LongTau`, Dez. 2026). Jede Relation bekommt ihre Zeitkonstante gemischt nach ihrem Fernverkehrsanteil
  (Fernteil des Entfernungsfaktors, Korridor-Fahrgäste ganz): 3 h + 3 h × Anteil (`pair.tau`) – kein
  eigener Pool, keine zusätzliche Rechnung je Pool.
- ✅ **Einsteigen:** Ein Zug nimmt Wartende zu allen seinen späteren Halten mit, bis er voll ist
  (Sitz- + Stehplätze); reicht der Platz nicht, anteilig je Ziel.
- ✅ **Keine Fahrt in die Gegenrichtung:** Kommt der Zug vor dem Ziel noch einmal an der
  Einstiegsstation vorbei (Rundfahrt, Hin- und Rückfahrt in einem Zuglauf), steigt niemand jetzt ein,
  sondern erst beim späteren Durchgang. Als dieselbe Station zählt auch der Umsteigeknoten (300 m),
  weil Bahnsteige beider Richtungen in OSM manchmal getrennte Stationen sind. Solche „Umweg“-Paare
  erzeugen auch keine Nachfrage. Zwei Halte direkt hintereinander an derselben Station (zwei
  Haltepositionen, Erfurt „Brühler Garten“) sind ein Halt, keine Wiederkehr – bis Dez. 2026 fuhr dahinter
  niemand mehr mit.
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

## 8. Störungen und Verschleiß ✅ (7b)

Regeln in `internal/game/failure.go`, Ablauf in `cmd/server/operations.go`.

- ✅ **Zustand** je Zug von 100 % abwärts; er sinkt mit jedem Kilometer: 0,05 %/km, alte
  Einsteigerfahrzeuge (Ferkeltaxi, Zweiachser T57/B57) 0,2 %/km – eine Fahrt auf der Jenaer Linie kostet
  sie gut 4 %.
- ✅ **Störanfälligkeit** je km = 0,03 % + 0,8 % · (1 − Zustand)². Ein neuer Zug bleibt auf 22 km
  in etwa 1 % der Fahrten liegen, bei 50 % Zustand in 6 %, bei 20 % in 13 %.
- ✅ **Laufleistungsfaktor (Dez. 2026):** k = max(1, (vmax / 160 km/h)³), vmax des Zuges = langsamste
  Einheit. Verschleiß und Störanfälligkeit je km ÷ k, Wartungspreis × k (je km gleich teuer). Railjet
  (230 km/h) k ≈ 3: auf 910 km (München – Berlin – Hamburg) etwa 15 % Verschleiß statt 45 %. Anlass:
  ohne Faktor kam ein Fernzug nach einer Fahrt unter 60 % und blieb in einem Drittel der Fahrten liegen.
- ✅ Ob und wo, wird **beim Losschicken verdeckt ausgewürfelt** (nicht sichtbar für den Spieler).
- ✅ **Störung:** Der Zug bremst und steht. Der Spieler kann ihn für **5 % des Neupreises
  entstören** – dann fährt er sofort weiter. Tut er es nicht, wird er nach **10 Minuten echter Zeit
  abgeschleppt**: Die Fahrt endet (Fahrgäste verloren), der Zug steht **defekt** an seiner Basis.
- ✅ **Werkstatt an der Basis:** Reparatur nach Ausfall 20 % des Neupreises, mindestens aber die
  Wartung im selben Zustand + 10 % (schnelle Züge: Ausfall bleibt teurer als Wartung); Wartung eines
  verschlissenen Zuges anteilig (20 % × Verschleiß × k). Danach 100 %. **Dauer nach Zuggröße:**
  30 min × √(Masse / 400 t), zwischen 20 % und 100 % – nach Ausfall z. B. T57 6 min, Triebwagen
  (120 t) etwa 16 min, langer Zug 30 min; Wartung anteilig, mindestens 2 min.
- ✅ **Automatische Wartung nach Dringlichkeit** (`cmd/server/maintenance.go`, alle ~30 s): fällig ab
  80 %, dringend ab 60 % (Anzeige am Zustand). Defekt/dringend: sofort an der Basis. Fällig: nur, wenn
  der Zug in keinem aktiven Umlauf fährt, ein bereiter Reservezug **desselben Umlaufs** (beim Flügelzug
  desselben Teils) am Start des ersten Zuglaufs steht, oder die Zeit bis zur nächsten Abfahrt reicht –
  mitten im Umlauf bis zur Takttrasse bzw. Wenden + planmäßige Wartezeit, am Start bis zur nächsten
  Taktabfahrt in der Betriebszeit. Verschoben → einmal ins Umlauf-Protokoll. Reserve zählt nur am Start
  und nur aus dem eigenen Umlauf (Best Practice in der Hilfe: Reservezug dem Umlauf zuordnen).
  Wartung von Hand bleibt jederzeit möglich.
  **Geplant** (`MaintPlannedAt` 95 %, Dez. 2026): Steht ein Zug mitten im Umlauf im Aufenthalt vor
  einem Zuglauf (Wartungsfenster, siehe Bildfahrplan) und reicht die Zeit, geht er schon ab 95 % in die
  Werkstatt. So kommen Züge langer Linien jede Runde aufgefrischt zurück; ohne Fenster wartet er bis
  „fällig“, ohne Protokolleintrag.
- ✅ **Folgen für andere:** Ein liegengebliebener Zug belegt seinen Abschnitt weiter. Alle Fahrten
  werden ab ihrer aktuellen Position neu geplant: Wartehalte kommen nur dort hinzu, wo ein Zug noch
  rechtzeitig halten kann – was schon gefahren ist, ändert sich nicht (kein Springen auf der Karte).
  Steckt ein Zug schon im Konflikt, muss der andere warten. Nach dem Entstören wird ebenso nachgeplant.
- ❓ **Entstören bei Deadlocks** (zurücksetzen, Abstellgleis, umbuchen) ist durch die Buchung
  bisher nicht nötig – offen, falls es doch auftritt.
- ✅ **Fehler behoben (Nov. 2026):** Lag ein Wartehalt (z. B. nach dem Entstören) genau eine 10-m-Zelle
  vor dem nächsten Halt, teilte die Fahrzeitrechnung durch fast null – die Fahrt bekam eine Ankunft in
  Monaten und blockierte als „Strecke belegt“ alle anderen. Jetzt: Anfahren und Bremsen innerhalb der
  Zelle (`cellTime`), mit Test.
- ✅ **Fehler behoben (Nov. 2026, Arnstadt):** Stand ein Zug am ersten Wartepunkt vor einer
  eingleisigen Strecke schon mit der Spitze auf einer Weiche davor, verlegte die Buchung das Warten
  an den Halt zurück – und zählte die schon enthaltene Wartezeit noch einmal dazu (1.781 s statt
  ≈ 890 s; der Zug wartete weiter, obwohl der Gegenzug längst durch war). Jetzt zählen beim
  Zurückverlegen nur Wartehalte vor dem Einfahren obendrauf; solche im belegten Abschnitt stecken
  schon in der nötigen Wartezeit (Test `TestWaitNotDoubledWhenMovedBack`).
- ✅ **Nach Abschleppen oder Entstören** nehmen die anderen Fahrten ihre Wartehalte zurück, die noch vor
  ihnen liegen oder gerade laufen (gefahrene bleiben); die Neuplanung setzt nur dort wieder welche, wo
  noch ein Konflikt besteht. Entwicklerfunktion `POST /api/dev/replan` (DEV_MODE) macht dasselbe von Hand.
- ✅ **Fehler behoben (Dez. 2026): Entstören träge, Zug sprang bei einer Störung.** Entstören plante im Klick
  alle Fahrten nach (1–2 s). Jetzt bucht der Klick nur Bezahlung und den neuen Fahrtverlauf des Zuges;
  das Nachplanen der übrigen erledigt der nächste Betriebstakt (≤ 2 s). Bei einer Störung wurde der
  Status sofort gemeldet, der Fahrtverlauf mit dem Halt aber erst nach der Neuplanung gespeichert – die
  Karte ließ den Zug so lange weiterfahren und setzte ihn dann zurück. Beides wird jetzt gemeinsam gespeichert.
- ✅ **Fehler behoben (Nov. 2026): Züge warteten im Kreis.** Die Neuplanung ließ jede Fahrt auf alle anderen
  warten; blockierten sich zwei, legte jeder Durchlauf bei beiden Wartezeit nach (Saalfeld, Erfurt–Ilmenau:
  Stunden). Fand die Neuplanung keine Lösung mehr, fuhr der Zug ungeplant weiter – so standen sich zwei
  Züge auf eingleisiger Strecke gegenüber. Jetzt:
  - **Vorrang bei der Neuplanung:** Eine Fahrt wartet nur auf früher gebuchte Fahrten, liegengebliebene
    Züge und Abschnitte, in denen der andere schon steht; spätere richten sich nach ihr (kein Kreis).
  - **Vorrang je Zugpaar** (20. 12. 2026): Entschieden wird einmal je Paar, nicht je Abschnitt. Steht nur
    einer schon in einem Abschnitt, den der andere noch braucht, geht er auf allen gemeinsamen Abschnitten
    vor – auch vor einem früher gebuchten Gegenzug. Vorher wartete der Gegenzug vor dem eingleisigen
    Abschnitt auf ihn, während er weiter vorn dem früher gebuchten Vorrang lassen sollte: Beide bekamen in
    jedem Durchlauf gleich viel Wartezeit dazu (gemessen mit `TestReplanTrace`: Jenaer Straßenbahnen,
    KISS Leipzig–Stendal, je 87–111 s pro Durchlauf, durch Takttrassen aufgeschaukelt bis Stunden), bis
    einer abgeschleppt wurde. Stehen beide schon im Weg des anderen, bleibt es beim Vorrang nach Buchung –
    das ist ein echtes Gegenüber (unten).
    „Im Weg“ heißt: Der eine belegt schon einen Abschnitt, den der andere noch braucht – außer Blöcken,
    die sich beide in gleicher Richtung teilen dürfen (Unterblöcke der Eisenbahn, Sichtabschnitte der
    Straßenbahn; `game.Shareable`). Ohne diese Ausnahme standen sich zwei hintereinander fahrende Züge
    scheinbar gegenseitig im Weg, es galt wieder der Vorrang nach Buchung, und das Zuschieben begann
    von vorn; daraus entstanden auch echte Gegenüber auf eingleisiger Strecke (beobachtet mit
    `TestStandoffOrigin`). Lokal gemessen: vorher 7–9 Neuplanungen ohne Ruhe und 1–4 Blockaden je
    10 Minuten, danach in 23 Minuten keine.
  - **Blockade:** Findet sie für Züge trotzdem keine Lösung (auch ohne Rücksicht auf Takttrassen), wird
    der später gebuchte abgeschleppt – unbeschädigt an seine Basis, Meldung im Protokoll des Umlaufs,
    danach wird der Rest neu geplant.
  - **Gegenüber:** Auch wenn jede einzelne Planung eine Lösung findet, können sich zwei Züge endlos
    Wartezeit zuschieben (einer wartet im eingleisigen Abschnitt, den der andere braucht). Kommt die
    Neuplanung nach 6 Durchläufen nicht zur Ruhe, sind die Züge verdächtig, die sich in **jedem**
    Durchlauf verändert haben (vorher: im letzten – dann traf es oft unbeteiligte Bahnen, während die
    festgefahrenen Züge bei Saalfeld Wartezeit stapelten, bis 12 Stunden).
  - **Erst ab 2 Stunden Wartezeit abschleppen** (Korrektur 29. 11. 2026): Zunächst galt jede Neuplanung
    ohne Ruhe als Blockade – in 14 Stunden wurden 41 Züge abgeschleppt, meist Erfurter Straßenbahnen im
    dichten Takt, wo sich Wartezeiten nur langsam weiterreichen. Jetzt nur, wenn ein beteiligter Zug schon
    über 2 Spielstunden gewartet hat (die echten Fälle hatten 10 Stunden und mehr) – abgeschleppt wird der,
    der am längsten festhängt. Abschleppen wegen Blockade zählt nicht als Störung (kein Bußgeld).
  - **Tests** (`cmd/server/*_test.go`, Testnetz mit Kreuzungsbahnhof): Vorrang ohne Warten im Kreis,
    Erkennen des Gegenübers, Takttrassen bei der Neuplanung, Bereinigung gestapelter Wartehalte,
    Reservierung einer Taktfahrt (frei, verschoben nach Wartezeit, vorhandene/verfallene, Vorlauf),
    eigene Takttrassen kein Hindernis, Stationen der Achse, Kreuzungshalte, Zweigleisigkeit,
    Wartezeiten in der Umlaufkette, Gleiswahl beim Planen.
  - ✅ **Wartehalte ohne Grund** (29. 11. 2026): Zeigt ein noch nicht abgewarteter Wartehalt auf eine Fahrt,
    die angekommen oder abgeschleppt ist, oder auf eine verbrauchte/verfallene Takttrasse, wird der Zug im
    nächsten Takt neu geplant (vorher wartete z. B. ein entstörter Zug fast 2 Stunden auf einen längst
    angekommenen RE). Beim Entstören gilt der Zug sofort als fahrbereit – vorher übersprang das Aufräumen
    ausgerechnet ihn.
    **Kette (30. 11. 2026, `relaxStale`):** Wird so ein Zug neu geplant, fährt er meist früher. Wartehalte
    anderer Züge, die auf ihn warten, beruhten auf seiner alten, späteren Planung – sie werden mit
    zurückgenommen (und deren Wartende ebenso), die Neuplanung setzt nur das Nötige neu. Vorher stand z. B.
    ein RS1 in Arnstadt noch 6 Minuten vor dem eingleisigen Abschnitt nach Stadtilm, obwohl der Gegenzug
    schon in Neudietendorf war.
  - **Nach dem Serverstart** werden Wartehalte einmal zurückgenommen und neu geplant (räumt Gestapeltes
    auf). Mehrere Wartehalte an derselben Stelle zählen dabei nacheinander (vorher galten sie fälschlich
    alle als schon abgewartet).
  - **Abschleppen und Entstören gezielt** (20. 12. 2026): Zurückgenommen werden nur die Wartehalte, die
    auf den abgeschleppten bzw. entstörten Zug warten, und über die Kette die auf diese Wartenden
    (`relaxStale`, entstörte Züge über `economy.freed`); der entstörte Zug selbst wird gegen die anderen
    nachgeplant. Vorher nahmen beide die Wartehalte aller Fahrten zurück (Entstören dazu eine Neuplanung
    aller): im Betrieb 50–70 neu geplante Fahrten und 3–6 s unter `bookMu` je Abschleppen. Gestapelte
    Wartehalte ohne Bezug räumt weiter der Serverstart auf.
- ✅ **Wartegrund sichtbar:** Jeder Wartehalt merkt sich die Fahrt, auf die er wartet (`Wait.By`,
  im Profil `waits[].by`, bei späterer Abfahrt `delay_by`). Am Zug steht dann „wartet auf freie Strecke –
  wartet auf „Zug X““, „– hinter liegengebliebenem Zug „X““ oder bei einer Kette wartender Züge
  „– Stau hinter liegengebliebenem Zug „X““. Der liegengebliebene Zug selbst trägt auf der Karte
  „⚠ Störung“.

## 9. Güterverkehr ✅

Technische Übersicht (Code, Datenfluss, Zustände): [gueterverkehr-technik.md](gueterverkehr-technik.md).

- ✅ **Güter über Zuglaufgrenzen im Umlauf (Dez. 2026):** Ein Güterzug im Umlauf lädt auch für Ziele
  späterer Zugläufe (Vorausschau einmal rund um den Umlauf), auch am Endhalt; die Ladung bleibt am
  Fahrzeug und fährt im nächsten Zuglauf weiter. Liegt ein Ziel nicht mehr auf dem Weg (Umlauf
  geändert), verfällt sie ohne Erlös (Umlauf-Protokoll). Nicht für Fahrgäste, Fahrten von Hand und
  Flügelzüge. Reihenfolge danach: Verarbeitungsketten, dann ggf. Güter-Haltezeit + DAK.

- Industrieanlagen und Güterbahnhöfe sind oft nicht gemappt – aber **Anschlussgleise
  (`service=spur`)** sind es meist, und sie führen zu echten Kunden. Das Gelände an ihrem Ende
  (`landuse=industrial`, oft mit Namen oder `product=*`) wäre ein Güterkunde; wo nichts erkennbar
  ist, ein generischer Kunde.
- Anfangs einfache Warengruppen passend zu den Wagentypen (Schüttgut, Container, Flüssiggut).
- Offen: feste Lieferketten (Quelle → Verarbeitung → Ziel, wie Simutrans/Transport Tycoon) oder nur
  Verbrauch ohne feste Quelle?

**Datenauswertung (Nov. 2026)**, Importgebiet um Thüringen (ohne Puffer, aber mit Halle/Leipzig-Rand):

- 2.866 Anschlussgleis-Abschnitte (535 km) mit 1.243 Gleisenden, zu rund **317 Anschlussgruppen**
  zusammengefasst; **207** davon enden an einer erkennbaren Fläche (Industrie, Werk, Steinbruch,
  Kraftwerk, Silo, Tanklager), 110 ohne erkennbaren Kunden.
- Überlappende Flächen zu **177 Kunden** zusammengefasst: 91 mit erkennbarer Ware (aus Name,
  Betreiber, `industrial=*`, `product=*`), 32 nur mit Namen, 54 völlig unbenannt.
- Warengruppen per Stichwort: Flüssiggut/Chemie 23, Agrar 19, Stahl/Metall/Schrott 17, Energie 15,
  Container/Logistik 12, Holz/Papier 9, Steine/Erden 8, Zement/Kalk 6, Bergbau (Kali, Kohle) 6,
  Fahrzeugbau 5, Glas 1. Bekannte Kunden sind dabei: Stahlwerk Thüringen, Deuna Zement,
  K+S Werra, Zellstoff Rosenthal, Opel Eisenach, Wiegand Glas, Knauf Gips, GVZ Erfurt,
  Tanklager Großebersdorf, thomas zement Karsdorf.
- Stichwörter sind ungenau: Silos und Tanks stehen oft in fremden Werken (Zementsilo ≠ Getreide),
  Solarparks liegen zufällig an Gleisen, Großanlagen verschmelzen. → Automatik als Vorschlag plus
  **eigene Korrekturtabelle** (wie `custom.stop_position_override`) für die wichtigen Kunden.
- Jena hat kaum gemappte Anschlussgleise (realistisch: wenig Güterverkehr); Schwerpunkte liegen
  um Saalfeld/Unterwellenborn, Erfurt, Eisenach, Nordhausen, Werra-Kalirevier und Leipzig/Halle.
- 52 Gleisharfen (`railway=yard`) als mögliche Güterbahnhöfe / öffentliche Ladestellen.
- ✅ **Abgetrennte Anschlüsse** (Nov. 2026): 24 von 471 Güterkunden lagen auf Gleisstücken ohne
  Verbindung zum übrigen Netz (einzeln erfasste oder unterbrochene Anschlussgleise, z. B.
  „Gewerbepark Tatzendpromenade“ in Jena, 99 m Gleis). Der Server markiert beim Laden des Netzes
  Stationen, deren Gleisstück weniger als 3 Fahrgast-Haltepositionen hat (`Station.Isolated`,
  Zusammenhang ungerichtet über die Pfade); solche Kunden bekommen keine Güter und erscheinen nicht.
  Weichenrichtungen prüft das nicht – ein Anschluss, der nur mit Spitzkehre erreichbar ist, bleibt.
  Der Import meldet dieselben Fälle im Inspector als Auffälligkeit **`freight_isolated`** (mit
  Kundenname und Länge des Gleisstücks) – dort sieht man, wo in OSM ein Gleisstück fehlt.

**Richtung (besprochen, Nov. 2026):**

- **Verarbeitungsketten später** – nach dem Muster der Umstiege: Gelieferte Ware erzeugt beim
  Verarbeiter neue Ware, die weiter will.
- **Übergabepunkte** als Quellen und Senken für alles, was über das Spielgebiet hinausgeht:
  - Gleise in Nachbarregionen (am Gebietsrand; auch bei einem späteren Deutschland- oder
    Europa-Server bleibt ein Rand), an der Küste zusätzlich Fährhäfen,
  - andere Verkehrsträger: Straße am GVZ (z. B. Erfurt-Vieselbach), Seehafen (z. B. Hamburg),
  - später auch für den internationalen Personenverkehr.
- **Aufträge als Chargen statt Ausschreibungen:** Ein Standort bietet laufend kleinere Chargen zu
  festen Zielen an; sie verfallen (deutlich langsamer als Fahrgäste). Wird eine Verbindung bedient,
  wächst die regelmäßig angebotene Menge → der Spieler baut Güterlinien auf und muss Leerfahrten
  durch passende Rückladung vermeiden.
- **Umschlagplätze** (z. B. Rangierbahnhof Arnstadt): Der Spieler stellt keine Züge um; an einem
  Umschlagplatz abgelieferte Chargen werden 1:1 zu neuen Chargen zum eigentlichen Ziel.
- Städtische Versorgung: **Mittelweg** – Städte erzeugen Nachfrage nach Konsumgütern, beliefert
  wird ein GVZ bzw. Güterbahnhof in der Nähe (letzte Meile per Lkw). Post vorerst nicht (evtl. später
  als Bonus der Freischaltung „Historische Züge“).
- Reihenfolge: erst Kunden und Wagen (✅ 9a), dann Übergabepunkte am Rand und Umschlagplätze.

### 9a. Kunden, Wagen und Gütermodell ✅

**Kunden (Import):** `scripts/prepare-freight.sh` schneidet Industrie-, Werks-, Steinbruch-,
Kraftwerks-, Silo- und Tankflächen aus (mit OSM-Typ/-ID). Der Importer macht **Gleisenden** auf
Anschluss-, Abstell- und Rangiergleisen (`service=spur|siding|yard`, `usage=industrial`), die in einer
solchen Fläche liegen (≤ 60 m), zu **Ladestellen**: je Fläche eine Station `kind = freight` mit bis zu
4 Haltepositionen (möglichst weit auseinander). Liegen mehrere Flächen am Gleisende, gewinnt die mit
erkennbarer Ware vor Silo/Tank vor benanntem vor unbenanntem Gewerbe, dann die nähere/kleinere.
Ladestellen zählen für Bahnhofsbereiche und Signale nicht mit – das übrige Netz bleibt unverändert.
Ergebnis im Importgebiet: **471 Kunden** mit 1.176 Ladestellen (177 mit erkennbarer Ware).

**Kundenart** per Stichwort aus Name, Betreiber und Tags (`internal/freight/classify.go`, erste
passende Regel gewinnt); Solar-, Wind- und Wasserkraft fallen heraus. Unbenannte Kunden heißen nach
Art und nächstem Ort („Steinbruch Kahla“). Korrekturen von Hand: `custom.freight_override`
(Kundenart, Name oder ausschließen; überlebt Neuimporte).

| Kundenart | versendet | empfängt |
|---|---|---|
| Raffinerie | Mineralöl, Chemie | – |
| Tagebau | Kohle | – |
| Zementwerk | Zement/Kalk | Kohle |
| Steinbruch | Kies/Schotter | – |
| Betonwerk | – | Zement, Kies |
| Stahlwerk | Stahl | Schrott |
| Recyclinghof | Schrott | – |
| Metallwerk | Stückgut | Stahl |
| Papierfabrik | Papier | Holz, Chemie |
| Sägewerk | Holz | – |
| Kaliwerk | Kali/Salz | – |
| Chemiewerk | Chemie | Mineralöl |
| Kraftwerk | – | Kohle |
| Tanklager | – | Mineralöl |
| Mühle/Zucker/Brauerei | Stückgut | Getreide |
| Agrarsilo | Getreide | Kali (Dünger) |
| Autowerk | Autos | Stahl, Container |
| Terminal/GVZ | Container | Container, Autos, Papier |
| Glaswerk | Stückgut | Kies |
| Gleisanschluss (sonst) | Stückgut | Stückgut |

**Waren und Wagen:** 14 Warengruppen, jede braucht eine Wagengattung: Schüttgutwagen (Kohle, Kies,
Schrott), Silowagen (Zement, Getreide, Kali), Kesselwagen (Mineralöl, Chemie), Rungenwagen (Stahl,
Holz), Schiebewandwagen (Papier, Stückgut), Containerwagen, Autotransportwagen. Alle gehören zur
Freischaltung „Güterverkehr“. Fracht je Wagen: **×5** (`FreightScale`) auf 15 € + 3,0–5,0 € je km Luftlinie
(Massengut billig, Chemie, Container und Autos teurer). Der Faktor kam im Dez. 2026 dazu: Die Grundsätze
entsprechen etwa echten Preisen, Trassengebühren und Fahrgeld sind im Spiel aber hochskaliert – ein
Getreidewagen über 44 km brachte 174 € (so viel wie vier Fahrgäste), der Zug zahlte 1.944 € Gebühr. Jetzt
870 €; ein voller Güterzug fährt seine Gebühr ein. Die Umladegebühr ist im selben Verhältnis skaliert.

**Gütermodell** (`internal/freight/engine.go`) – wie die Fahrgäste, aber in Wagenladungen:
- Jeder Versender bietet je Ware Chargen zu bis zu **4 Zielen** (Empfänger dieser Ware, 5–250 km,
  gewichtet nach Größe und Entfernung) – **unabhängig von Zugläufen**, damit man sieht, was es gibt.
- Je Relation wartet ein Bestand W; er wächst mit der Rate r und verfällt mit τ = 1 Spieltag – aber
  **erst über einer vollen Wagenladung** (Dez. 2026): Eine angefangene Ladung wächst, bis der Wagen voll
  ist. Vorher pendelte sich eine Relation unter einem Wagen je Tag bei W = r · τ < 1 ein und wurde nach dem
  ersten Abholen nie wieder bedient (z. B. Getreide Silo Ebeleben → Nordbrand, 0,95 Wagen/Tag).
- **Wachstum durch Bedienung:** r = min(Obergrenze, Grundangebot + 1,3 · abgeholt/Tag) über ein
  Gedächtnis von 3 Spieltagen. Grundangebot 15 % der Obergrenze, mind. 1 Wagen/Tag; Obergrenze je
  Kunde und Ware 2 + 0,4 · Fläche (ha), höchstens 50 Wagen/Tag (Gewerbe höchstens 8).
- **Bedienung bündelt die Ware** (Dez. 2026, `updateCaps`): Die Liefermenge einer Quelle verteilt sich je
  Ware auf mehrere Ziele. Werden nur einige bedient, übernehmen diese – anteilig – den Anteil der übrigen
  (Obergrenze steigt; insgesamt bleibt es bei der Liefermenge der Quelle). Wer zuverlässig abholt, bekommt
  mehr Aufträge: ein kleines Silo mit vier Zielen liefert dem einzigen Abholer bis zu seiner ganzen Menge.
- **Beladen:** nur ganze Wagen, nur in passende Wagen, nur zu Zielen, die der Zug später noch anfährt
  (bis zur Wiederkehr der Ladestelle). Bei knappem Platz Wagen für Wagen an die Relation mit den
  meisten Wartenden. **Entladen** am Ziel, dann wird abgerechnet (Buchung „Fracht“).
- Bedienung der Ladestellen als **Schiebefahrt** (Abschnitt 4: im Anschlussbahnhof Kopf machen und
  hineinschieben, wieder herausziehen – oder vorwärts hinein und herausschieben). Basen an Ladestellen
  gibt es nicht.
- Anzeige (erst nach der Freischaltung „Güterverkehr“): Ladestellen als gelb-braune Punkte, Badge „▣ n Wg“ für wartende Wagenladungen (ab
  Zoom 12); Klick zeigt Versand/Empfang und die Angebote (wartet, je Tag, Obergrenze, €/Wagen).
  Am Zug „beladen/gesamt Wg“ und die Ladung nach Ware und Ziel.
- ✅ **9b: Übergabepunkte und Umschlagplätze** (Nov. 2026, `internal/freight/nodes.go`, gepflegte Liste an
  vorhandenen Bahnhöfen – im Code versioniert statt Korrekturtabelle, damit sie im Review sichtbar ist):
  - **Übergabepunkte** (12, violett auf der Karte): Bahnhöfe an Strecken, die das Importgebiet verlassen
    (am Rand des Rechtecks, also weit außerhalb Thüringens: Einbeck, Wulfen, Bergwitz, Gatersleben,
    Mockrehna, Kühren, Arzberg, Wunsiedel, Zapfendorf, Schweinfurt, Sterbfritz, Morschen), je mit
    **Hinterland** im Namen (z. B. „Richtung Hannover · Seehäfen Hamburg, Bremerhaven“), Weg außerhalb
    (km) und Waren. Quelle und Senke: bis **100 Wagen/Tag je Ware**, Grundangebot nur **5 %**, wächst mit
    der Bedienung. **Fracht** = Luftlinie im Gebiet + **30 % des Weges außerhalb** (Übergabezuschlag).
    Bei einem Deutschland-Server werden die Hinterland-Ziele echte Bahnhöfe (Häfen, Fähranleger).
  - **Zielwahl:** Übergabepunkte haben eigene Plätze neben den 4 Nahzielen: Fernverkehrsgüter
    (Container, Autos, Chemie, Stahl) gehen an die 2 mit dem längsten Weg nach draußen (Seehäfen),
    andere Waren an den nächsten. Vom Übergabepunkt aus wird jeder Kunde mit halbem Gewicht ohne
    Entfernungsabschlag gewählt.
  - **Transit** zwischen Übergabepunkten: nur Fernverkehrsgüter, ab 100 km, zu den 3 weitesten,
    höchstens **20 Wagen/Tag je Paar** – Zusatzgeschäft für die Hauptstrecken.
  - **Umschlagplätze** (8, türkis): Arnstadt, Erfurt-Vieselbach, Eisenach, Saalfeld, Gera, Nordhausen,
    Großkorbetha, Halle. Eine Ladung fährt **über** einen späteren Umschlagplatz, wenn der Zug ihr Ziel
    nicht anfährt und der Umschlagplatz höchstens 60 % der Luftlinie vom Ziel entfernt und mindestens
    5 km vom Ladeort weg ist (sonst der nächste am Ziel). Dort wird der Abschnitt bezahlt; nach
    **30 Spielminuten Umschlag** steht die Ladung zur Weiterfahrt bereit (wartet höchstens 2 Spieltage).
    Den Grundbetrag fürs Be- und Entladen gibt es nur im ersten Abschnitt. Am Zug steht „über …“, im
    Fenster des Umschlagplatzes die wartende Ladung (↻).
  - **Automatische Umschlagplätze (Dez. 2026, Spielwelt Deutschland):** Der Importer fasst Rangiergleise
    (`service=yard`, Regelspur) zu Gleisgruppen zusammen (Gleise höchstens 250 m auseinander) und
    schreibt ihre Länge dem nächsten Vollbahn-Personenbahnhof im Umkreis von 3 km gut (Haltepunkte mit
    doppeltem Abstand, damit möglichst ein richtiger Bahnhof den Namen gibt; `net.station.yard_km`,
    `internal/topology/yards.go`). Gleise auf Werksflächen (Flächen der Güterkunden) und außerhalb des
    Kerngebiets zählen nicht – die Werksbahnen von Thyssen Duisburg (ohne Abzug 278 km) oder Salzgitter
    (216 km) sind keine Rangierbahnhöfe, Basel-Muttenz liegt in der Schweiz. Der
    Server macht ab **25 km** Rangiergleis einen Umschlagplatz („Umschlag <Bahnhof>“), wenn im Umkreis
    von **20 km** noch keiner liegt – der größere zuerst (`cmd/server/hubs.go`; Werte in
    `internal/freight/nodes.go`, wirken ohne Neuimport). Die gepflegte Liste `Nodes` bleibt und hat
    Vorrang (Arnstadt, Gera, Vieselbach … erkennt die Automatik nicht); `NoHub` schließt Stellen aus
    (Abstellanlagen des Personenverkehrs wie ICE-Werke). Alle Umschlagplätze verhalten sich gleich,
    auch sehr große Rangierbahnhöfe wie Maschen (Sonderrolle bewusst offen gelassen). Messung im
    Dez. 2026 (Probeimport): Maschen 174 km, Nürnberg Rbf 124, Hamburg-Eidelstedt 101, Hamm 93,
    Köln-Gremberghoven 92, Mannheim 89, Seelze 83, Halle 74, Kornwestheim 70, Seddin 61, Erfurt 30,
    Saalfeld 27 – zusammen 53 automatische Umschlagplätze plus die 8 gepflegten; 31 Kandidaten fallen
    wegen des Mindestabstands weg (vor allem im Ruhrgebiet, in Köln und Hannover). Der Name kommt vom
    zugeordneten Bahnhof und ist nicht immer der des Rangierbahnhofs (Mannheim ARENA/Maimarkt,
    Galluswarte) – umbenennen über einen Eintrag in `Nodes` mit demselben Bahnhof.
    Gepflegt (Dez. 2026): Rbf-Namen für Mannheim, Frankfurt, Leipzig-Engelsdorf, Duisburg, Nürnberg,
    Hamm, Köln-Gremberghoven und Hamburg-Eidelstedt; München Nord Rbf (Allach) statt der Abstellanlagen
    an der Donnersbergerbrücke; `NoHub` für Berlin-Lichtenberg (Rummelsburg) und Berlin-Charlottenburg
    (Grunewald) – Berlin wird über Seddin, Elstal (Wustermark) und Eberswalde bedient. Ergebnis im
    Probeimport: 17 gepflegte und 43 automatische Umschlagplätze.
  - Start (29. 11. 2026): 2.841 Wagenladungen warten, davon 588 an Übergabepunkten; das GVZ Erfurt
    schickt Container Richtung Hamburg/Bremerhaven (996 €/Wagen) und Rotterdam.
- ✅ **9c: Erreichbarkeit und Umladestellen zwischen Spurweiten** (30. 11. 2026):
  - **Güternetze** (`network/freightnet.go`): zusammenhängende Gleisnetze je Spurklasse (Eisenbahn,
    Stadtbahn, Schmalspur; ohne Straßenbahn und Feldbahn). Ein Dreischienengleis („1000;1435“) gehört zu
    beiden Netzen – sonst wären HSB und DB-Netz über die Nordhäuser Gleise eins. Vorher wählte der
    Güterverkehr Ziele nur nach Luftlinie, auch unerreichbare (Schmalspurkunden mit Zielen im DB-Netz).
  - **Kunden** gibt es nur an „richtigen“ Netzen (mindestens 3 Fahrgast-Halte); Kunden an Feld- und
    isolierten Werksbahnen fallen weg (443 Kunden). Relationen nur im selben Netz oder über Umladestellen.
  - **Umladestellen automatisch erkannt** (`freightTransfers`, Pflicht für spätere große Karten): ein
    Bahnhof mit Gleisen zweier Spurweiten (Quedlinburg, Meuselwitz, Regis-Breitingen) oder zwei
    Nachbarbahnhöfe verschiedener Spurweite bis 300 m (Nordhausen Nord – Nordhausen, Benndorf –
    Klostermannsfeld). Ergänzbar durch die gepflegte Liste `freight.Transfers` (bisher leer). Auf der
    Karte braun.
  - **Ablauf** wie am Umschlagplatz: Ladung für ein anderes Netz fährt „über“ die Umladestelle; der
    Abschnitt bis dorthin wird bezahlt, **abzüglich 40 € je Wagen Umladegebühr**; nach **1 Spielstunde**
    steht sie auf der anderen Seite (Nachbarbahnhof bzw. Gleise der anderen Spurweite) bereit – nur für
    Züge im passenden Netz (die Abrechnung kennt das Netz des Zuges aus erstem Gleis und Spurweite).
  - **Schmalspur-Güterverkehr** (Freischaltung Güterverkehr): Wagen ohne feste Spurweite – gedeckt
    (Stückgut), offen (Schüttgut), Rungenwagen, Kesselwagen; Diesellok HSB 199 861–872 „Harzkamel“
    (Meterspur, Werte teils geschätzt); Vorlage „Schmalspur-Güterzug“. Ein Schmalspurwagen zählt
    vereinfacht als eine Wagenladung wie ein Regelspurwagen.
  - Später denkbar: Roll- bzw. Rollbockwagen (Regelspurwagen auf der Schmalspur, wie früher in Nordhausen).
- ✅ **Warenfilter auf der Karte** (1. 12. 2026): Auswahl „Ware“ oben rechts (mit freigeschaltetem
  Güterverkehr, gemerkt im Browser). Versender der Ware grün, Empfänger pink (blau sind die eigenen Züge),
  beides grün mit pinkem Rand; die übrigen Güterkunden blass; die Etiketten „▣ n Wg“ zeigen nur die
  wartenden Wagen dieser Ware (`/api/freight/customers`: `waiting_goods`, `Engine.WaitingByGood`).
- ✅ **Güterströme eines Kunden** (1. 12. 2026, `Engine.Flows`, `GET /api/freight/flows?key=…`): im Popup
  eines Güterkunden „⇄ Güterströme zeigen“. Luftlinien zu seinen Abnehmern (grün) und von seinen
  Lieferanten (pink), bediente Relationen durchgezogen (zuletzt abgeholt), unbediente gestrichelt, Breite
  nach Angebot je Tag. Die Linien knicken an Umladestellen (anderes Gleisnetz, zwingend; die Umladestelle
  mit dem kürzesten Gesamtweg) und an Umschlagplätzen, an denen gerade Ladung dieser Relation wartet – so
  entsteht je Kunde ein kleines Netz. Unten links eine Liste der Ströme (Ware, Gegenstelle, „über …“,
  Angebot, Wartende); ✕ bzw. derselbe Knopf blendet sie aus.
- ❓ Offen: Ladezeit je Wagen (derzeit nur die normale Haltezeit), Abstimmung der Frachtpreise
  mit `cmd/econsim`.

## 10. Betrieb: Trassen und Konflikte ✅ (7a)

✅ **Trassenbuchung beim Losschicken** (`internal/game/booking.go`) – *rechnen statt simulieren*:

- **Blöcke:** Gleisstück zwischen zwei Weichen, Kreuzungen oder Gleisenden; Haltepunkte unterbrechen
  ihn nicht. Eine eingleisige Strecke zwischen zwei Kreuzungsbahnhöfen ist damit ein Block – das wirkt
  automatisch als Richtungssperre. **Weichen und Kreuzungen** sind eigene Ressourcen: dort immer nur
  ein Zug zur Zeit.
- Belegt ist eine Ressource vom Erreichen durch die Zugspitze bis zur Räumung durch das Zugende.
  **Grenzzeichen:** Eine Weiche oder Kreuzung ist schon belegt, sobald die Zugspitze 40 m davor ist,
  und erst frei, wenn das Zugende 40 m dahinter ist (Straßenbahn 10 m). Wartende Züge halten 10 m vor
  diesem Bereich – vorher standen sie nur 10 m vor dem Weichenknoten, und ein vorbeifahrender Zug
  überlappte auf der Karte mit ihrer Spitze.
- **Eisenbahn:** höchstens ein Zug je Block (30 s Puffer).
- **Straßenbahn fährt auf Sicht:** mehrere Bahnen in derselben Richtung dürfen sich einen Block
  teilen, entgegenkommende nicht. Damit sie nicht ineinander fahren (vorher genügte ein Zeitabstand
  von 20 s – hielt die vordere an einer Haltestelle, rückte die hintere in sie hinein), ist jeder
  Straßenbahn-Block in **Sichtabschnitte von etwa 100 m** geteilt: In einen Abschnitt fährt eine Bahn
  erst ein, wenn das Ende der vorderen ihn geräumt hat; sie wartet an der Abschnittsgrenze davor.
- **Konflikt:** Der neue Zug wartet am letzten Wartepunkt vor dem belegten Abschnitt (vor einer
  Weiche oder an einem Halt) oder fährt später ab. Wartet er dabei selbst jemandem im Weg, weicht er
  weiter zurück. Wer zuerst bucht, hat Vorrang; gebuchte Fahrten ändern sich nicht → keine Deadlocks.
  Mehr als 2 Spielstunden Warten: „Strecke belegt – später versuchen“.
- Vor dem Losschicken zeigt der Planer Wartezeit bzw. spätere Abfahrt an; unterwegs steht
  „wartet auf freie Strecke“ am Zug.
- ✅ **Selbsttätiger Streckenblock** (`network.BlockInfo.Cuts`): Abschnitte werden für Folgezüge in
  Unterblöcke geteilt (Eisenbahn-Regeln, also auch U-Bahn und Stadtbahn auf eigenem Gleis). Folgezüge
  brauchen nur einen freien Unterblock und können an dessen Grenze warten; die Richtungssperre gilt
  weiter für den ganzen Abschnitt.
  - **An Halten (21. 12. 2026):** Grenzen vor und hinter jedem Bahnsteigbereich, also Halteposition
    ± 200 m bei Eisenbahn und Schmalspur, ± 100 m sonst (die Zugmitte steht am Halt; eine U-Bahn mit
    115 m passt hinein). Das wirkt wie Ein- und Ausfahrsignale. Grenzen außerhalb des Abschnitts oder
    weniger als 50 m von der nächsten entfernt entfallen. Anlass: Bei der U-Bahn liegen oft mehrere
    Halte zwischen zwei Weichen, in München etwa Münchner Freiheit – Giselastraße – Universität –
    Odeonsplatz (1,85 km, ein Block). Ein Folgezug wartete an der Münchner Freiheit, bis der vordere
    hinter der Weiche vor dem Odeonsplatz war. Gemessen mit U3 und U6 auf der Stammstrecke, Folgezug
    in 20-s-Schritten über ±30 min gestartet: Vorher warteten 25 von 181 Starts, zusammen 6.033 s
    und höchstens 482 s. Danach waren es 9 Starts, zusammen 753 s und höchstens 163 s. Im ganzen
    Netz gibt es jetzt rund 62.000 statt 31.000 Grenzen.
  - **Lange Stücke** zwischen diesen Grenzen bzw. ohne Halt: je etwa 1,5 Bremswege bei der mittleren
    erlaubten Geschwindigkeit (1,5 · v² / (2 · 0,7 m/s²)), mindestens 1 km; geteilt wird nur, was für
    zwei solche Stücke reicht. Bei 160 km/h rund 2 km, bei 100 km/h 1 km. Thüringen vor der Teilung an
    Halten: 867 Abschnitte → 4.852 Unterblöcke, im Mittel 1,2 km.
- ✅ **Gleiswechsel bei Konflikten** (Dez. 2026, `cmd/server/trackswitch.go`, `Graph.SwitchPositions`):
  An Halten und Durchfahrten in Bahnhofsbereichen weicht die Buchung auf ein anderes Gleis aus –
  gleiche Station, gleiche Einfahrt, gleiche Ausfahrt, keine zusätzliche Wende (siehe Abschnitt 3).
  Probiert wird vom Ziel her, je Stelle die Variante mit der frühesten Ankunft:
  - **„Gleis egal“** (Halt oder Durchfahrt): schon bei kleinem Gewinn (> 0,5 s), ohne Nachteil.
  - **Festes Gleis** bzw. fester Weg: nur, wenn der Zug wegen Konflikten mindestens 2 min wartet und das
    andere Gleis mindestens **2 min** (`fixedSwitchGain`) früher ankommt. An Halten kostet das Ansehen:
    Abzug „Gleiswechsel“ auf die Zufriedenheit (Abschnitt 7). Durchfahrten ohne Halt: kein Abzug.
    Nicht bei Betriebshalten, nicht wenn der Zug im Bereich rangiert (Wende außer am Halt), nie am Start.
  - **Einzelfahrten:** beim Losschicken (`planTracks`) gegen die aktuelle Belegung.
  - **Umläufe:** je Takttrasse (`planSlot`) gegen die tatsächliche Belegung – nur unterwegs; Start und
    Ziel jedes Zuglaufs bleiben, wie der Umlaufplan sie gewählt hat (daran hängen Wende, Umsetzen und der
    nächste Zuglauf). Damit das Zeitbudget je Takt reicht, wird nur probiert, wo die geplante Variante
    wartet. Die Takttrasse speichert den gewählten Weg; die Fahrt fährt genau ihn.
  - **Nur wo der Konflikt liegt (20. 12. 2026):** Probiert wird eine Stelle nur, wenn ein Konflikt, auf
    den die Buchung gestoßen ist (`Booking.Conflicts`, auch einer, dessen Wartehalt später in eine spätere
    Abfahrt aufging), im geänderten Weg der Stelle liegt – bis `switchConflictMargin` = 150 m davor oder
    dahinter. Vorher wurde jede Stelle probiert, sobald der Zug irgendwo wartete: Ein Fernzug mit
    1 267 Abschnitten buchte 77 Stellen durch (71 s). Ausnahme Einzelfahrt von Hand (`freeAlways`): dort
    zählt auch Gewinn ohne Wartezeit (Wunschbahnsteig, kürzerer Weg), alle Stellen wie bisher.
  - **Anzeige:** Am fahrenden Zug „nächster Halt Mitte (Gl. 3 statt 2)“ (`run.halt_tracks`).
- ✅ Störungen (7b) blockieren ihren Abschnitt; die übrigen Fahrten werden dann neu geplant.

## 11. Anmeldung ✅

Kein eigenes Login-System: Anmeldung über **OAuth etablierter Anbieter** (umgesetzt 3. 12. 2026, Domain
**railtakt.de**, dazu railtakt.com als Weiterleitung). Der Namens-Login ohne Passwort ist abgeschafft –
auch lokal; ältere Spielstände ohne verknüpften Anbieter sind damit nicht mehr erreichbar.

- **Anbieter:** OpenStreetMap, Google, GitHub, Discord – anbieterneutral: Alle laufen gleich
  (Authorization Code mit PKCE, Discord ohne), danach liefert eine Nutzer-Schnittstelle des Anbieters die
  Kennung. Ein weiterer Anbieter ist ein Eintrag in `cmd/server/auth.go` plus Zugangsdaten.
- **Datensparsam:** Vom Anbieter speichern wir nur seine feste Kennung des Nutzers (`game.identity`:
  Anbieter + Kennung → Spieler) – keinen Namen, keine E-Mail, kein Bild. Den Spielernamen wählt der Spieler
  bei der Erstanmeldung selbst (eindeutig, höchstens 40 Zeichen).
- **Ablauf:** „Anmelden mit …“ → Anbieter → `/auth/callback/<anbieter>`. Bekannte Kennung: angemeldet. Neue
  Kennung: Erstanmeldung (`game.auth_pending`, 30 min) – Namen wählen, Konto entsteht.
- **Sitzung:** Zufallsschlüssel im Cookie `rt_session` (HttpOnly, SameSite=Lax, über https Secure), in der
  Datenbank nur sein SHA-256 (`game.session`); gilt 30 Tage nach der letzten Nutzung. Schreibende Aufrufe
  von fremden Seiten (Origin) werden abgewiesen. Abmelden löscht die Sitzung.
- **Mehrere Anbieter:** Im Nutzerkonto weitere verknüpfen (je Anbieter ein Konto) oder lösen – der letzte
  bleibt. Ein Anbieter-Konto gehört höchstens einem Spieler.
- **Konfiguration:** `PUBLIC_URL` und je Anbieter `OAUTH_<ANBIETER>_ID/_SECRET` (in `.env`, Vorlage
  `.env.example`; nicht im Repo). Rücksprungadresse je Anbieter: `<PUBLIC_URL>/auth/callback/<anbieter>`.
  Lokal `http://127.0.0.1:8080` statt localhost – OSM erlaubt http-Rücksprünge nur für 127.0.0.1; wer das
  Spiel über localhost öffnet, wird beim Anmelden dorthin umgeleitet (Cookies gelten je Rechnername).
  OSM nur mit Berechtigung `openid` (Kennung aus `/oauth2/userinfo`).
- **Anmeldeknöpfe** mit den Logos der Anbieter (offizielle Dateien, unverändert, lokal unter
  `frontend/public/auth/` – keine Abrufe bei Dritten): Format nach Googles Vorgabe „Sign in with Google“,
  heller Stil, für alle vier gleich. Im Nutzerkonto steht das kleine Logo vor jedem Anbieter. Quellen:
  Google-„G“ aus den Branding-Vorgaben, GitHub- und Discord-Zeichen aus Simple Icons (Discord in Blurple
  #5865F2), OSM-Logo von Wikimedia Commons. Vor der Veröffentlichung die aktuellen Markenrichtlinien prüfen.
- Test `TestOAuthFlow` spielt den ganzen Ablauf gegen einen nachgebauten Anbieter durch (braucht die Datenbank).
- ✅ Impressum und Datenschutzerklärung (`web/impressum.html`, `web/datenschutz.html`).
- ✅ **Hilfeseite** (`web/hilfe.html`, Dez. 2026): Schnellanleitung (die ersten 15 Minuten), ausführliche
  Anleitungen je Spielbereich (Oberfläche, Basen, Zugläufe, Losschicken, Takt, Fahrgäste, Geld,
  Störungen, Freischaltungen, historische Züge, Güter, Konto) und FAQ als aufklappbare Fragen. Hier steht
  auch, dass historische Züge nur ein Bonus sind. Verlinkt im Fuß des Spiels, auf der Startseite, in den
  Rechtsseiten und in der Sitemap. **Bei Regeländerungen mitpflegen.**
- ✅ **Tutorial „Erste Schritte“** (Dez. 2026, `frontend/src/tutorial.ts`, `cmd/server/tutorial.go`):
  Karte oben im Spielfenster, sperrt nichts. Je ein Schritt mit kurzer Erklärung und Link in die Hilfe;
  der nächste Reiter bzw. Knopf pulsiert blau. Schritte gelten als erledigt, sobald der Spielstand passt:
  1. Basis gegründet · 2. ein Zuglauf gespeichert · 3. Rückfahrt (ein Zuglauf beginnt, wo ein anderer
  endet) · 4. erste Fahrt gestartet · 5. erste Fahrt **angekommen** · 6. zweite Fahrt gestartet ·
  7. Ausblick (Takt ab 1.000 Fahrgästen, ☺, Statistik) mit „Abschließen“.
  - **Belohnung 2.000 €** einmal je Spieler (Buchungsart `tutorial`, eindeutiger Index auf `game.ledger`);
    der Server prüft vorher selbst: Basis, ≥ 2 gestartete und ≥ 1 angekommene Fahrt.
  - Gespeichert nur `game.player.tutorial` (NULL = läuft, `done`, `skipped`); Fahrtenzahlen liefert
    `/api/me` (`tutorial`). Spieler von vor der Einführung: `skipped`.
  - „überspringen“ auf der Karte; im Nutzerkonto **Tutorial neu starten** (Bonus trotzdem nur einmal).
  - Bei laufendem Tutorial entfällt der Einstiegstext im Reiter Basen.
- ✅ **Hinweise beim ersten Mal** (Dez. 2026, `frontend/src/hints.ts`): gelbe Karte unter dem Tutorial,
  immer nur ein Hinweis, mit „Verstanden“, Link in die Hilfe und „keine Hinweise mehr“. Vorrang in dieser
  Reihenfolge: erster Ausfall · Zug wartet auf einen anderen (Wartehalt mit `by`) · erster Bahnhofsbereich
  im Planer · Planer · Zug-Editor · Takt freigeschaltet · Takt-Reiter · Statistik · Güterverkehr
  freigeschaltet · Geld unter 1.000 €. Während des Tutorials nur die, die es nicht schon erklärt
  (Ausfall, Warten, Bahnhofsbereich, Editor, Geld).
  - Gespeichert: `game.player.hints` (Schlüssel `[a-z_]`, höchstens 64; `*` = keine mehr), geliefert in
    `/api/me` → `tutorial.hints`; `POST /api/tutorial` mit `hint` bzw. `hints_reset`.
  - Nutzerkonto: **Hinweise wieder zeigen**. Test: `hints.test.ts`.
- **Offen:** Hosting mit https.

✅ **Seite „Nutzerkonto“** (Klick auf den eigenen Namen oben im Panel, im Seitenfenster): Name,
Spieler seit, Kennzahlen (Kontostand, Fahrten, beförderte Fahrgäste, Fahrgeld insgesamt, Züge, Basen,
Zugläufe, Umläufe), Platz für die spätere Anmeldung.
- ✅ **Konto löschen:** löscht alles, was dem Spieler gehört – Basen, Züge (auch fahrende), Fahrten,
  Zugläufe, Umläufe, Freischaltungen, Buchungen. Zur Sicherheit muss der Spielername eingetippt
  werden; danach ist man abgemeldet.
- Der bisherige Reiter „Konto“ (Buchungen, Freischaltungen) heißt jetzt **„Finanzen“**.

## 11a. Probeimport Deutschland (29. 11. 2026)

Messung, ob das Spiel auf ganz Deutschland wachsen kann – in einer zweiten Datenbank `train_de`
(nur das Netz: `data/rail-germany.osm.pbf`, Rechteck 5,86–15,04 °O / 47,27–55,06 °N, ohne Gebäude,
Flächen, Güterkunden und Busse; das Spiel blieb unberührt).

| | Thüringen | Deutschland (nur Netz) |
|---|---|---|
| Knoten / Gleisstücke | 26.000 / 31.000 | 205.000 / 247.000 |
| Gleis | 11.900 km | 92.000 km |
| Stationen | 2.300 | 13.700 |
| Import | ca. 1 min | 8 min, Spitzenspeicher 4,4 GB |
| Serverstart | ca. 1 s | 7 s (vorher 82 s, siehe unten) |
| Server-Speicher | 210 MB | 0,4–1 GB |
| `/api/graph` | 1,3 s, 2 MB | 1,1 s (vorher 41 s), 17,6 MB |
| Gleisgeometrie fürs Frontend | 18 MB | 140 MB (26 MB komprimiert) |
| Spiel im Browser bereit | 9 s, 109 MB | 20 s, 404 MB |

- ✅ **Behoben:** Index `net.zone_node (zone_id)` (die Abfrage je Bahnhofsbereich war quadratisch);
  Normierung im Fahrgastmodell über ein Raster innerhalb der Reichweite statt jede Station mit jeder
  (`traffic.forEachNear`, Test: dieselben Paare).
- **Folgerung:** Server und Datenbank schaffen Deutschland. Engpass ist das Frontend (alles auf einmal
  laden) – für einen Deutschland-Server braucht die Karte Kacheln bzw. Laden nur des sichtbaren
  Ausschnitts. Der Import braucht schon ohne Zusatzdaten 4,4 GB; Gebäude und Flächen für Deutschland
  sind noch nicht gemessen (Stufe 2).

- ✅ **Importgebiet als Parameter (Dez. 2026):** `REGION=thueringen|germany` für `scripts/prepare-*.sh`
  (gemeinsam in `scripts/region.sh`), `-region` für den Importer (Dateien `data/*-<region>.*`, Rechteck;
  einzeln gesetzte Flags gehen vor). Deutschland ohne Ausschnitt (Geofabrik-Auszug = Gebiet), Busfahrplan
  „ÖPNV Deutschland“ (gtfs.de, DELFI, CC BY 4.0). Produktivimport auf dem Spielserver:
  `docs/installation.md` Abschnitt 4.3. Standard bleibt Thüringen für die Entwicklung.

**Frontend-Speicher (29. 11. 2026)** – gemessen im Browser (Chrome, Spieler mit 58 Zügen, Thüringen):

| | Tab-Prozess | JavaScript Hauptthread |
|---|---|---|
| vorher (GeoJSON-Netz, Geometrie im Planer) | 467 MB | 50 MB |
| ✅ Stufe 1: Kartennetz als Vektorkacheln | 338 MB | 50 MB |
| ✅ Stufe 2: Planungsnetz ohne Geometrie | 333 MB | 38 MB |
| zum Vergleich: leere Seite / nur Hintergrundkarte | 74 / 130 MB | – |

- ✅ **Stufe 1 – Vektorkacheln** (`cmd/server/tiles.go`): `/api/tiles/{Importstand}/{z}/{x}/{y}` aus PostGIS
  (`ST_AsMVT`, Ebenen „paths“ und „stops“; Nebengleise und Haltepositionen erst ab Zoom 10), im Server
  zwischengespeichert, im Browser unbegrenzt (Importstand in der URL). Vorher hielt MapLibre für die
  GeoJSON-Quelle einen Kachelindex des ganzen Netzes für alle Zoomstufen im Speicher.
- ✅ **Stufe 2 – Geometrie bei Bedarf:** `/api/graph` liefert Gleisstücke ohne Geometrie und die
  Knotenkoordinaten; die Geometrie holt das Frontend gebündelt über `POST /api/paths/geom` (fahrende Züge
  vor dem Zeichnen, Planer und gezeigter Zuglauf im Hintergrund – bis dahin Geraden zwischen den Knoten),
  kompakt als Zahlenreihen, höchstens 40.000 Gleisstücke.
- **Stufe 3 – kompakte Topologie** (offen): Für Thüringen nicht nötig. Für Deutschland braucht der
  Hauptthread 182 MB (Tab 492 MB), fast alles Topologie (247.000 Gleisstücke, 205.000 Knoten, 280.000
  Übergänge als Einzelobjekte, eine halbe Million Schlüssel-Strings) – dort typisierte Arrays bzw.
  Wegsuche auf dem Server.
- ✅ **Hintergrundkarte als Vektorkarte** (`frontend/src/basemap.ts`): eigener TileServer GL
  (`vtile.stadtplan-ilmenau.de`, OpenMapTiles-Schema, Stil „OSM Bright“, Deutschland; Zugriff per
  Referer-Freigabe). Der Stil wird beim Laden gedämpft (alle Farben grau und aufgehellt, Beschriftungen
  weniger), Bahnlinien, Bahnhofs- und POI-Symbole sowie Einbahnpfeile der Grundkarte entfallen – das
  Netz zeichnet das Spiel selbst. Ist der Server nicht erreichbar, nimmt das Frontend die bisherige
  entsättigte Rasterkarte.

## 11a-2. Spielwelten und Übergabebahnhöfe (Dez. 2026, Stufen 1–3 umgesetzt)

Statt eines riesigen Netzes (Lissabon – Shanghai wäre möglich, aber unrealistisch) gibt es **regionale
Spielwelten mit kuratiertem Netz**. Deutschland bleibt eine Welt (nicht weiter aufteilen); weitere Welten
(z. B. Alpen, Benelux) nach demselben Muster.

- **Nur Bahnhöfe der Region sind spielbar.** Das heutige Rechteck (Thüringen + 20 km) lässt weit in die
  Nachbarregionen schauen und fahren – künftig gilt das Regionspolygon.
- **Rand von 15 km nur für Gleise:** Strecken, die die Grenze kreuzen, bleiben ganz (Ausschnitt mit
  `complete_ways` aus Region + Nachbarauszügen statt des an der Staatsgrenze geschnittenen Geofabrik-Auszugs –
  behebt die zerhackten Strecken z. B. an der Schweizer und tschechischen Grenze). Teilnetze ohne Anschluss ans
  Kernnetz und Stummel ohne Bahnhof am Rand fallen weg.
- **Übergabebahnhöfe** am Ende von Strecken ins Ausland bzw. in die Nachbarregion, im Spiel erkennbar:
  1. der erste Bahnhof jenseits der Grenze, wenn er im 15-km-Rand liegt (Venlo, Salzburg, Kufstein, Forbach,
     Cheb, Basel, Straßburg …); reine Haltepunkte (`railway=halt`) überspringt die Suche, solange bis zum
     Rand noch ein richtiger Bahnhof kommt (Dez. 2026: Salzburg Hbf statt Liefering, Cheb statt Pomezí,
     Schärding statt Wernstein) – sonst bleibt der Haltepunkt Übergabebahnhof;
  2. sonst ein künstlicher Übergabepunkt an der Grenze („Grenze bei …“);
  3. Strecken, die nur durchs Ausland führen und wieder in die Region zurückkommen (Singen – Schaffhausen –
     Erzingen, Zittau über Polen), haben keinen Übergabebahnhof – die Bahnhöfe dort sind nur Durchfahrt bzw.
     Betriebshalt.
- **Was ein Übergabebahnhof kann:** enden und wenden, keine Basis. Er steht für „den Rest der Welt“ als Quelle
  und Ziel: auf Nebenstrecken, Straßen- und Stadtbahnen (z. B. Straßburg – Kehl) **nur Fahrgäste**, auf
  Hauptstrecken (`usage=main`) **auch Güter und Fernverkehr**. Je Übergabebahnhof in der Weltkonfiguration
  überschreibbar. Später: Übergabe von Zügen an eine Nachbarwelt.
- **Übergang im Umlauf (Dez. 2026):** Endet ein Zuglauf an einem Übergabebahnhof und beginnt der nächste
  dort, darf er auf einem anderen Gleis und in jeder Richtung beginnen – stets vorwärts (Lok vorn, nicht
  umgedreht; `startsAtHandover`). Dafür zählt der Übergang immer **60 Spielminuten** (`handoverSeconds`,
  „Auslandsumlauf“), damit der Übergabebahnhof keine bequeme Wende ist; durchgehende Fahrgäste steigen
  dort aus (Standzeit über 15 min).
- **Weltkonfiguration** je Welt statt `REGION=`: Kerngebiet (Polygon), Rand (15 km), optionale Korridore,
  Datenquellen (GTFS nur, wo vorhanden; sonst Fahrgäste aus OSM-Gebäuden).
- **Umgesetzt (Stufe 1, Dez. 2026) – Netz und Kennzeichnung:**
  - `scripts/prepare-data.sh` mit `REGION=germany`: Kerngebiet = Grenzrelation 51477 aus dem
    Deutschland-Auszug (`data/core-germany.geojson`); Bahnobjekte aus 17 Geofabrik-Teilregionen der
    Nachbarn (AT, CH, CZ, DK, LU, BE ganz; NL-Grenzprovinzen; Elsass, Lothringen; drei westpolnische
    Woiwodschaften – zusammen ≈ 5 GB, zwischengespeichert in `data/raw/neighbors/`) werden mit Deutschland
    zusammengeführt.
  - Importer (`-core`, `-margin 15`; `-region germany` setzt beides; `internal/topology/world.go`):
    Gleise jenseits des Rands werden abgeschnitten. Von jedem Grenzübergang (Gleisabschnitt vom
    Kerngebiet nach draußen) läuft die Suche nach außen bis zum ersten Bahnhof – Gleise im Umkreis von
    200 m um dessen Haltepositionen zählen dazu, damit Durchfahrgleise nicht vorbeiführen. Dieser
    Bahnhof wird Übergabebahnhof (`net.station.kind = 'handover'`, `handover = passengers | all`; „all“,
    wenn an einer seiner Haltepositionen eine Hauptstrecke `usage=main` liegt). Kommt bis zum Rand kein
    Bahnhof, entsteht am ersten Knoten jenseits der Grenze ein künstlicher („Grenze bei <nächster
    Bahnhof>“). Alle anderen Bahnhöfe draußen entfallen; Stummel draußen ohne Übergabebahnhof und
    Teilnetze ohne Verbindung ins Kerngebiet werden abgebaut. Das Protokoll listet alle
    Übergabebahnhöfe zum Prüfen.
  - Im Spiel: violett umrandete Haltepunkte, Hinweis im Bahnhofsfenster, keine Basis (Server lehnt ab).
    Enden und Wenden geht wie an jedem Bahnhof. Fahrgäste und Güter von dort („Rest der Welt“) siehe
    Stufe 2 und 3.
  - Bekannte Grenzfälle: Strecken, die nur kurz durchs Ausland führen (Singen – Schaffhausen –
    Erzingen), bekommen an beiden Grenzen einen Übergabebahnhof (Thayngen bzw. Trasadingen); die
    Gleise dazwischen bleiben befahrbar. Ausnahmen je Welt (Liste in der Weltkonfiguration) folgen bei
    Bedarf.
- **Umgesetzt (Stufe 2, Dez. 2026) – Nahverkehr über die Grenze, automatisch:** Die Größe eines
  Übergabebahnhofs kommt aus den Orten jenseits der Grenze (`place=city|town|village` aus den
  Nachbarauszügen, `data/places-<region>.osm.pbf` aus `prepare-data.sh`; Einwohner aus `population`, sonst
  50.000/8.000/800 nach Ortsart). Jeder Ort außerhalb des Kerngebiets zählt für den nächsten
  Übergabebahnhof derselben Verkehrsart (Bahn bis 60 km, Abfall e^(−km/15); Straßenbahn bis 10 km,
  e^(−km/3)), bei fast gleichem Abstand (2 km) für den mit Güter- und Fernverkehr (Salzburg Hbf statt der
  S-Bahn-Station). 30 % der gewichteten Einwohner gelten als Einwohner des Bahnhofs, dazu 0,5
  Arbeitsplätze und 0,05 Freizeit je Einwohner; daraus Größe und Größenklasse wie im Inland
  (`cmd/importer/handover.go`). Probeimport: Basel Bad Bf, Straßburg, Salzburg, Zevenaar, Welkenraedt,
  Stettin Klasse 1; kleine Grenzorte (Vojtanov, Plesná, Dolní Poustevna) Klasse 6–7. Keine Liste von
  Hand – das Verfahren gilt für jede Welt.
- **Umgesetzt (Stufe 3, Dez. 2026) – Korridore für Fern- und Güterverkehr:** Fernziele hinter der Grenze
  (Skandinavien hinter Padborg, Rotterdam hinter Zevenaar, Italien über Gotthard und Brenner, Wien,
  Prag …) stehen in der Weltkonfiguration `internal/world/corridors.go` (15 Korridore für Deutschland,
  Werte geschätzt). Ein Korridor hängt per Koordinate am nächsten Übergabebahnhof für alles (höchstens
  15 km; fehlt er nach einem Import, steht das im Log) und hat:
  - **Fahrgäste/Tag:** zusätzliche Nachfrage (Freizeitzweck) zwischen dem Übergabebahnhof und den
    Fernverkehrsbahnhöfen der Welt, verteilt nach Größe und Fernverkehrsfaktor der Entfernung vom
    Hinterland, große Knoten mit Zuschlag (`internal/traffic/corridor.go`). Hin und zurück je die Hälfte.
    Eigener Tagesgang rund um die Uhr (`corridorProfile`: leichter Bogen, nachts etwa halb so viel wie
    tagsüber, kein Wochenendfaktor) – damit lohnen auch Nachtzüge.
  - **Güter:** Jeder Übergabebahnhof für alles mit Güternetz ist ein Güter-Übergabepunkt
    („Übergabe …“, Empfang und Versand bis `GatewayMax` = 10 Wagen am Tag, 100 km Lauf draußen). Mit
    Korridor gilt dessen Menge (Wagen/Tag), Lauflänge draußen und Güterauswahl, und Transit zwischen
    zwei Korridoren durch die Welt ist möglich (`cmd/server/corridors.go`).
  - Die 13 von Hand gesetzten Übergabepunkte in Thüringen (`internal/freight/nodes.go`) sind entfallen;
    dort stehen nur noch die Güterknoten im Inland.
- **Betrieb (Vorschlag, noch nicht entschieden):** ein Server-Image, je Welt ein eigener Container (Prozess)
  mit eigener Datenbank in einem gemeinsamen PostgreSQL; davor ein Reverse-Proxy (Subdomain je Welt). Welten im
  selben Prozess müssten jede Abfrage, jeden Takt-Durchlauf und alle Caches um eine Welt erweitern.

## 11b. Aufräumen und Vereinheitlichen (Dezember 2026)

Bestandsaufnahme: rund 22.700 Zeilen Go, 6.900 Zeilen TypeScript, 4.300 Zeilen Tests. Vorgehen in Schritten,
das Verhalten bleibt gleich (Tests sichern es ab).

- ✅ **Schritt 1 – gemeinsame Hilfsfunktionen:**
  - Entfernungen überall über `internal/geo` (`geo.Meters`); vorher vier eigene Haversine-Varianten.
  - Union-Find als ein Paket `internal/uf` (Regel „a unter b“ oder „kleinere Wurzel gewinnt“, damit
    Netznummern gleich bleiben); vorher fünf eigene Umsetzungen.
  - `Route.remap`: neue Schritte und alle Positionsangaben (Halte, beliebiges Gleis, Durchfahrten,
    Betriebshalte) an einer Stelle umgerechnet – vorher musste jedes neue Feld an mehreren Stellen
    nachgetragen werden.
  - Kreuzungs-Cache (`canPass`) nach Importstand und Bereichsnummer statt Zeiger (wuchs mit jedem Import).
  - Frontend: `format.ts` (esc, Geld, Zahlen, km, Restzeit) und `geo.ts` (Entfernung, Punkt entlang einer
    Linie) statt Kopien in mehreren Dateien; `colors.ts` als Farbpalette für Kartenebenen und Legenden.
  - **Geld überall in ganzen Euro** (vorher zeigte die Statusleiste Cent, Statistik und Finanzen nicht).
- ✅ **Schritt 2 – `main.ts` aufteilen** (3.480 → 2.500 Zeilen, Verhalten per Rauchtest verglichen):
  - ✅ `app.ts`: gemeinsamer Kontext (Karte, Gleisnetz, Overlay, Waren, `setData`, `render` …), damit die
    Module main.ts nicht importieren müssen.
  - ✅ `freight-ui.ts` (Warenfilter, Kunden-Popup, Güterströme), `catalog-ui.ts` (Fahrzeugkatalog,
    Bildleisten, Antriebs- und Richtungssymbole, Katalogfilter), `map-layers.ts` (alle Kartenebenen),
    `route-edit.ts` (Zuglauf bearbeiten, Betriebshalte, Treffertest auf dem Fahrweg).
  - ✅ `actions.ts`: zentrale Ereignisverteilung statt `bindPanel` – Handler einmal beim Start registriert
    (Klick, Eingabe, Auswahl, Absenden), ein Listener je Wurzel (Panel, Fenster); nach dem Neuzeichnen wird
    nur noch gebunden, was nicht nach oben durchreicht (`toggle`, `mouseenter`).
  - ✅ `dialogHead()` für alle Fensterköpfe (vorher acht Kopien), Stil gilt auch außerhalb des Seitenfensters.
  - ✅ `popups.ts`: gemeinsame Vorlage `openPopup()` (Knöpfe `data-popup-…` schließen das Popup und lösen
    die Aktion aus, „Güterströme“ immer gebunden), Bahnhofsinfo (Nachfrage, Veranstaltungen, Basis-Angebot)
    und Fahrgäste/Wartende nach Ziel. Das Zug-Popup (Live-Daten) bleibt in main.ts, nutzt aber die Vorlage.
  - Verworfen: eine gemeinsame Klasse für Kartenfenster – Bildfahrplan (eigener Editor), Nachrichten
    (einklappbar) und Güterströme teilen kaum mehr als Anlegen und Ein-/Ausblenden.
- ✅ **Schritt 3 – Server-Handler** (`cmd/server`):
  - `fleet.go` (1.360 Zeilen) nach Themen aufgeteilt: `player.go` (Anmelden, Katalog, eigener Stand,
    Kontoauszug), `stations.go`, `bases.go`, `vehicles.go`, `runs.go` (Losschicken, Live-Karte, Entstören,
    Trassenplanung beim Start), `dev.go`; `registerFleetAPI` ruft nur noch die Teil-Registrierungen auf.
  - `httpx.go`: alle HTTP-Helfer an einer Stelle (JSON, Fehler, Transaktion, angemeldeter Spieler) und neu
    `withPlayer` (Handler nur für Angemeldete – ersetzt 32× „requirePlayer + return“), `pathID` (15×),
    `ownVehicle` (Fahrzeug des Spielers, sonst „nicht gefunden“) und `devMode`.
  - Gesamtumfang bleibt etwa gleich (die Aufteilung kostet Kopfzeilen), die Handler sind aber nach Thema
    auffindbar und ohne Wiederholungen.
- ✅ **Schritt 4 – Tests und Inspektor:**
  - Vitest (`npm test` im Frontend): kleines Testnetz (`testnet.ts`: freie Strecke mit Abstellgleis,
    Bahnhofsbereich mit zwei Bahnsteiggleisen, Gleisende) und 16 Tests für Graph (Übergänge, Wenden,
    Kosten der Nebengleise, Ein-/Ausfahrt, Wege und Halte im Bereich) und Planer (Weichenwahl, Halt- und
    Gleiswahl, „Gleis egal“, Wenden, Rückgängig, Neuplanen ab Position, Laden eines Zuglaufs).
  - Netz-Inspektor als zweite Seite im Vite-Build (`/play/inspector/`, TypeScript): nutzt Grundkarte,
    `esc` und MapLibre des Spiels – die Kopie `basemap.js` und MapLibre vom CDN entfallen. Die alte Adresse
    `/inspector/` leitet weiter. Seine Farben bleiben bewusst kräftiger als im Spiel (Diagnosewerkzeug).

## 11c. Leistung des Spielservers (3. 12. 2026)

Gemessen mit `pg_stat_statements` (jetzt im Datenbank-Container eingeschaltet) und einem CPU-Profil des
Servers (`net/http/pprof`, nur mit DEV_MODE auf Port 6060 im Docker-Netz:
`docker compose run --rm go go tool pprof -top http://server:6060/debug/pprof/profile?seconds=30`).

| | vorher | nachher |
|---|---|---|
| Spielserver (CPU) | 94–120 % | 20–40 % |
| Datenbank (CPU) | 45–82 % | 8–19 % (Spitzen ~35 %) |
| Server-CPU-Sekunden je Minute | 53,5 | ~20 |

- **Takttrassen-Belegungen zwischengespeichert** (`reservationOcc`): Eine Reservierung ändert sich nicht – ihre
  Belegungen wurden aber bei jedem Durchlauf (alle 2 s) von drei Stellen neu gerechnet (ein Drittel der CPU).
- **Takttrassen ohne Profil laden** (`OpenReservations`, Profile nur für noch nicht zwischengespeicherte);
  zur Taktplanung nur Schlüssel, Status und Ankunft (`ReservationSlots`, neue Spalte `reservation.arr`) statt
  aller 2.300 Trassen samt 16 MB JSON. Profile als rohe Bytes einlesen (als `json.RawMessage` prüfte pgx jedes Mal das JSON).
- **Offene Halte** nur unter den Fahrten der letzten 12 Stunden suchen (Index `run_departed`) statt in allen 45.000.
- Weitere Indizes: Buchungen je Fahrt, Umsatz je Spieler und Art, letzte Ankunft je Fahrzeug, Fahrgäste je
  Spieler (nur Index); Umlauf-Protokoll per `LATERAL … LIMIT 8` statt Fensterfunktion über alle Einträge.
- **Gefahrene Fahrten werden gelöscht** (`store.PurgeRuns`, etwa jede Minute bis zu 2.000): sobald dasselbe
  Fahrzeug eine weitere Fahrt beendet hat („der nächste Umlauf ist gelaufen“), die Fahrt vollständig
  abgerechnet ist, mindestens 10 Minuten zurückliegt und an keinem offenen Sonderzug-Auftrag hängt. Die letzte
  Fahrt je Fahrzeug bleibt (aus ihr folgt, an welchem Zugende die Lok steht). Was daraus gezählt wurde, steht
  vorher statistisch fest: Fahrten, Fahrgäste und Einnahmen insgesamt in `game.player_totals` (Freischaltungen,
  Nutzerkonto), Finanzen je Umlauf und Spielstunde in `game.stat_schedule` (beim Buchen gezählt: Fahrt, Gebühr,
  Zuschlag, Takttrasse, Erstattung, Fahrgeld/Fracht je Halt, Sonderzug-Pauschale, Entstören); Statistik je
  Zuglauf und Station wie bisher. Vorher wuchs `game.run` um ~7.500 Fahrten je Tag mit vollem Profil (500 MB).
- Offen: Der Vite-Entwicklungsserver braucht durch das Datei-Polling dauerhaft ~20 % CPU.

**Start im Browser mit ganz Deutschland** (4. 12. 2026, Firefox-Profil von railtakt.de): Bis die Karte stand,
vergingen gut 14 s – `/api/graph` (gezippt 10,8 MB) 7,1 s, die Hintergrundkarte wurde erst danach angefragt,
JSON-Parsen 0,5 s, Aufbau des Graphen im Browser 1,5 s, dazu zweimal rund 2 s Cycle Collector von Firefox.
- **Netz-Antworten vorbereitet** (`cmd/server/netjson.go`): `/api/graph` und `/api/layer/stops` werden je
  Netzstand einmal gebaut (beim Serverstart im Hintergrund), gezippt im Speicher gehalten und mit ETag
  ausgeliefert – kein Datenbankaufbau je Besucher mehr, beim nächsten Start nur `304`. Thüringen lokal:
  790 ms → 14 ms.
- **Kleiner:** Übergänge ohne Knoten-ID (kennt das Frontend über die Pfadenden), stärker gezippt
  (Thüringen 1,33 → 1,06 MB).
- **Paralleler Start:** Hintergrundkarte, Fahrzeugkatalog samt Bildern und Spielerdaten laden gleichzeitig
  mit dem Netz statt danach.
- **Graph im Browser:** Übergänge mit Zahlenschlüssel (Pfad·2 + Ende) statt Zeichenketten – weniger
  Objekte, weniger Arbeit für Speicherbereinigung und Cycle Collector.
- ✅ **Binärformat** (`cmd/server/graphbin.go`, `frontend/src/graph.ts` `decodeChunk`): Knoten, Gleisstücke
  und Übergänge als typisierte Arrays („RTG1“: Kopf, Metadaten-JSON mit Zeichenketten, Bereichen und
  Haltepositionen, dann je Spalte ein auf 8 Byte ausgerichtetes Array). Kein JSON.parse, der Graph liegt in
  flachen Arrays (Gleisstück-Index = id, Knoten über einen Platz-Index) statt Hunderttausender Objekte.
  Thüringen: 2,2 MB roh / 0,97 MB gezippt (JSON 4,4 / 1,06 MB), Aufbau 150 ms statt 373 ms ohne Parsen;
  Vergleich Binär = JSON für alle Gleisstücke und Knoten bestanden. `/api/graph.json` bleibt zum Vergleich.
- ✅ **Netz-Kacheln** (`cmd/server/nettiles.go`): Das Netz ist in Zellen von 0,5° × 0,5° geteilt. Eine Kachel
  enthält die Knoten der Zelle vollständig (alle Anschlüsse, Übergänge, Haltepositionen), die angrenzenden
  Gleisstücke und deren Endknoten jenseits der Grenze als Stummel (mit ihrer Kachel), dazu die Bahnhofsbereiche
  mit Knoten in der Zelle samt Liste ihrer Kacheln. Die Kacheln werden je Netzstand einmal gebaut und gezippt
  gehalten; `GET /api/net` liefert Netzstand und Zellgröße, `GET /api/net/{Netzstand}/{Kachel}` die Kachel
  (dauerhaft cachebar, bei altem Netzstand 404 → Seite lädt neu), `POST /api/net/lookup` einzelne Gleisstücke
  bzw. Knoten als Stummel.
  - Das Frontend lädt beim Start nur den Netzstand, dann: die Gleisstücke fahrender Züge (einzeln, ohne
    Kacheln), die Kacheln um die eigenen Basen und entlang der eigenen Zugläufe, beim Klick auf einen Halt die
    3 × 3 Kacheln darum. Stößt eine Abfrage beim Zeichnen (Fortsetzungen, Abfahrten, Bereich) auf eine noch
    fehlende Kachel, merkt der Graph sie vor (`takeMissing`); das Hauptfenster lädt sie und zeichnet neu.
    Zugspitzen fremder Züge laden nichts nach.
  - Thüringen: 28 Kacheln, zusammen 2,6 MB (gezippt 1,16 MB; etwas mehr als ein Block wegen der Stummel);
    Testspieler mit zwei Zugläufen Erfurt–Saalfeld: 9 Kacheln, rund 460 kB. Vergleich alle Kacheln = ganzer
    Block (30.810 Gleisstücke, 26.367 Knoten, 5.005 Halte) bestanden.
  - Für ganz Deutschland heißt das: Der Start hängt nicht mehr an der Netzgröße, sondern an dem, was ein
    Spieler betreibt. Gleise und Haltepunkte auf der Karte kommen wie bisher als Vektorkacheln.
- Offen: Graph in einem Web Worker aufbauen (bei Kacheln vermutlich unnötig).
- **Schwache Rechner** (5. 12. 2026, Chromium mit CPU-Drosselung gegen railtakt.de, ohne GPU – absolute
  Zeiten daher zu hoch): Spiel bereit nach 10 s (1×), 28 s (4×), 46–53 s (6×). Allein das Netz
  (36,9 MB JSON, 247.000 Pfade, 205.000 Knoten, 280.000 Übergänge): JSON.parse 0,7 / 2,8 / 5,2 s, Aufbau
  der Maps 1,1 / 4,9 / 10,2 s; JS-Heap rund 240 MB. Bei 6× sind das 15 von 46 s – lohnt also für schwache
  Rechner (Typed Arrays bzw. Netz-Kacheln).
- **Ruckelnde Animation** (19. 12. 2026, Firefox-Profil von railtakt.de, 70 s): Hauptthread zu 82 %
  belegt, davon 42 % `JSON.parse`. `/api/runs` kam 35-mal mit je 4,6 MB (162 MB), weil jede Änderung
  irgendwo im Netz – Start, Ankunft, neue Ankunftszeit – und jede Fahrt eines älteren Netzstands alle
  Fahrten samt Profil neu laden ließ; dazu alle 10 s ein voller Abgleich und jedes Mal die Ladestellen.
  - ✅ **Einzeln nachladen:** `/api/runs?ids=…` nur für neue und neu geplante Fahrten; nicht gelieferte
    merkt sich der Browser. Voller Abgleich nur noch alle 5 min.
  - ✅ **Push-Kanal** (Server-Sent Events, `cmd/server/events.go`, `frontend/src/events.ts`): Der Server
    ermittelt alle 2 s einmal für alle Browser den Stand der Fahrten und der Wartenden und schickt nur
    die Änderungen; dazu an den Spieler den Hinweis „Kontostand geändert“ bzw. „neue Nachricht“, worauf
    der Browser `/api/me` bzw. `/api/news` lädt. SSE statt Websocket, weil nur der Server sendet: einfaches
    HTTP durch nginx, gzip über die ganze Verbindung, der Browser verbindet sich selbst neu. Ohne
    Verbindung fragt der Browser wie früher ab. Lokal mit fahrenden Zügen ~3,6 KB/s statt gut 9 KB/s.

## 11d. Versionen, Neuigkeiten und ruhende Umläufe (6. 12. 2026)

**Spielversion** ✅ nach Datum: `JJJJ.MM.N` (N-te Auslieferung im Monat, z. B. 2026.12.1). Wir liefern
laufend aus, große Versionssprünge passen nicht. Quelle ist `internal/release/notes.go`, neueste zuerst;
ein Test prüft Format, Datum, Reihenfolge und Eindeutigkeit.

**Neuigkeiten (Release Notes)** ✅ Jede Auslieferung mit Änderungen, die Spieler bemerken, bekommt einen
Eintrag – in Spielersprache, mit Punkten der Art *neu*, *geändert*, *behoben*. Rein technische Änderungen
brauchen keinen. Öffentlich auf `/neuigkeiten.html` (aus `GET /api/releases`).

**Zuletzt gesehene Version** ✅ `game.player.seen_release`. `GET /api/me` liefert die Einträge seitdem; beim
Besuch zeigt das Spiel sie einmal im Seitenfenster, „Verstanden“ setzt die Version (`POST
/api/releases/seen`). Neue Spieler beginnen mit der aktuellen Version (keine Historie zum Start).

**Ruhende Umläufe** ✅ Das Spiel deaktiviert Umläufe, ohne dass es den Spieler etwas kostet
(`game.schedule.suspended`, getrennt vom Anhalten durch den Spieler):

- *Inaktiv:* kein Besuch seit 14 Tagen (`game.player.last_seen_at`, nachgeführt mit `/api/me`, höchstens
  stündlich). Sonst blockieren verlassene Umläufe mit ihren Takttrassen Strecken für alle anderen.
- *Netz:* ein Zuglauf des Umlaufs lässt sich im aktuellen Netz nicht fahren (`route.status = review`,
  meist nach einem OSM-Import). Der Spieler bekommt eine Nachricht.
- Wirkung: keine neuen Abfahrten (fahrende Züge beenden ihren Zuglauf), reservierte Takttrassen werden
  freigegeben und erstattet, die Zugläufe zählen nicht für die Nachfrage (nur solche, die ausschließlich in
  ruhenden Umläufen fahren). Laufende Fixkosten gibt es nicht – Kosten fallen nur je Fahrt an.
- Wecken: „Wieder aktivieren“ im Reiter Takt bzw. „Alle prüfen und aktivieren“ beim Besuch. Vorher prüft
  der Server, ob alle Zugläufe zum Netz passen und der Umlauf sich planen lässt. Inzwischen von anderen
  belegte Trassen sind gewollt: Dann verschiebt der Spieler den Takt oder plant um.
- Prüfung alle 30 s in der Wirtschaftsschleife (`cmd/server/suspend.go`).

**Idee: Welt auf Zeit (Saisons)** – noch nicht akut, solange wenige spielen. Statt eines Ewigkeitsspiels
die Welt in größeren Abständen (z. B. vierteljährlich oder halbjährlich) zurücksetzen.

- Dafür: gleiche Chancen für neue Spieler, Balancing-Änderungen ohne Altlasten, verlassene Strecken lösen
  sich von selbst.
- Dagegen: Das Spiel lebt von Planungsarbeit (Zugläufe, Taktplaner, Bildfahrplan). Ein Reset wirft genau
  die weg und schreckt die ab, die am meisten investieren.
- Mittelwege: (a) *Saisons mit Vorlagen* – Geld, Züge, Basen und Trassen werden zurückgesetzt, Zugläufe,
  Umläufe und Fahrpläne bleiben als Vorlagen und lassen sich mit neuem Geld wieder aufbauen; Rangliste und
  Erfolge je Saison. (b) *Parallele Welten* – je Zeitraum eine neue Welt, die alte läuft weiter oder wird
  eingefroren; mehr Betriebsaufwand, verteilt die Spieler.
- Erst entscheiden, wenn klar ist, ob ruhende Umläufe das Problem der blockierten Strecken schon lösen.

## 11e. Größenklassen außerhalb Thüringens und U-Bahn (7. 12. 2026)

**Größenklassen.** Auf dem Deutschland-Server waren große Knoten absurd klein (München Hbf Klasse 6,
Nürnberg Hbf 5). Ursachen: 482 U-Bahnhöfe ohne Halteposition im Netz nahmen den Bahnhöfen das Umland weg,
und große Knoten sind in OSM in Teilstationen zerlegt (München Hbf: Haupthalle, „Gleis 27-36“, S-Bahn
„Hauptbahnhof (tief)“). Lösung in drei Stufen (`internal/demand/groups.go`):

1. Stationen ohne Halteposition bekommen keine Gebäude.
2. *Bahnhofsgruppen:* Stationen derselben Verkehrsart bis 400 m Abstand, die einen Bahnhofsbereich teilen
   oder gleich heißen (Kennwörter des einen Namens alle im anderen), rechnen die Klasse aus der Summe.
   Einwohner und Arbeitsplätze behält jede Station – das Fahrgastmodell zählt sie nicht doppelt.
3. Die DB-Preisklasse ist Untergrenze: höchstens eine Klasse kleiner.

In Thüringen ändern sich 42 von 1.786 Stationen (Leipzig Hbf, Nordhausen, Naumburg …), keine liegt mehr
zwei Klassen unter der DB-Preisklasse.

**U-Bahn als Verkehrsart** (`subway`, Freischaltung „U-Bahn“, 60.000 €, setzt Elektrozüge voraus):

- *Import:* `railway=subway` (Filter in `prepare-data.sh`). U-Bahn-Gleise mit Fahrdraht und ohne
  Stromschiene sind Stadtbahn-Tunnel (Frankfurt, Hannover, Köln, Stuttgart) und werden `light_rail`.
  U-Bahnhöfe (`station=subway`, `subway=yes`) bekommen die Verkehrsart `subway`, liegen sie an einem
  Stadtbahngleis, die des Gleises.
- *Stromschiene:* eigenes Stromsystem je Lage (`electrified:rail` = top/side/bottom) und Spannungsklasse
  (750 V, 1200 V), z. B. `rail_bottom_750`. Unbekannte Lage passt zu jeder. Gilt auch für die S-Bahnen
  Berlin (750 V, von unten) und Hamburg (1200 V, seitlich; mit 15 kV Fahrdraht gemischt).
- *Profil* (`internal/network/profile.go`): zulässige Fahrzeugbreite – Kleinprofil 2,30 m, Großprofil
  2,65 m, Hamburg 2,60 m, München/Nürnberg 2,90 m. Quelle: `loading_gauge`, sonst Betreiber, sonst das
  übrige zusammenhängende U-Bahn-Netz, wenn es nur an ein Profil grenzt. Mit dem Deutschland-Auszug haben
  so 99,9 % der U-Bahn-Gleise ein Profil. Jeder Zug fährt, wo Spurweite, Stromschiene und Profil passen.
- *Regeln:* Trassengebühr und Stationsentgelt wie Straßenbahn, Blockabstand wie Eisenbahn, Takt
  5 min–8 h, Züge bis 125 m, Haltezeit 25 s. Keine U-Bahn als erste Basis (kein Einsteigerzug).
- *Nachfrage:* Einzugsgebiet 600 m (Freizeit 400 m), eigene Klassenschwellen – vorläufig aus den
  Straßenbahn-Schwellen hochgerechnet, nach dem ersten Import mit Daten kalibrieren. Wege bis 30 km.
- *Fahrzeuge:* C2 (München), G1 (Nürnberg), J und JK (Berlin), DT5 (Hamburg), MF 19 (Paris, mit
  seitlichem Stromabnehmer – passt nach Hamburg). S-Bahnen BR 481/483 (Berlin) und BR 474/490 (Hamburg)
  unter „Elektrozüge“. Paris MP 14 (Gummireifen) und London 2024 Stock (kleines Profil, 630 V Vierschiene)
  passen in kein deutsches Netz und fehlen deshalb.

## 11f. Mehrsprachigkeit ✅ (18. 12. 2026)

**Sprachen.** Zunächst Deutsch (Deutschland, `de`) und Englisch (Vereinigtes Königreich, `en-GB`).
Deutsch ist die Quellsprache: Texte entstehen auf Deutsch, die Übersetzung zieht nach. Weitere Sprachen
(Französisch, Italienisch, Spanisch, Polnisch, Portugiesisch) sind vorgesehen, aber zurückgestellt –
jede Sprache verdoppelt den Pflegeaufwand bei Hilfe und Release-Notes.

**Übersetzung durch KI.** Die englische Fassung übersetzt die KI, ein Muttersprachler hat sie nicht
geprüft. Darauf weist das Spiel in jeder übersetzten Sprache hin (Fußzeile der Seiten, Sprachwahl). Anrede
wie im Deutschen vertraut (Englisch kennt den Unterschied ohnehin nicht).

**Was nicht übersetzt wird.**

- *Eigennamen:* Bahnhofs- und Ortsnamen kommen immer aus dem OSM-Attribut `name` (nie `name:de`,
  `name:en`), so steht überall der vor Ort gültige Name. Ebenso nicht übersetzt: Namen, die Spieler
  vergeben (Firma, Zugläufe, Umläufe, Züge), Fahrzeug-Typbezeichnungen (Desiro HC, TRAXX, BR 481), Marken
  (ICE, S-Bahn als Name eines Netzes), Bahnen und Spitznamen als Eigennamen (Bäderbahn Molli,
  Zugspitzbahn, Ferkeltaxi, Donnerbüchse) und „Hbf“ als Teil eines Bahnhofsnamens. Beschreibende Zusätze
  in Fahrzeugnamen werden übersetzt („Doppelstock-Steuerwagen“ → „Double-deck driving trailer“).
- *Bestehende Zugnamen:* Ein Zug bekommt beim Kauf und beim Umbau den Typnamen in der Spielsprache und
  behält ihn danach (er gehört zum Zug wie ein vom Spieler vergebener Name); vor der Einführung gekaufte
  Züge heißen weiter deutsch.
- *Rechtliche Seiten:* Impressum und Datenschutzerklärung bleiben auf Deutsch rechtsverbindlich. Die
  wesentlichen Aussagen der Datenschutzerklärung (Verantwortlicher, welche Daten, wozu, Rechtsgrundlage,
  Speicherdauer, Empfänger, Rechte der Betroffenen, Beschwerderecht) gibt es zusätzlich als übersetzte
  Zusammenfassung – mit dem Hinweis vorn, dass nur die deutsche Fassung verbindlich ist, und Verweis
  darauf.

**Fachbegriffe.** Deutsche Gattungen werden durch das britische Gegenstück ersetzt, wo es eins gibt;
Spielbegriffe wie Takt und Umlauf werden übersetzt. Verbindliches Glossar (Englisch, UK):

| Deutsch | Englisch (UK) |
|---|---|
| Regionalbahn (RB) | stopping service |
| Regionalexpress (RE) | semi-fast service |
| Takt, Taktfahrplan | interval, clock-face timetable |
| Umlauf | diagram |
| Zuglauf | route |
| Trasse, Takttrasse | path, interval path |
| Trassengebühr / Stationsentgelt | track access charge / station access charge |
| Basis | depot |
| Bahnhofsbereich | station area |
| Bildfahrplan | time-distance graph |
| Planungsansicht, Live-Ansicht | planning view, live view |
| Abschnitt (Bildfahrplan) | section |
| Block, Blockabschnitt; Abschnitt (Trassenbuchung) | block, block section; section |
| Aufenthalt (vor einem Zuglauf) | layover |
| Wartung, Wartungsfenster | servicing, servicing window |
| Schwebebahn, Träger | suspended railway, girder |
| Kaiserwagen (Eigenname) | Kaiserwagen |
| Fährhafen, Fähre, Insel | ferry port, ferry, island |
| Kreuzfahrtschiff, Kreuzfahrtterminal | cruise ship, cruise terminal |
| Fernfähre (ins Ausland), Abfahrt je Schiff | international ferry, sailing |
| Flügelzug, Flügeln/Vereinigen | portion working, dividing/joining |
| Freischaltung | unlock |
| Fahrzeug, Zug | vehicle, train |
| Stellplatz | stabling slot |
| Betriebshalt | operational stop |
| Gleis am Bahnsteig („Gl. 3“) | platform („Pl. 3“) |
| Sonderzug, Pauschale | special train, flat fee |
| Kundenzufriedenheit | customer satisfaction |
| Entstören | clear the fault |
| Meldungsleiste | message bar |
| Trassenkonflikt, Konfliktzuschlag, Frist | path conflict, conflict surcharge, deadline |
| Startminute | start minute |
| Spielzeit, Spieluhr, echte Zeit | game time, game clock, real time |
| Übergabebahnhof / Übergabepunkt (Güter) | exchange station / exchange point |
| Umschlagplatz, Umladestelle | transhipment point, transfer point |
| Gleisanschluss | siding |
| Steuerwagen, Mittelwagen, Triebkopf | driving trailer, intermediate car, power car |
| Kopfteil, Mittelteil, Endteil (Gelenkfahrzeug) | front section, middle section, end section |
| n-teilig, Ein-/Zweirichtung | n-section, unidirectional/bidirectional |
| Doppeltraktion, Wendezug | in multiple, push-pull |
| E-Lok, Diesellok, Zweikraftlok, Mehrsystem | electric loco, diesel loco, bi-mode loco, multi-system |
| Meterspur, Schmalspur | metre gauge, narrow gauge |
| Welt, Weltauswahl | world, world choice |
| Stationskategorie | station category |
| Zuschauer, zuschauen | spectator, watch |
| Rangliste | leaderboard |
| Personenkilometer | passenger-kilometres |

Neue Fachbegriffe kommen in diese Tabelle, bevor sie übersetzt werden.

**Sprachwahl.** Beim ersten Besuch gilt die Browsersprache, bei einer nicht angebotenen Sprache
Englisch. Umschalter im Nutzerkonto und auf der Anmeldeseite (später auch auf der Startseite).
Angemeldete Spieler: gespeichert in `game.player.lang` (gilt auf allen Geräten), sonst im Browser.
Bestehende Spieler bekamen bei der Einführung Deutsch – sie haben auf Deutsch angefangen. Eine Sprache
wird erst angeboten und aus der Browsersprache gewählt, wenn sie fertig übersetzt ist (`ready` in
`frontend/src/i18n/index.ts`); bis dahin nur im Entwicklungsmodus wählbar. Englisch ist seit Stufe 4
fertig.

**Adressen.** Jede Sprache hat eigene Adressen für die statischen Seiten: Deutsch bleibt unter den
bisherigen (`/`, `/hilfe.html`, `/neuigkeiten.html`), Englisch unter `/en/` (`/en/`, `/en/help.html`,
`/en/news.html`, `/en/privacy.html`), verknüpft über `hreflang`. Das Spiel selbst (`/play/`) richtet
sich nach der gespeicherten Sprache.

**Umsetzung.**

- *Frontend:* kleine eigene Funktion `t(schlüssel, parameter)`; Deutsch ist das Hauptwörterbuch, die
  übrigen müssen dieselben Schlüssel haben (Typprüfung schlägt sonst fehl). Texte mit Eigennamen sind
  Vorlagen mit Platzhaltern, nie zusammengesetzt. Mehrzahl über `Intl.PluralRules`, Zahlen, Datum und Geld
  über `Intl` mit der gewählten Sprache (Spielwährung bleibt €, Uhrzeit 24 Stunden).
- *Server:* sendet keine fertigen Sätze mehr, sondern Codes mit Parametern (Fehler, Nachrichten,
  Kassenbuch, Fahrtprotokoll). Neue Einträge in `game.news`, `game.ledger`, `game.schedule_log` speichern
  Schlüssel und Parameter; alte behalten ihren deutschen Text als Rückfall. Freischaltungen (`ul.<id>`),
  Güter (`good.<id>`) und Arten der Ladestellen (`fcat.<id>`) übersetzt das Frontend über ihre ID.
- *Fahrzeugkatalog:* englische Namen im Go-Katalog (`internal/game/names_en.go`: Tabellen je Fahrzeug,
  Vorlage und Gelenkfahrzeug-Familie, Teil-Zusätze und „n-section“ erzeugt), als `name_en` an das Frontend;
  der Server braucht sie selbst für die Zugnamen beim Kauf und Umbau (`game.TrainName(ids, lang)`). Ein
  Test verlangt, dass kein englischer Katalogname deutsche Wörter enthält.
- *Erzeugte Namen:* „Übergabe ‹Bahnhof›“ (Güter-Übergabepunkt) und „Betriebshalt ‹Bereich›“ setzt der
  Server aus Eigennamen zusammen und verwendet sie an vielen Stellen; das Frontend ersetzt beim Einlesen
  nur den Zusatz (`serverName` in `frontend/src/format.ts`, Vorlagen `name.handover`, `name.opHalt*`).
- *Hilfe:* je Sprache eine Datei (`web/hilfe.html`, `web/en/help.html`) mit denselben Ankern. Hinter
  jeder Überschrift mit Kennung vermerkt die Übersetzung den Stand der deutschen Quelle
  (`<!-- de:‹id›:‹Prüfsumme› -->`); `TestHelpTranslationsInSync` (`cmd/server/helpsync_test.go`) meldet
  geänderte deutsche Abschnitte und fehlende Anker. Nach dem Nachziehen der Übersetzung setzt
  `HELP_SYNC=1 go test ./cmd/server -run HelpTranslations` die Vermerke neu.
- *Release-Notes:* Einträge zweisprachig in `internal/release/notes.go` (`TitleEn`, englischer Text als
  drittes Feld jedes Punkts; ein Test verlangt beide). Spiel und Neuigkeiten-Seiten (`web/news.js`, für
  `/neuigkeiten.html` und `/en/news.html`) zeigen die Sprache der Seite bzw. des Spielers.
- Der Netz-Inspektor (Entwicklerwerkzeug) bleibt deutsch.

**Stufen:** (1) ✅ `t()`, Sprachwahl, `player.lang`, Formatierung über `Intl`, Test auf vollständige
Schlüssel und gleiche Platzhalter; (2) ✅ Spieloberfläche Deutsch/Englisch (alle Texte des Frontends samt
fester Texte der Spielseite im Wörterbuch; vom Server gelieferte Namen und Meldungen bleiben bis Stufe 3
deutsch); (3) ✅ Server auf Codes (Paket `internal/msg`): Fehler, Kontoauszug, Fahrtprotokoll,
Nachrichten und Ereignisse, Prüfergebnisse und Hinweise zu Zugläufen, Nachbau nach dem Neuimport,
Statistik-Hinweise, Kundenzufriedenheit, Anmeldefehler, Sonderzug-Besteller, Freischaltungen über ihre
ID; alte Einträge behalten ihren deutschen Text; (4) ✅ Startseite, Hilfe, Neuigkeiten, Release-Notes,
Datenschutz-Zusammenfassung auf Englisch, Fahrzeugkatalog, Güter, Ladestellen und erzeugte Namen
übersetzt, Englisch freigeschaltet (Version 2026.12.11).

## 11g. Schwebebahn ✅ (18. 12. 2026)

Wunsch: die Wuppertaler Schwebebahn mit Fahrgastzügen planen – mit den heutigen Fahrzeugen und dem
historischen Kaiserwagen, die **nur in Wuppertal** fahren (hängende Einschienenbahn, 750 V Gleichstrom),
nicht auf jeder Einschienenbahn. Dazu die übrigen hängenden Bahnen Deutschlands mit eigenen Fahrzeugen.

- *Import:* `railway=monorail` (Filter in `prepare-data.sh`), als Gleis aber nur mit `monorail=hanging`
  – Gummireifen- (Frankfurt SkyLine), Magnet- und Freizeitparkbahnen bleiben draußen. Gleisart
  `monorail`, Verkehrsart `monorail`; Halte mit `station=monorail` oder `monorail=yes`.
- *System statt Profil* (`Path.Profile`, `network.HangingSystemFromTags`): Wuppertal (System Langen) nur
  bei `electrified=rail`, `voltage=750`, `frequency=0`; H-Bahn (Siemens SIPEM, Dortmund und Düsseldorf)
  am Namen „H-Bahn“/„SkyTrain“ – in OSM ohne Spannung; Dresden am Betreiber. Gleise ohne Angaben
  (Betriebshof Vohwinkel) übernehmen das System ihres zusammenhängenden Netzes wie beim U-Bahn-Profil.
  Ohne erkennbares System fährt dort nichts (anders als „unbekannt = erlaubt“ sonst) – Auffälligkeit
  `monorail_system_unknown` im Inspektor, übernommene Systeme als `monorail_system_inferred`.
- *Fahrzeuge* (`UnitType.Hanging`, Daten nach Wikipedia): Wuppertal Generation 15 (24 m, 45 + 130,
  65 km/h, ETCS), GTW 72 (Nostalgie, 48 + 156) – beide dreiteilige Gelenktriebwagen aus dem
  Baukasten (Kopf-, Mittel-, Endteil mit Führerstand); Kaiserwagen (Museum, braucht „Historische Züge“): Triebwagen 5 mit Führerstand nur vorn
  und Beiwagen 22, zwei gekuppelte Fahrzeuge (Vorlage „Kaiserwagen“); H-Bahn Dortmund (Kabine 9,2 m,
  16 + 29) und SkyTrain Düsseldorf (Kabine 15 + 32, zwei gekuppelt als Vorlage „2 Kabinen“);
  Bergschwebebahn Dresden (Seilzug, als Triebwagen mit 9 km/h, Plätze geschätzt).
  Strom und ETCS gehören zum System: Auf Schwebebahngleisen prüft das Spiel nur das System.
- *Regeln:* Freischaltung „Schwebebahn“ (30.000 €, setzt Elektrozüge voraus), keine erste Basis.
  Gebühren, Nachfrage (Einzugsgebiet 500 m, Klassenschwellen und Wege wie Straßenbahn), Instandhaltung
  wie U-Bahn; Block wie Eisenbahn, Takt 5 min–8 h, Züge bis 30 m, Haltezeit 25 s.
- *Karte:* Die Fahrzeuge hängen unter dem Träger – das Zug-Overlay zeichnet über jedem
  Schwebebahnfahrzeug den Träger entlang des Gleises nach (nur dort, alle anderen Züge liegen über den
  Gleisen).
- *Offen:* Einbahngleise (`oneway=yes` in Wuppertal) wertet das Routing nicht aus; der Spieler wählt das
  Richtungsgleis selbst.

## 11h. Fährhäfen und Kreuzfahrt ✅ (19. 12. 2026)

Wunsch: Bahnhöfe am Schiff – Norddeich Mole, Emden Außenhafen, Warnemünde – haben viel mehr Fahrgäste,
als ihr Ort hergibt. Abgestimmt: Inselfähren automatisch aus OSM, Binnenfähren wie Busse, Kreuzfahrt als
kuratierte Liste, keine Saison, Fernfähren ins Ausland vorerst nicht.

- *Daten:* `scripts/prepare-bus.sh osm` schreibt zusätzlich `data/ferry-<REGION>.geojsonseq`:
  Fährlinien (`route=ferry` als Way), Inseln (`place=island` als Fläche) und Orte
  (`place=city/town/village/hamlet`). Paket `internal/ferry`.
- *Fährhafen* (Importer, nach den Bahnhofsgrößen): Jede bewohnte Insel sucht über das Netz der Fährlinien
  (bis 120 km je Linie, Anleger auf 300 m zusammengefasst) den nächsten Punkt am Festland mit einem
  Bahnhof (Verkehrsart Bahn) höchstens **800 m** entfernt – auch über andere Inseln (Amrum über Föhr).
  Gemessen wird der Seeweg mit Zuschlägen: **10 km je Abschnitt** (OSM-Way; im Wattenmeer verbinden die
  Fahrwasser fast alles, die durchgehende Linie Emden–Borkum soll gegen den gestückelten Weg nach
  Norddeich gewinnen) und **50 km je Umstieg** auf einer anderen Insel, zusammen höchstens 120 km.
  Fährlinien enden oft im Hafenbecken außerhalb der Inselfläche: Anleger bis 300 m vor der Küste
  gehören zur Insel. Punkte am Festland ohne Bahnhof sind Knicke der Route auf See oder Anleger ohne
  Bahn (Bensersiel) – Langeoog bekommt so keinen Fährhafen, dorthin fährt der Bus; Helgoland und
  Hiddensee auch nicht (Büsum, Cuxhaven, Stralsund: Bahnhof 1–2 km vom Anleger). Inseln mit einem
  Bahnhof im selben Gleisnetz wie das Festland (Rügen, Sylt, Fehmarn) zählen wie Festland; eine eigene
  Inselbahn (Borkum, Wangerooge) nicht. Unter **3 km** Seeweg (Reichenau – Allensbach) ist es eine
  Binnenfähre (Zubringer wie ein Bus).
- *Ergebnis (Daten Dez. 2026):* Norddeich Mole (Norderney, Juist), Dagebüll Mole (Föhr, Amrum, Hooge),
  Emden Außenhafen (Borkum), Wismar (Poel).
- *Größe:* Einwohner der Insel aus ihren Orten (`population`, sonst Stadt 50.000, Kleinstadt 4.000,
  Dorf 400 – Inselorte sind klein, Föhr kommt so auf etwa 8.000). Der Fährhafen bekommt **Einwohner + 0,5 × Inselbewohner** (der Weg über die Fähre kostet,
  nicht jede Fahrt geht mit der Bahn weiter) und **Freizeit + 4 Gäste je Einwohner × 0,4** (Gäste im
  Jahresmittel, Tagesumschlag aus An- und Abreise und Tagesgästen) – Norderney (6.000 Einwohner):
  +3.000 Einwohner, +9.600 Freizeit. Daraus ergeben sich Fahrten in beide Richtungen wie bei jedem
  Bahnhof: Inselbewohner fahren aufs Festland, Gäste kommen und fahren heim. Spalte `net.station.ferry`
  (Inselnamen), Anzeige „Fährhafen“ im Stationsfenster.
- *Binnenfähren* (Hamburger Hafenfähren, Bodensee, Flussfähren) zählen als **Zubringer wie Busse**
  (`internal/busfeed`): GTFS-Fahrten mit `route_type` 4 bzw. 1000–1299, sonst die OSM-Fährlinien. Weil
  eine Fähre selten mehr als zwei Anleger hat, genügt ihr ein abseitiger Anleger (Bus: zwei Halte).
  Fähren zu Inseln mit Fährhafen zählen dort nicht – deren Fahrgäste zählt der Fährhafen.
- *Kreuzfahrt* (`internal/network/ships.go`, kuratiert, weil OSM die Terminals kaum erfasst): Warnemünde,
  Kiel Ostseekai, Hamburg Altona/HafenCity/Steinwerder, Bremerhaven – je Terminal der Bahnhof, zu dem die
  Gäste fahren (Fernbahnhof), Gäste je Schiff (2.500–4.000) und Anläufe je Woche (1–4). Der Server hängt
  sie beim Laden als Veranstaltungsort `kreuzfahrt` an den Bahnhof, ohne neuen Import. Am Anlauftag
  wechseln die Gäste: Abreise 7–12 Uhr, Anreise 11–16 Uhr; **15 %** davon mit der Bahn
  (`traffic.CruiseShare`). Neue Spielgebiete brauchen ihre Terminals in dieser Liste (AGENTS.md).
- *Keine Saison:* Gäste und Anläufe sind Jahresmittel, das Fahrgastmodell kennt keine Jahreszeiten.
- *Fernfähren ins Ausland* (Nachtrag 19. 12. 2026, ebenfalls `ships.go`): je Linie Zielhafen, Bahnhof am
  Terminal, Fahrgäste je Schiff (300–2.000), volle Stunden der Abfahrten und Ankünfte, Fahrtage je Woche.
  Kiel (Oslo, Göteborg), Lübeck-Travemünde Skandinavienkai (Trelleborg, Malmö, Helsinki), Sassnitz
  Fährhafen (Rønne). Die meisten reisen mit Auto oder Lkw: **5 %** mit der Bahn (`traffic.FerryShare`),
  Kiel–Oslo also 100 je Schiff. Anreise 2 und 1 Stunde vor der Abfahrt (1 : 2), Weiterfahrt in der
  Stunde der Ankunft und der folgenden (2 : 1). Weil sie jeden Tag fahren, stehen sie nicht im
  Veranstaltungskalender und nicht in den Neuigkeiten, sondern als feste Zeile im Stationsfenster.
  Nicht dabei: Rostock Überseehafen (Gedser, Trelleborg; nächster Bahnhof 2,5 km jenseits der Warnow)
  und Puttgarden (Rødby; Bahnhof stillgelegt).

## 11i. Mehrere Welten auf einem Server (21. 12. 2026, Stufe 1 umgesetzt)

Auf einer PostgreSQL-Instanz laufen mehrere **Welten** nebeneinander: eine zweite Deutschland-Welt auf
demselben Netz ebenso wie eine Welt mit anderem Spielgebiet (z. B. Benelux, nach 11a-2). Jede Welt ist ein
eigener Spielserver mit **eigener Datenbank** (Schemas `net`, `custom`, `game` wie bisher) – Takt-Schleife,
Trassen, Fahrgäste und Nachrichten bleiben je Welt getrennt, am Datenmodell der Welt ändert sich nichts.

Entscheidungen (mit dem Nutzer abgestimmt):

- **Ein Spieler, eine Welt.** Wechseln heißt: Konto löschen (Basen, Züge, Zugläufe, Umläufe, Guthaben,
  Freischaltungen) und neu anmelden. Kein eigener Wechsel-Knopf.
- **Spielernamen sind weltweit eindeutig** – über alle Welten. Löschen gibt den Namen frei.
- **Eigene Subdomain je Welt** (`de.railtakt.de`); railtakt.de wird zum **Portal**: Startseite, Hilfe,
  Neuigkeiten, zentrale Anmeldung. Die Rücksprungadressen der Anmeldeanbieter bleiben auf railtakt.de –
  bei Google & Co. ändert sich nichts, und neue Welten brauchen dort keinen Eintrag. (Geprüft: Googles
  Grenze von 10 autorisierten Domains zählt die Hauptdomain, Subdomains kosten nichts; die 100-Nutzer-Grenze
  gilt nur für sensible Berechtigungen, wir fragen nur `openid`.)
- **Ablauf:** Anmelden auf dem Portal → bekannte Kennung: sofort weiter in die eigene Welt. Neue Kennung:
  **Weltauswahl** (`/welt.html`, englisch `/en/world.html`) mit Name, Spielgebiet, Spielerzahl und
  offen/geschlossen, dazu der Spielername → Konto entsteht, weiter in die Welt. `railtakt.de/play` führt in
  die zuletzt betretene Welt (Cookie `rt_world`, nur die Welt-ID), sonst in die Standardwelt.
- **Geschlossene Welten** (`WORLD_OPEN=0`) nehmen keine neuen Spieler auf; wer dort schon spielt, kommt
  weiter hinein.
- **Neuigkeiten** (Versionshinweise) gelten für alle Welten; die Nachrichten im Spiel bleiben je Welt.
  **Ranglisten** über alle Welten später – das Kontenverzeichnis kennt dafür schon Spieler und Welt.

Umsetzung:

- **Kontenverzeichnis** (eigene Datenbank, Schema `accounts`): Welten (`world`, meldet jede Welt beim Start
  selbst an), Konten (`account`: Name eindeutig, Welt, Spieler-ID dort), Anbieter-Kennungen (`identity`),
  Erstanmeldungen (`pending`) und Übergabescheine (`ticket`). Wie bisher nur Anbieter + feste Kennung,
  kein Name, keine E-Mail.
- **Übergabe** Portal → Welt: einmaliger Zufallsschein in der Adresse (`/auth/handoff?t=…`), gespeichert
  nur sein SHA-256, gültig 2 Minuten (Verknüpfen 10 Minuten), an eine Welt gebunden. Die Welt legt daraufhin
  ihre eigene Sitzung an; Sitzungen bleiben je Welt.
- **Weiteren Anbieter verknüpfen** aus der Welt heraus: Welt stellt einen Verknüpfungsschein aus → Portal
  meldet beim Anbieter an und trägt die Kennung ins Verzeichnis → Schein zurück, die Welt verknüpft sie
  auch bei sich.
- **Bestand:** Beim Start trägt die Welt ihre Spieler samt Anbieter-Kennungen ins Verzeichnis ein. Bei der
  ersten Welt sind alle Namen frei. Ist ein Name schon vergeben (nur bei einer später hinzukommenden Welt
  mit eigenem Bestand), steht ein Hinweis im Log; meldet sich der Spieler an, wählt er auf dem Portal einen
  Namen fürs Verzeichnis und kommt über seine Kennung wieder an seinen Spielstand.
- **Ohne `ACCOUNTS_DATABASE_URL`** läuft der Server wie bisher als einzelne Welt mit eigener Anmeldung –
  lokal und bis zur Umstellung in der Produktion.
- Test `TestWorldsPortalFlow` spielt Portal und Welt gegen einen nachgebauten Anbieter durch.

Stufe 2 (21. 12. 2026, umgesetzt): Betrieb – Portal und zweite Deutschland-Welt `de2` als Dienste in
`docker-compose.prod.yaml` (beide nur auf Zuruf, `de2` vorerst deaktiviert bzw. geschlossen),
`scripts/world-db.sh` legt Welt-Datenbanken an und kopiert das Netz, Anleitung in `docs/installation.md` 13.

Stufe 3 (21. 12. 2026, umgesetzt): erstes Spielgebiet außerhalb Deutschlands, **Benelux** (Welt
`benelux`, vorerst geschlossen). Entscheidungen:

- **Kartenstart je Welt** (`WORLD_START=lon,lat,zoom`, `GET /api/world/start`): Die Deutschland-Welten
  bleiben bei Erfurt (Standard ohne Angabe), Benelux startet über Antwerpen/Rotterdam (Zoom 8). Gilt nur
  beim ersten Aufruf ohne Kartenausschnitt in der Adresse.
- **Stationskategorie statt DB-Preisklasse:** Die Regeln bleiben (Fernverkehrshalt bei 1–3, großer
  Fernverkehrsknoten bei 1–2, Größenklasse höchstens eine unter der Kategorie); die Quelle hängt vom Land ab
  (`internal/world/categories.go`):
  - Deutschland: DB-Preisklasse aus OSM wie bisher (auch an deutschen Übergabebahnhöfen der Benelux-Welt).
  - Niederlande: **NS-Stationstyp** (Liste von Rijden de Treinen, CC0): megastation 1, knooppunt
    intercitystation 2, intercitystation 3, (knooppunt) sneltreinstation 4, knooppunt stoptreinstation 5,
    stoptreinstation 6, facultatief 7.
  - Belgien: **Einsteiger je Werktag** aus der Reisendenzählung der SNCB/NMBS (Oktober 2025), gepflegt für
    die 50 größten Bahnhöfe: ab 35.000 → 1 (Brüssel Nord/Zuid/Centraal, Gent-Sint-Pieters,
    Antwerpen-Centraal, Leuven), ab 15.000 → 2, ab 5.000 → 3, darunter 4. Kleinere Bahnhöfe fallen auf
    die Größenklasse zurück – sie lägen ohnehin unter der Fernverkehrsschwelle.
  - Luxemburg: von Hand, Luxembourg Gare = 1.
  Zugeordnet wird über den Namen (zweisprachige OSM-Namen je Teil, ohne Akzente) im Umkreis von 2,5 km.
- **Korridore** je Gebiet (`world.Corridors`): Benelux hat eigene an den deutschen und französischen
  Übergabebahnhöfen – Emmerich (Ruhr/Köln, Betuweroute), Kaldenkirchen, Aachen, Bad Bentheim (Berlin),
  Trier, Lille-Flandres (Paris), Lille-Europe (London), Jeumont, Thionville (Lothringen, Grenzpendler nach
  Luxemburg), Longwy. Grobe Schätzungen wie in Deutschland.
- **Schiffe** je Gebiet: Kreuzfahrt Zeebrugge, Rotterdam und Amsterdam. Fernfähren nach Großbritannien:
  Hoek van Holland Haven – Harwich (Stena Line, Tag- und Nachtfahrt), Vlaardingen – Immingham, Zeebrugge –
  Tilbury und Zeebrugge – Teesport (Frachtfähren mit wenigen Fahrgästen); Zeiten und Zahlen geschätzt.
  Hoek van Holland Haven und Vlaardingen West sind Halte der Metrolinie B (frühere Hoekse Lijn); ohne
  Bahnhof am Terminal bleiben IJmuiden (Newcastle) und Europoort (Hull). Inselfähren erkennt der Importer
  wie in Deutschland selbst; mit Anleger am Bahnhof nur Harlingen Haven (Terschelling, Vlieland) – Den
  Helder (Texel) liegt zu weit vom Bahnhof (`ferry.PortRadius`).
- **Busse und Fähren aus GTFS:** drei Quellen – Niederlande (OVapi), Belgien (alle Betriebe, data.gtfs.be),
  Luxemburg (data.public.lu). Je Feed eigener Stichtag; an einer Station zählen die Feeds zusammen.
- Das Netz trägt sein Gebiet (`net.import_meta` `region`); daran hängen Korridore und Schiffe. Die
  gepflegten Umschlagplätze (9b) gelten nur in Deutschland; in Benelux zählen die automatisch erkannten
  großen Rangierbahnhöfe.
- Sprache: Oberfläche weiter Deutsch und Englisch; Bahnhofsnamen aus OSM (in Brüssel zweisprachig).

Offen (spätere Stufen): Ranglisten über alle Welten.

## 11j. Zuschauen und Rangliste (21. 12. 2026, umgesetzt)

Wunsch: als Zuschauer in die Welten gehen, ohne Konto. Entscheidungen (mit dem Nutzer abgestimmt):

- **Einstieg:** Karte „Zuschauen“ auf der Startseite; mit Portal eine Karte je Welt (`web/watch.js` über
  `/api/portal/worlds`), auch für geschlossene Welten (deaktivierte stehen nicht im Verzeichnis). Ohne
  Portal führt sie auf `/play/`. Zuschauen heißt: die Spielseite einer Welt ohne Anmeldung.
- **Was Zuschauer sehen – wie Mitspieler:** Karte, Live-Züge (Spieler, Zuglauf, Auslastung), Verfolgen,
  Bahnhöfe mit Wartenden und Abfahrten, die Rangliste. Statt des Anmeldefelds steht ein Zuschauer-Panel
  (Erklärung, Rangliste, darunter „Mitspielen“ mit den Anmeldeknöpfen). Basis gründen wird nicht angeboten;
  alle schreibenden Schnittstellen verlangten schon vorher eine Sitzung.
- **Einnahmen privat:** Einnahmen und Trassengebühr einer Fahrt sieht nur der Besitzer – auch Mitspieler
  nicht mehr (vorher lieferten `/api/runs` und der Push-Kanal sie an alle). Der öffentliche Stand der
  Fahrten trägt keine Einnahmen; der Besitzer bekommt sie als eigenes Ereignis `revenue`.
- **Last:** höchstens **50 Zuschauer-Verbindungen** zum Push-Kanal je Welt (`eventMaxGuests`). Wer darüber
  liegt, bekommt die Karte trotzdem; die Züge fragt sein Browser dann nur alle 20 s ab.
- **Rangliste** (`/api/ranking`, öffentlich): Spieler nach **Fahrgästen der letzten sieben Spieltage**
  (`game.stat_route`), dazu Personenkilometer und beladene Güterwagen – **kein Geld**, passend zu den
  privaten Einnahmen. Die ersten zehn plus der eigene Platz; der Server rechnet sie höchstens einmal je
  Minute (Abfrage ≈ 0,3 s). Für Spieler im Reiter Statistik unter den Kacheln.
- Nicht umgesetzt: Neuigkeiten für Zuschauer, Rangliste über alle Welten.

## 12. Fahrplan der Entwicklung

| Phase | Inhalt | Status |
|---|---|---|
| 1 | OSM-Import, Netz-Inspektor | ✅ |
| 2 | Zugläufe planen, Bahnhofsbereiche | ✅ |
| 3 | Basen, Züge, Fahrten, Live-Karte | ✅ |
| 4 | Zugbildung, Draufsichten, Halt mittig am Bahnsteig | ✅ |
| 5 | Bahnhofsgröße (Einwohner, Flächennutzung, Freizeit, Preisklasse) | ✅ |
| 6 | Geld, Trassengebühr, Fahrgastmodell, Einsteiger-Ablauf | ✅ |
| 7 | Trassen und Konflikte, Störungen und Verschleiß | ✅ |
| 8 | Freischaltungen und Takt (✅), Güterverkehr: Kunden, Wagen, Gütermodell (✅), Übergabepunkte und Umschlagplätze (✅) | ✅ |
| – | Anmeldung über OAuth | ✅ 3. 12. 2026 (OSM, Google, GitHub, Discord) |
| – | Mehrsprachigkeit: Deutsch und Englisch (UK), siehe 11f | ✅ 18. 12. 2026 |
