package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/store"
)

// Mehrere Welten auf einer Datenbank-Instanz (docs/architektur.md, „Welten“): Jede Welt ist ein eigener
// Server mit eigener Datenbank (Netz und Spielstand), alle teilen sich ein Kontenverzeichnis
// (ACCOUNTS_DATABASE_URL, internal/store/accounts.sql). Angemeldet wird im Portal (ROLE=portal,
// portal.go): Es kennt die Anbieter, lässt beim ersten Mal Welt und Namen wählen und schickt den
// Browser mit einem einmaligen Schlüssel zur Welt des Kontos. Ein Spieler spielt auf genau einer Welt;
// wer wechseln will, löscht sein Konto und wählt beim nächsten Anmelden neu.
//
// Ohne ACCOUNTS_DATABASE_URL läuft der Server wie bisher als einzelne Welt mit eigener Anmeldung.
//
// Einstellungen der Welt: WORLD_ID (z. B. de, auch Subdomain), WORLD_NAME, WORLD_NAME_EN,
// WORLD_REGION, WORLD_REGION_EN, WORLD_OPEN (0 = keine neuen Spieler), PUBLIC_URL (eigene Adresse),
// PORTAL_URL (Adresse des Portals).

const (
	roleWorld  = "world"
	rolePortal = "portal"
)

// serverRole: ROLE (world, Standard, oder portal).
func serverRole() string {
	if os.Getenv("ROLE") == rolePortal {
		return rolePortal
	}
	return roleWorld
}

// worldDirectory: Anbindung einer Welt an das Kontenverzeichnis.
type worldDirectory struct {
	pool   *pgxpool.Pool
	world  store.World // diese Welt
	portal string      // Adresse des Portals ohne / am Ende
}

// directory: nil = einzelne Welt ohne Portal.
var directory *worldDirectory

