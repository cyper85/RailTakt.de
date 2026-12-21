package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/msg"
	"trainsimulator/internal/release"
	"trainsimulator/internal/store"
)

// Portal (ROLE=portal, siehe worlds.go): Startseite, Hilfe, Neuigkeiten und Anmeldung für alle Welten.
// Es lädt kein Netz und kennt keinen Spielstand, nur das Kontenverzeichnis.
//
//   - /auth/login/{anbieter} → Anbieter → /auth/callback/{anbieter}: Konto bekannt → Schlüssel und weiter
//     zur Welt (/auth/handoff); neu → Seite „Welt wählen“ (web/welt.html, web/en/world.html).
//   - /play/… leitet zur Welt des Browsers weiter (Cookie rt_world, sonst PORTAL_DEFAULT_WORLD bzw. die
//     erste offene Welt). Dort meldet man sich an; die Knöpfe führen wieder hierher.
//
// Einstellungen: ACCOUNTS_DATABASE_URL, PUBLIC_URL (Adresse des Portals), OAUTH_*,
// PORTAL_DEFAULT_WORLD (optional).

const (
	worldCookie   = "rt_world"  // Welt, auf der dieser Browser zuletzt angemeldet wurde
	portalSignup  = "rt_signup" // Erstanmeldung: bestätigte Kennung, Welt und Name fehlen noch (Pfad /api/portal/)
	portalAPIPath = "/api/portal/"
)

