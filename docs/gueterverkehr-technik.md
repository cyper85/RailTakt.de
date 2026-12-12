# Güterverkehr – technische Übersicht

Wie das Gütermodell im Code aufgebaut ist und wo was passiert. Die Spielregeln (Kundenarten, Waren,
Preise, Übergabepunkte, Umschlagplätze, Umladestellen) stehen in [spielkonzept.md, Abschnitt 9](spielkonzept.md#9-güterverkehr-);
hier geht es um Datenfluss, Zustände und Schnittstellen. Stand: Dezember 2026.

## Grundidee in einem Satz

Güter sind **Wagenladungen, die an Relationen warten** (Quelle → Ziel, Ware) – nach dem Muster der
Fahrgäste (`internal/traffic`). Es gibt **keine einzelnen Wagen als Objekte**: Ein Güterzug ist ein
Fahrzeug mit fester Zusammenstellung (Lok + Wagen), seine Wagen sind nur eine **Ladekapazität je
Wagengattung**. Ladung existiert nur während einer Fahrt.

## Bausteine

| Ort | Inhalt |
|---|---|
| `scripts/prepare-freight.sh` | schneidet Industrie-, Werks-, Steinbruch-, Silo- und Tankflächen aus OSM aus |
| `internal/freight/sites.go` | `Site`, `LoadSites`: Flächen lesen, Unbenannte benennen, Korrekturen (`Override`) anwenden |
| `internal/freight/classify.go` | `Category`, `Classify`: Kundenart per Stichwort; je Art Waren, die sie versendet/empfängt |
| `internal/freight/goods.go` | `Good` (14 Warengruppen) und `Cargo` (Wagengattung, die sie laden kann); Frachtformel `Good.Freight(km)` |
| `cmd/importer/freight.go` | Import: Gleisenden auf Anschluss-/Abstell-/Rangiergleisen in einer Fläche → Station `kind = freight` mit bis zu 4 Haltepositionen |
| `internal/freight/nodes.go` | gepflegte Listen: Übergabepunkte und Umschlagplätze (`Nodes`), zusätzliche Umladestellen (`Transfers`) |
| `internal/network/freightnet.go` | Güternetze: zusammenhängende Gleisnetze je Spurklasse (für Erreichbarkeit) |
| `cmd/server/freight.go` | Kunden fürs Modell aufbereiten (`freightNodes`, `nodeCustomer`, `freightTransfers`), API |
| `cmd/server/economy.go` | Server-Schleife: `freightCustomers` (Engine füttern), `process` (Halte abrechnen), Zustand sichern |
| `internal/freight/engine.go` | **das Modell**: Relationen, Bestände, Wachstum, Halt (Ent-/Beladen, Umschlagen, Umladen) |
| `internal/freight/flows.go` | Güterströme eines Kunden für die Karte |
| `internal/game/train.go` | `Train.CargoCapacity()`: Güterwagen je Gattung aus der Zusammenstellung |
| `frontend/src/freight-ui.ts` | Karte: Ladestellen, Badges, Popups, Warenfilter, Güterströme |

## Datenfluss

```
OSM ──prepare-freight.sh──▶ Flächen ──importer──▶ Stationen kind=freight (net.*)
                                                        │
                        Server-Start / neuer Netzstand  ▼
   network.Graph ──freightCustomers()──▶ []freight.Customer ──Engine.SetCustomers()──▶ Relationen
                                                                                          │
   Fahrt losschicken (runs.go): CargoCap = Train.CargoCapacity(), Cargo = leer            │
                                                        │                                 │
   economy.process(): je erreichtem Halt ──Engine.Halt(HaltInput)──▶ entladen/abrechnen,  │
                                                                     umschlagen, beladen ◀┘
                                                        │
                        Fahrt-Fortschritt, Einnahmen, Statistik (store)
```

### Kunden

`freightCustomers` (economy.go) macht aus dem Netz die Kundenliste:

1. jede Station `kind = freight`, die nicht abgetrennt ist (`Station.Isolated`) und an einem
   brauchbaren Güternetz liegt (`usableNets`) → `Customer{Key, Category, AreaHa, Nets}`;
2. Übergabepunkte und Umschlagplätze aus `freight.Nodes` (`Kind = gateway | hub`), an einem
   vorhandenen Bahnhof gesucht (`stationNear`);
3. Umladestellen zwischen Spurweiten (`Kind = transfer`, mit `Links` ins andere Netz) – automatisch
   erkannt (`freightTransfers`) plus `freight.Transfers`. Liegt eine an einem Umschlagplatz, bekommt
   der Umschlagplatz die Links.

`Engine.SetCustomers` legt je Quelle und Ware Relationen zu bis zu `MaxDests` Zielen an (gewichtet
nach Größe und `distanceFactor`, nur erreichbar im selben Netz oder Verbund) plus Plätze für
Übergabepunkte und Transit. Bestehende Relationen behalten ihren Stand.

### Relation (`relation` in engine.go)

Eine Relation (Quelle, Ziel, Ware) hält:

- `W`, `T`: wartende Wagenladungen und Zeitpunkt; `advance(t)` rechnet bis jetzt fort
  (Wachstum mit `rate`, Verfall mit `Tau`, aber erst über einer vollen Wagenladung);
- `served`, `servT`: abklingende Summe abgeholter Wagen (Gedächtnis `Memory`);
- `max`, `base`, `cap`: Obergrenze, Grundangebot, Obergrenze bei Bündelung (`updateCaps`: bediente
  Relationen einer Quelle übernehmen den Anteil der unbedienten).

Alles wird **lazy** gerechnet – nur wenn ein Zug kommt oder jemand die Karte ansieht. Es gibt
keinen Zeittakt im Modell.

### Ladung im Zug (`Lot`)

`Lot{From, To, Good, N, Via, Leg}`: N Wagenladungen gleicher Quelle, Ziel und Ware. `Via`: Sie fährt
nur bis zu diesem Umschlagplatz bzw. dieser Umladestelle. `Leg`: Wo dieser Abschnitt begann (für die
Abrechnung je Abschnitt).

Die Ladung steht an der **Fahrt** (`store.PendingRun.Cargo`). Eine Fahrt von Hand beginnt leer.

**Im Umlauf (Dez. 2026, `cmd/server/cargoahead.go`):** Beim Losschicken bekommt die Fahrt die Haltekeys
der folgenden Zugläufe (`cargoAhead`, einmal rund um den Umlauf, gleiche Keys hintereinander nur
einmal) in `game.run.cargo_ahead`. `economy.process` hängt sie an `HaltInput.Halts` an – das Modell lädt
so auch für Ziele hinter dem Ende des Zuglaufs, auch am Endhalt. Was am Endhalt noch geladen ist, geht
ans Fahrzeug (`game.vehicle.cargo`, `store.SetVehicleCargo`); die nächste Fahrt nimmt es
(`carriedCargo` → `run.cargo`), sofern Ziel bzw. Umschlagplatz noch auf dem Weg liegen und die Wagen
reichen – sonst verfällt es ohne Erlös (Eintrag im Umlauf-Protokoll). `process` läuft deshalb im Takt
vor `runSchedules`. Flügelzüge und Fahrgäste nehmen nicht teil; beim Abschleppen ist die Ladung weg.

### Halt (`Engine.Halt`)

Aufgerufen aus `economy.process` für jeden Halt, dessen Ankunftszeit erreicht ist, mit den Haltekeys
der Fahrt, dem Index, der Ladung, der Kapazität je Gattung und dem Güternetz des Zuges.

1. **Entladen:** Ladung mit Ziel hier → Erlös (`legPay`). Ladung mit `Via` hier:
   - an einer Umladestelle ins andere Netz → Erlös abzüglich `TransferFee`, kommt als `batch` an die
     Station des Links (bereit nach `TransferDelay`);
   - am Umschlagplatz → Erlös für den Abschnitt, `batch` hier (bereit nach `HubDelay`).
2. **Beladen** (nicht am letzten Halt): Kandidaten sind die Relationen dieser Ladestelle und die
   bereiten `batch`es hier. Eine Ware wird nur geladen, wenn der Zug ihr Ziel **später in dieser Fahrt**
   anfährt (bis zur Wiederkehr dieser Ladestelle) – oder einen Umschlagplatz bzw. eine Umladestelle,
   über die sie dorthin kommt (`hubFor`, `transferFor`). Die Plätze werden Wagen für Wagen an die
   Kandidaten mit den meisten Wartenden verteilt.

Abrechnung: Der Erlös läuft über `SaveRunProgress` als Einnahme der Fahrt, zusätzlich in die
Statistik von Zuglauf und Umlauf (`haltStats`: `Freight`, `Wagons`).

### Zustand und Speichern

- `Engine.Snapshot` / `Restore`: Relationen (`W`, `T`, `served`, …) und wartende `batch`es.
  Gespeichert in `game.traffic_state` (id 2) über `store.SaveFreightState`, zusammen mit dem
  Fahrgastmodell. Beim Start: erst `Restore`, dann `SetCustomers`.
- Ladung unterwegs: an der Fahrt (`game.run.cargo`, JSON), überlebt also den Neustart.

### Schnittstellen

- `GET /api/freight/customers`: Kunden mit Angebot, wartende Wagen (gesamt und je Ware)
- `GET /api/freight/flows?key=…`: Güterströme eines Kunden
- Zugdetails zeigen die Ladung über `cargoView` (Ware, Ziel, „über …“)

## Was das Modell bewusst nicht hat

- **Keine einzelnen Wagen.** Kein Wagenumlauf, keine Leerwagendisposition, kein Wagenpool. Leere
  Rückfahrten ergeben sich von selbst: Der Zug fährt mit seinen Wagen zurück, beladen nur, wenn es
  passende Rückladung gibt.
- **Lok und Wagen sind nicht trennbar.** Die Zusammenstellung ändert man nur durch Umbau an einer Basis.
- **Kein Rangieren.** Umschlagplätze ersetzen den Rangierbahnhof: Abgelieferte Ladung wird 1:1 zu neuer
  Ladung zum eigentlichen Ziel, ohne dass Wagen bewegt werden.
- **Ladung über Zuglaufgrenzen nur im Umlauf** (nicht bei Fahrten von Hand, nicht beim Flügelzug).
- **Keine Ladezeit je Wagen** (nur die normale Haltezeit) – offen, siehe Spielkonzept.

## Wo man ansetzt (Ideen, nicht umgesetzt)

- ~~Ladung über Zuglaufgrenzen im Umlauf~~ – umgesetzt (Dez. 2026), siehe oben.
- **Flügelzug:** Ladung beim Flügeln auf die Zugteile verteilen.
- **Verarbeitungsketten:** gelieferte Ware erzeugt beim Empfänger neue (siehe Spielkonzept 9, Richtung).
- **Einzelwagen, Lok und Wagen getrennt, Wagenpools:** Das ist ein großer Umbau. Er reicht weit über den
  Güterverkehr hinaus: Fahrzeug = feste Zusammenstellung steckt in Fahrten, Trassenbuchung, Fahrzeit,
  Umläufen, Werkstatt und Statistik.