// connectDirectory verbindet die Welt mit dem Verzeichnis (falls ACCOUNTS_DATABASE_URL gesetzt ist),
// trägt sie dort ein und gleicht ihre Spieler ab.
func connectDirectory(ctx context.Context, game *pgxpool.Pool) (*worldDirectory, error) {
	dsn := os.Getenv("ACCOUNTS_DATABASE_URL")
	if dsn == "" {
		return nil, nil
	}
	d := &worldDirectory{portal: strings.TrimRight(os.Getenv("PORTAL_URL"), "/"), world: worldFromEnv()}
	if d.world.ID == "" || d.portal == "" {
		return nil, errors.New("WORLD_ID und PORTAL_URL fehlen")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	d.pool = pool
	if err := store.MigrateAccounts(ctx, pool); err != nil {
		return nil, fmt.Errorf("Kontenverzeichnis anlegen: %w", err)
	}
	if err := store.RegisterWorld(ctx, pool, d.world); err != nil {
		return nil, fmt.Errorf("Welt eintragen: %w", err)
	}
	players, err := store.PlayersForSync(ctx, game)
	if err != nil {
		return nil, err
	}
	added, skipped, err := store.SyncWorldPlayers(ctx, pool, d.world.ID, players)
	if err != nil {
		return nil, fmt.Errorf("Spieler abgleichen: %w", err)
	}
	if added > 0 {
		log.Printf("Kontenverzeichnis: %d Spieler eingetragen", added)
	}
	if len(skipped) > 0 {
		log.Printf("Kontenverzeichnis: nicht eingetragen (Name oder Anmeldung auf einer anderen Welt): %s", strings.Join(skipped, ", "))
	}
	return d, nil
}

func worldFromEnv() store.World {
	w := store.World{ID: os.Getenv("WORLD_ID"), Name: os.Getenv("WORLD_NAME"), NameEn: os.Getenv("WORLD_NAME_EN"),
		Region: os.Getenv("WORLD_REGION"), RegionEn: os.Getenv("WORLD_REGION_EN"),
		URL: strings.TrimRight(os.Getenv("PUBLIC_URL"), "/"), Open: os.Getenv("WORLD_OPEN") != "0"}
	if w.Name == "" {
		w.Name = w.ID
	}
	return w
}

// registerHandoff: Anmeldung einer Welt mit Portal.
//   - /auth/login/{anbieter} schickt den Browser ins Portal (zum Verknüpfen mit einem Schlüssel des Kontos).
//   - /auth/handoff?t=… löst den Schlüssel des Portals ein: anmelden (beim ersten Mal Spieler anlegen)
//     oder einen eben verknüpften Anbieter nachtragen.
func registerHandoff(mux *http.ServeMux, pool *pgxpool.Pool) {
	d := directory
	mux.HandleFunc("GET /auth/login/{provider}", func(w http.ResponseWriter, r *http.Request) {
		target := d.portal + "/auth/login/" + url.PathEscape(r.PathValue("provider"))
		if r.URL.Query().Get("link") == "1" {
			me, err := currentPlayer(r, pool)
			if err != nil {
				http.Redirect(w, r, authFailURL("", r, "auth.linkSignIn"), http.StatusFound)
				return
			}
			a, err := store.AccountOfPlayer(r.Context(), d.pool, d.world.ID, me.ID)
			if err != nil {
				serverError(w, err)
				return
			}
			token, err := store.NewTicket(r.Context(), d.pool, store.Ticket{Kind: store.TicketLink, WorldID: d.world.ID, AccountID: a.ID}, store.LinkTicketTTL)
			if err != nil {
				serverError(w, err)
				return
			}
			target += "?link=" + url.QueryEscape(token)
		}
		http.Redirect(w, r, target, http.StatusFound)
	})

	mux.HandleFunc("GET /auth/handoff", func(w http.ResponseWriter, r *http.Request) {
		fail := func(code string) { http.Redirect(w, r, "/play/?auth_error="+url.QueryEscape(code), http.StatusFound) }
		t, a, err := store.TakeTicket(r.Context(), d.pool, r.URL.Query().Get("t"), d.world.ID, store.TicketLogin, store.TicketLinked)
		if errors.Is(err, store.ErrNotFound) {
			fail("auth.expired")
			return
		}
		if err != nil {
			serverError(w, err)
			return
		}
		if t.Kind == store.TicketLinked {
			if a.PlayerID == nil {
				fail("auth.linkSignIn")
				return
			}
			ok, err := store.LinkIdentity(r.Context(), pool, *a.PlayerID, t.Provider, t.Subject)
			if err != nil {
				serverError(w, err)
				return
			}
			if !ok {
				fail("auth.linkTaken")
				return
			}
			http.Redirect(w, r, "/play/?linked="+url.QueryEscape(t.Provider), http.StatusFound)
			return
		}
		playerID, err := worldPlayer(r.Context(), pool, d, a, t)
		if err != nil {
			log.Printf("Übergabe an Welt %s, Konto %d: %v", d.world.ID, a.ID, err)
			fail("auth.handoffFailed")
			return
		}
		if startSession(w, r, pool, playerID) {
			http.Redirect(w, r, "/play/", http.StatusFound)
		}
	})
}

// worldPlayer: Spieler des Kontos in dieser Welt; beim ersten Mal (oder wenn er fehlt) wird er mit dem
// Namen des Kontos angelegt und im Verzeichnis vermerkt.
func worldPlayer(ctx context.Context, pool *pgxpool.Pool, d *worldDirectory, a *store.Account, t *store.Ticket) (int, error) {
	if a.PlayerID != nil {
		if _, err := store.GetPlayer(ctx, pool, *a.PlayerID); err == nil {
			// Anmeldung in der Welt nachtragen (Liste der verknüpften Anbieter); gehört sie schon, ändert das nichts
			if _, err := store.LinkIdentity(ctx, pool, *a.PlayerID, t.Provider, t.Subject); err != nil {
				return 0, err
			}
			return *a.PlayerID, nil
		} else if !errors.Is(err, store.ErrNotFound) {
			return 0, err
		}
	}
	// Schon angelegt, aber nicht vermerkt (Verzeichnis war kurz nicht erreichbar)?
	id, err := store.PlayerByIdentity(ctx, pool, t.Provider, t.Subject)
	if errors.Is(err, store.ErrNotFound) {
		err = inTx(ctx, pool, func(tx pgx.Tx) error {
			p, err := store.CreatePlayerWithIdentity(ctx, tx, a.Name, t.Provider, t.Subject)
			if err == nil {
				id = p.ID
			}
			return err
		})
	}
	if err != nil {
		return 0, err
	}
	return id, store.SetAccountPlayer(ctx, d.pool, a.ID, id)
}

// meWorld: Welt für /api/me (nil ohne Portal).
func meWorld() any {
	if directory == nil {
		return nil
	}
	w := directory.world
	return map[string]any{"id": w.ID, "name": w.Name, "name_en": w.NameEn, "portal": directory.portal}
}