func runPortal(ctx context.Context) {
	pool, err := pgxpool.New(ctx, os.Getenv("ACCOUNTS_DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if err := store.MigrateAccounts(ctx, pool); err != nil {
		log.Fatalf("Kontenverzeichnis anlegen: %v", err)
	}
	mux := http.NewServeMux()
	registerPortal(mux, pool)

	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	runCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { // abgelaufene Erstanmeldungen und Schlüssel aufräumen
		for t := time.NewTicker(time.Hour); ; {
			if err := store.PurgeAccounts(runCtx, pool); err != nil && runCtx.Err() == nil {
				log.Printf("Kontenverzeichnis aufräumen: %v", err)
			}
			select {
			case <-runCtx.Done():
				return
			case <-t.C:
			}
		}
	}()
	srv := &http.Server{Addr: addr, Handler: gzipMiddleware(sameOrigin(mux)),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		log.Printf("Portal läuft auf http://localhost%s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	<-runCtx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

// worldPage: Seite „Welt wählen“ in der Sprache des Browsers (Deutsch, sonst Englisch).
func worldPage(r *http.Request) string {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "de") {
		return "/welt.html"
	}
	return "/en/world.html"
}

func registerPortal(mux *http.ServeMux, pool *pgxpool.Pool) {
	log.Printf("Portal: Anmeldung %s über %s", strings.Join(auth.order, ", "), auth.base)

	// Weiter zur Welt: Schlüssel anlegen, Welt im Browser merken
	toWorld := func(w http.ResponseWriter, r *http.Request, t store.Ticket) (string, bool) {
		world, err := store.GetWorld(r.Context(), pool, t.WorldID)
		if err != nil {
			serverError(w, err)
			return "", false
		}
		token, err := store.NewTicket(r.Context(), pool, t, store.TicketTTL)
		if err != nil {
			serverError(w, err)
			return "", false
		}
		auth.setCookie(w, worldCookie, world.ID, "/", 400*24*time.Hour)
		return world.URL + "/auth/handoff?t=" + url.QueryEscape(token), true
	}
	// Fehler: zurück ins Spiel der zuletzt genutzten bzw. ersten Welt
	fail := func(w http.ResponseWriter, r *http.Request, code string) {
		base, err := playWorldURL(r, pool)
		if err != nil {
			serverError(w, err)
			return
		}
		http.Redirect(w, r, authFailURL(base, r, code), http.StatusFound)
	}

	registerOAuth(mux, func(w http.ResponseWriter, r *http.Request, st oauthState, p *oauthProvider, sub string) {
		ctx := r.Context()
		if st.Ticket != "" { // weiteren Anbieter verknüpfen: Schlüssel der Welt einlösen
			t, a, err := store.TakeTicket(ctx, pool, st.Ticket, "", store.TicketLink)
			if errors.Is(err, store.ErrNotFound) {
				fail(w, r, "auth.expired")
				return
			}
			if err != nil {
				serverError(w, err)
				return
			}
			world, err := store.GetWorld(ctx, pool, t.WorldID)
			if err != nil {
				serverError(w, err)
				return
			}
			ok, err := store.AddAccountIdentity(ctx, pool, a.ID, p.Key, sub)
			if err != nil {
				serverError(w, err)
				return
			}
			if !ok {
				http.Redirect(w, r, authFailURL(world.URL, r, "auth.linkTaken"), http.StatusFound)
				return
			}
			if target, ok := toWorld(w, r, store.Ticket{Kind: store.TicketLinked, WorldID: world.ID, AccountID: a.ID, Provider: p.Key, Subject: sub}); ok {
				http.Redirect(w, r, target, http.StatusFound)
			}
			return
		}
		a, err := store.AccountByIdentity(ctx, pool, p.Key, sub)
		switch {
		case errors.Is(err, store.ErrNotFound): // neu: Welt und Namen wählen
			token, err := store.CreatePortalPending(ctx, pool, p.Key, sub)
			if err != nil {
				serverError(w, err)
				return
			}
			auth.setCookie(w, portalSignup, token, portalAPIPath, store.PendingTTL)
			http.Redirect(w, r, worldPage(r), http.StatusFound)
		case err != nil:
			serverError(w, err)
		default:
			if target, ok := toWorld(w, r, store.Ticket{Kind: store.TicketLogin, WorldID: a.WorldID, AccountID: a.ID, Provider: p.Key, Subject: sub}); ok {
				http.Redirect(w, r, target, http.StatusFound)
			}
		}
	}, fail)

	mux.HandleFunc("GET /api/auth/providers", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, providerList())
	})
	mux.HandleFunc("GET /api/releases", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"current": release.Current(), "notes": release.Notes})
	})

	// Welten für die Auswahl
	mux.HandleFunc("GET "+portalAPIPath+"worlds", func(w http.ResponseWriter, r *http.Request) {
		worlds, err := store.Worlds(r.Context(), pool)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, worlds)
	})

	// Angefangene Erstanmeldung: Anbieter (für die Seite „Welt wählen“)
	mux.HandleFunc("GET "+portalAPIPath+"pending", func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(portalSignup)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": msg.New("err.noSignup")})
			return
		}
		prov, _, err := store.PortalPending(r.Context(), pool, c.Value)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": msg.New("err.signupExpired")})
			return
		}
		writeJSON(w, http.StatusOK, providerView{prov, providerLabel(prov)})
	})

	// Erstanmeldung abschließen: Welt und Namen (über alle Welten eindeutig) wählen; die Antwort nennt
	// die Adresse, mit der die Welt den Spieler anlegt und anmeldet.
	mux.HandleFunc("POST "+portalAPIPath+"signup", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			World string `json:"world"`
			Name  string `json:"name"`
		}
		if !decode(w, r, &req) {
			return
		}
		c, err := r.Cookie(portalSignup)
		if err != nil {
			clientError(w, msg.New("err.signupExpired"))
			return
		}
		name, bad := playerName(req.Name)
		if bad != nil {
			clientError(w, bad)
			return
		}
		world, err := store.GetWorld(r.Context(), pool, req.World)
		if errors.Is(err, store.ErrNotFound) || err == nil && !world.Open {
			clientError(w, msg.New("err.worldClosed"))
			return
		}
		if err != nil {
			serverError(w, err)
			return
		}
		var t store.Ticket
		err = inTx(r.Context(), pool, func(tx pgx.Tx) error {
			prov, sub, err := store.PortalPending(r.Context(), tx, c.Value)
			if err != nil {
				return msg.New("err.signupExpired")
			}
			a, err := store.CreateAccount(r.Context(), tx, name, world.ID, prov, sub)
			if errors.Is(err, store.ErrNameTaken) {
				return msg.New("err.nameTaken", "name", name)
			}
			if err != nil {
				return err
			}
			t = store.Ticket{Kind: store.TicketLogin, WorldID: world.ID, AccountID: a.ID, Provider: prov, Subject: sub}
			return store.DeletePortalPending(r.Context(), tx, c.Value)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		auth.clearCookie(w, portalSignup, portalAPIPath)
		if target, ok := toWorld(w, r, t); ok {
			writeJSON(w, http.StatusOK, map[string]string{"url": target})
		}
	})

	// Spiel: zur Welt dieses Browsers (Pfad und Anfrage bleiben, der Kartenausschnitt hinter # auch)
	mux.HandleFunc("GET /play/", func(w http.ResponseWriter, r *http.Request) {
		base, err := playWorldURL(r, pool)
		if err != nil {
			serverError(w, err)
			return
		}
		if base == "" {
			http.Error(w, "Noch keine Welt eingerichtet.", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, base+r.URL.RequestURI(), http.StatusFound)
	})
	mux.Handle("GET /", http.FileServer(http.Dir("web")))
}

// playWorldURL: Adresse der Welt, zu der /play/ führt – die zuletzt genutzte dieses Browsers, sonst
// PORTAL_DEFAULT_WORLD, sonst die erste offene (leer, wenn es keine gibt).
func playWorldURL(r *http.Request, pool *pgxpool.Pool) (string, error) {
	want := []string{os.Getenv("PORTAL_DEFAULT_WORLD")}
	if c, err := r.Cookie(worldCookie); err == nil {
		want = append([]string{c.Value}, want...)
	}
	worlds, err := store.Worlds(r.Context(), pool)
	if err != nil {
		return "", err
	}
	for _, id := range want {
		for _, w := range worlds {
			if id != "" && w.ID == id {
				return w.URL, nil
			}
		}
	}
	for _, w := range worlds {
		if w.Open {
			return w.URL, nil
		}
	}
	if len(worlds) > 0 {
		return worlds[0].URL, nil
	}
	return "", nil
}
