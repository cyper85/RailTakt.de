package release

// Notes: alle Auslieferungen, neueste zuerst. Neue Einträge oben einfügen (siehe release.go).
var Notes = []Note{
	{
		Version: "2026.12.2",
		Date:    "2026-12-07",
		Title:   "Größenklassen der Bahnhöfe",
		Items: []Item{
			{Changed, "Die Größenklassen der Bahnhöfe außerhalb Thüringens sind neu berechnet. Große Knoten wie München Hbf oder Leipzig Hbf, die in mehrere Teilstationen zerfallen, zählen jetzt gemeinsam, und kein Bahnhof liegt mehr als eine Klasse unter seiner DB-Preisklasse."},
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
