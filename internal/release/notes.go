package release

// Notes: alle Auslieferungen, neueste zuerst. Neue Einträge oben einfügen (siehe release.go).
var Notes = []Note{
	{
		Version: "2026.12.4",
		Date:    "2026-12-12",
		Title:   "Klarere Wegwahl im Zuglauf-Planer",
		Items: []Item{
			{Changed, "Zuglauf planen: Jede Ausfahrt zeigt jetzt die Durchschnittsgeschwindigkeit bis zur nächsten Entscheidung und wie viele Weichen sie abzweigend befährt (dort gelten 40 km/h). So siehst du auf einen Blick, ob ein Weg über ein langsames Nebengleis oder über das schnelle Hauptgleis führt."},
			{Changed, "Zuglauf planen: Oben steht der Weg mit den wenigsten abzweigenden Weichen, meist geradeaus auf dem Gleis, auf dem du schon fährst. Er ist als „empfohlen“ markiert. Auch durch Bahnhofsbereiche sucht der Planer zuerst den Weg mit den wenigsten Weichen, nicht mehr den, der ein paar Meter kürzer ist."},
			{New, "Zuglauf planen: Bei zweigleisigen Strecken steht dabei, welches das Regelgleis (rechts) und welches das Gegengleis ist."},
			{Fixed, "Zuglauf planen: „rechtes Gleis“ und „linkes Gleis“ waren in langen Bahnhofsbereichen und in Kurven manchmal vertauscht. Die Seite wird jetzt direkt hinter der Ausfahrt bestimmt."},
			{Fixed, "Zuglauf planen: Schlanke Schnellfahrweichen, etwa die Gleiswechsel ins Gegengleis auf Neubaustrecken, zählen jetzt als abzweigend. Bisher galt so ein Wechsel als „keine Weiche“ und konnte als „empfohlen“ oben stehen."},
		},
	},
	{
		Version: "2026.12.3",
		Date:    "2026-12-08",
		Title:   "Dichter Takt, ruhigere Editoren und Münchner U-Bahn",
		Items: []Item{
			{New, "Neue Straßenbahnen: Siemens Avenio (2- bis 4-teilig, wie in München) und Bombardier Flexity 2 (5- und 7-teilig). Dazu Akku-Ausführungen, die Lücken im Fahrdraht überbrücken: der Avenio mit Sitras HES (bis 2,5 km) und der Flexity 2 mit PRIMOVE (bis 5 km), Freischaltung „Stadtbahn“."},
			{Changed, "Fahrzeuggrafiken: Straßenbahnen und Elektrotriebzüge am Fahrdraht tragen jetzt einen Stromabnehmer auf dem Dach. U-Bahnen und S-Bahnen mit Stromschiene haben keinen mehr – dort stand bisher ein Pfeil, der wie einer aussah."},
			{New, "Namensvorschlag: Ein neuer Zuglauf heißt zunächst „Start - Ziel“, ein neuer Umlauf „Start - Ziel“ seiner Zugläufe (bei mehreren „Start - Ziel 1 - Ziel 2“). Du kannst ihn einfach überschreiben."},
			{Changed, "Umlauf anlegen und bearbeiten: Zur Auswahl stehen nur noch Züge, die alle Zugläufe des Umlaufs fahren können (Gleisart, Spurweite, Strom, Profil). Wie viele ausgeblendet sind, steht darunter."},
			{Changed, "Zugläufe und Umläufe stehen alphabetisch sortiert, auch in der Auswahl beim Anlegen eines Umlaufs."},
			{Fixed, "Dichter Takt: Ein Zug wartet nicht mehr am Bahnsteig oder auf freier Strecke auf die Takttrasse des Zuges, der hinter ihm auf demselben Gleis steht. Das staute vor allem im Minutentakt ganze Bahnsteige zurück."},
			{Fixed, "Züge auf der Karte bleiben nicht mehr als graue Kästen stehen, wenn beim Laden der Seite einzelne Fahrzeugbilder nicht ankamen – das Spiel holt sie von selbst nach."},
			{Fixed, "Umlauf: Zwischen zwei Zugläufen wendet ein Zug jetzt auch in einem Kehr- oder Abstellgleis, das an beiden Enden angeschlossen ist (etwa hinter U-Bahn-Endstationen wie Westendstraße), wenn er ganz hineinpasst."},
			{Fixed, "Zugauswahl an der Basis und Fahrzeugkatalog zeigen den Preis, den der Kauf wirklich kostet – auch während eines Ereignisses mit Rabatt oder Aufschlag. Beträge in Meldungen stehen mit Tausenderpunkten da."},
			{Fixed, "Umlauf: Endet ein Zuglauf an einem anderen Bahnsteig, als er beginnt (etwa am MVG Museum mit Wendeschleife), erkennt das Spiel die kurze Verbindung dazwischen und bietet ihn als Rückkehr zum Start an. Die Züge fahren dort dann auch wirklich wieder los."},
			{Changed, "Kann ein Umlauf nicht gespeichert werden, steht der Grund jetzt im Umlauf-Fenster bei den Eingaben statt oben im Panel."},
			{Fixed, "Ein duplizierter Zug erscheint sofort angehakt in der Zugauswahl des Umlaufs."},
			{Fixed, "Im Zuglauf- und Takt-Editor verlieren Eingabefelder nicht mehr den Fokus, wenn im Hintergrund neue Daten ankommen, und Auswahllisten springen nicht mehr auf den ersten Eintrag zurück."},
			{Fixed, "Auf der Karte ist bei einer Basis nur noch der eigene Bahnhof markiert: Ein U-Bahnhof färbt den Eisenbahnhof daneben nicht mehr mit ein (etwa in Moosach)."},
			{Fixed, "Den Münchner C2 und den Nürnberger G1 kannst du an Münchner U-Bahnhöfen wieder kaufen. Sie scheiterten an der Stromschiene, die in München seitlich liegt und von unten abgegriffen wird."},
		},
	},
	{
		Version: "2026.12.2",
		Date:    "2026-12-07",
		Title:   "U-Bahn und Größenklassen der Bahnhöfe",
		Items: []Item{
			{New, "U-Bahn: In Berlin, Hamburg, München und Nürnberg fährt die U-Bahn als eigene Verkehrsart. Mit der Freischaltung „U-Bahn“ gründest du Basen an U-Bahnhöfen und kaufst C2 (München), G1 (Nürnberg), J und JK (Berlin), DT5 (Hamburg) oder den MF 19 aus Paris. Jeder Zug fährt, wo Stromschiene und Profil passen – siehe Hilfe."},
			{New, "S-Bahnen mit Stromschiene: BR 481 und 483 für Berlin, BR 474 und 490 für Hamburg (Freischaltung „Elektrozüge“)."},
			{New, "RailTakt als App: Auf dem Handy über „Zum Startbildschirm hinzufügen“, am Rechner in Chrome oder Edge über das Installieren-Symbol in der Adressleiste. Das Spiel startet dann mit eigenem Symbol in einem eigenen Fenster, ohne Adressleiste. Auf dem iPhone meldest du dich in der App einmal neu an."},
			{New, "Nächste Abfahrten: Die Bahnhofsinfo zeigt die nächsten drei Züge mit Uhrzeit und Ziel. Bei deinen eigenen Umläufen führt ein Klick direkt zum Umlauf."},
			{New, "Fahrgastfluss: In der Statistik und im Fenster eines Umlaufs siehst du je Halt, wie viele ein- und aussteigen, wer zurückbleibt und wie voll der Zug bis zum nächsten Halt ist – für den ganzen Tag, den Berufsverkehr oder eine bestimmte Stunde."},
			{New, "Tagesverlauf in der Statistik: Nach Uhrzeit siehst du, wann Fahrgäste zurückbleiben und wann sie stehen müssen."},
			{Changed, "Komfort in der Kundenzufriedenheit: Stehen zählt in Straßenbahn und U-Bahn nur noch ein Viertel, in S-Bahn-Zügen die Hälfte. Warten und Komfort nennen jetzt die Uhrzeit, zu der es meist voll ist."},
			{New, "Mehr Sicherheit: Unser Server wehrt Angriffe jetzt mit CrowdSec ab. Was dabei verarbeitet wird, steht in der Datenschutzerklärung."},
			{Changed, "Die Größenklassen der Bahnhöfe außerhalb Thüringens sind neu berechnet. Große Knoten wie München Hbf oder Leipzig Hbf, die in mehrere Teilstationen zerfallen, zählen jetzt gemeinsam, und kein Bahnhof liegt mehr als eine Klasse unter seiner DB-Preisklasse."},
			{Changed, "Eine Basis verkauft nur noch Züge, die von dort losfahren können. Die anderen stehen ausgegraut mit dem Grund im Katalog – etwa der C2 an einem Hamburger U-Bahnhof oder ein Elektrotriebzug an einem Bahnhof ohne Fahrdraht. Vorhandene Züge bleiben, wie sie sind."},
			{Fixed, "Züge auf der Karte springen nicht mehr zurück, wenn irgendwo ein Zug losfährt."},
		},
	},
	{
		Version: "2026.12.1",
		Date:    "2026-12-06",
		Title:   "Neuigkeiten und ruhende Umläufe",
		Items: []Item{
			{New, "Neuigkeiten: Nach einer Aktualisierung des Spiels zeigt es dir beim nächsten Besuch, was sich geändert hat. Alle Einträge stehen auf der Seite „Neuigkeiten“."},
			{New, "Ruhende Umläufe: Warst du länger als 14 Tage nicht im Spiel, ruhen deine Umläufe. Sie fahren dann nicht und geben ihre reservierten Trassen frei (die Gebühr wird erstattet). Das kostet dich nichts. Beim nächsten Besuch aktivierst du sie mit einem Klick wieder."},
			{New, "Lässt sich ein Zuglauf nach einer Aktualisierung der Karte nicht mehr fahren, ruht der Umlauf ebenfalls – ohne Kosten. Du bekommst eine Nachricht, korrigierst den Zuglauf und aktivierst den Umlauf wieder."},
			{Changed, "Die Spielwelt umfasst jetzt ganz Deutschland, mit Übergabebahnhöfen jenseits der Grenze."},
			{Fixed, "Gothaer und ältere Tatra-Straßenbahnen tragen jetzt einen Scherenstromabnehmer, an der richtigen Stelle."},
		},
	},
}
