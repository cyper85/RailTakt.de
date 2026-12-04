package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"

	"trainsimulator/internal/store"
)

// Anmeldung über OAuth-Anbieter (siehe Abschnitt 11 der Doku). Kein eigenes Passwort: Der Anbieter
// bestätigt, wer der Spieler ist; wir erfahren nur seine feste Kennung dort (subject) und merken sie
// uns in game.identity. Danach hält ein Sitzungs-Cookie die Anmeldung.
//
// Ablauf: /auth/login/{anbieter} → Anbieter → /auth/callback/{anbieter} → bekannte Kennung: Sitzung;
// neue Kennung: Erstanmeldung (Spielername wählen, /api/auth/signup).
//
// Konfiguration über Umgebungsvariablen: PUBLIC_URL (z. B. https://railtakt.de) und je Anbieter
// OAUTH_<ANBIETER>_ID und OAUTH_<ANBIETER>_SECRET (OSM, GOOGLE, GITHUB, DISCORD). Anbieter ohne
// Zugangsdaten werden nicht angeboten.

const (
	sessionCookie = "rt_session"
	oauthCookie   = "rt_oauth"  // state und PKCE-Schlüssel während des Ausflugs zum Anbieter
	signupCookie  = "rt_signup" // Erstanmeldung: bestätigte Kennung, Name fehlt noch
)

// oauthProvider: ein Anbieter. Alle laufen gleich (Authorization Code, bei Bedarf mit PKCE); die
// Kennung kommt danach von einer Nutzer-Schnittstelle des Anbieters.
type oauthProvider struct {
	Key, Label string
	cfg        oauth2.Config
	pkce       bool
	userURL    string
	subject    func(map[string]any) string // Kennung aus der Antwort von userURL
}

type authConfig struct {
	base      string // öffentliche Adresse ohne / am Ende
	secure    bool   // https: Cookies nur verschlüsselt
	providers map[string]*oauthProvider
	order     []string
}

var auth = loadAuthConfig()

// idField: Kennung aus einem Feld (Zahl oder Text), auch verschachtelt (z. B. "user", "id").
func idField(path ...string) func(map[string]any) string {
	return func(m map[string]any) string {
		var v any = m
		for _, k := range path {
			mm, ok := v.(map[string]any)
			if !ok {
				return ""
			}
			v = mm[k]
		}
		switch x := v.(type) {
		case string:
			return x
		case json.Number:
			return x.String()
		}
		return ""
	}
}

func loadAuthConfig() *authConfig {
	base := strings.TrimRight(os.Getenv("PUBLIC_URL"), "/")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	c := &authConfig{base: base, secure: strings.HasPrefix(base, "https://"), providers: map[string]*oauthProvider{}}
	all := []*oauthProvider{
		// OSM: nur „Melde dich mit OpenStreetMap an“ (openid) – die Kennung kommt aus userinfo (sub = Nutzer-ID)
		{Key: "osm", Label: "OpenStreetMap", pkce: true, cfg: oauth2.Config{Scopes: []string{"openid"},
			Endpoint: oauth2.Endpoint{AuthURL: "https://www.openstreetmap.org/oauth2/authorize", TokenURL: "https://www.openstreetmap.org/oauth2/token"}},
			userURL: "https://www.openstreetmap.org/oauth2/userinfo", subject: idField("sub")},
		{Key: "google", Label: "Google", pkce: true, cfg: oauth2.Config{Scopes: []string{"openid"},
			Endpoint: oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token"}},
			userURL: "https://openidconnect.googleapis.com/v1/userinfo", subject: idField("sub")},
		{Key: "github", Label: "GitHub", pkce: true, cfg: oauth2.Config{
			Endpoint: oauth2.Endpoint{AuthURL: "https://github.com/login/oauth/authorize", TokenURL: "https://github.com/login/oauth/access_token"}},
			userURL: "https://api.github.com/user", subject: idField("id")},
		{Key: "discord", Label: "Discord", cfg: oauth2.Config{Scopes: []string{"identify"},
			Endpoint: oauth2.Endpoint{AuthURL: "https://discord.com/oauth2/authorize", TokenURL: "https://discord.com/api/oauth2/token"}},
			userURL: "https://discord.com/api/users/@me", subject: idField("id")},
	}
	for _, p := range all {
		env := "OAUTH_" + strings.ToUpper(p.Key)
		p.cfg.ClientID, p.cfg.ClientSecret = os.Getenv(env+"_ID"), os.Getenv(env+"_SECRET")
		if p.cfg.ClientID == "" || p.cfg.ClientSecret == "" {
			continue
		}
		c.add(p)
	}
	return c
}

func (c *authConfig) add(p *oauthProvider) {
	p.cfg.RedirectURL = c.base + "/auth/callback/" + p.Key
	c.providers[p.Key] = p
	c.order = append(c.order, p.Key)
}

func (c *authConfig) setCookie(w http.ResponseWriter, name, value, path string, maxAge time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: path, MaxAge: int(maxAge.Seconds()),
		HttpOnly: true, Secure: c.secure, SameSite: http.SameSiteLaxMode})
}

func (c *authConfig) clearCookie(w http.ResponseWriter, name, path string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: path, MaxAge: -1,
		HttpOnly: true, Secure: c.secure, SameSite: http.SameSiteLaxMode})
}

// oauthState: was zwischen Weg zum Anbieter und Rückkehr im Cookie liegt.
type oauthState struct {
	State    string `json:"s"`
	Verifier string `json:"v"`
	Provider string `json:"p"`
	Link     bool   `json:"l"` // weiteren Anbieter mit dem angemeldeten Spieler verknüpfen
}

// currentPlayer: angemeldeter Spieler (Sitzungs-Cookie).
func currentPlayer(r *http.Request, pool *pgxpool.Pool) (*store.Player, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, store.ErrNotFound
	}
	return store.SessionPlayer(r.Context(), pool, c.Value)
}

// sameOrigin: Schreibende Aufrufe nur von der eigenen Seite (zusätzlich zu SameSite=Lax).
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if o := r.Header.Get("Origin"); o != "" {
				if u, err := url.Parse(o); err != nil || u.Host != r.Host {
					http.Error(w, "fremde Herkunft", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// fetchSubject: Kennung des Nutzers beim Anbieter.
func (p *oauthProvider) fetchSubject(ctx context.Context, tok *oauth2.Token) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.userURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "RailTakt")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: Nutzerdaten %d", p.Key, res.StatusCode)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return "", err
	}
	sub := p.subject(m)
	if sub == "" {
		return "", fmt.Errorf("%s: keine Kennung in den Nutzerdaten", p.Key)
	}
	return sub, nil
}

func registerAuthAPI(mux *http.ServeMux, pool *pgxpool.Pool) {
	if len(auth.order) == 0 {
		log.Print("Anmeldung: kein Anbieter konfiguriert (OAUTH_<ANBIETER>_ID/_SECRET)")
	} else {
		log.Printf("Anmeldung: %s über %s", strings.Join(auth.order, ", "), auth.base)
	}

	type providerView struct {
		Key   string `json:"key"`
		Label string `json:"label"`
	}
	providerList := func() []providerView {
		out := []providerView{}
		for _, k := range auth.order {
			out = append(out, providerView{k, auth.providers[k].Label})
		}
		return out
	}

	mux.HandleFunc("GET /api/auth/providers", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, providerList())
	})

	// Zum Anbieter. ?link=1: einen weiteren Anbieter mit dem angemeldeten Spieler verknüpfen.
	mux.HandleFunc("GET /auth/login/{provider}", func(w http.ResponseWriter, r *http.Request) {
		p := auth.providers[r.PathValue("provider")]
		if p == nil {
			http.NotFound(w, r)
			return
		}
		// Die Cookies gelten je Rechnername: Die Anmeldung muss dort beginnen, wohin der Anbieter
		// zurückkehrt (lokal z. B. 127.0.0.1 statt localhost – OSM erlaubt http nur für 127.0.0.1).
		if u, err := url.Parse(auth.base); err == nil && u.Host != r.Host {
			http.Redirect(w, r, auth.base+r.URL.RequestURI(), http.StatusFound)
			return
		}
		st := oauthState{Provider: p.Key, Link: r.URL.Query().Get("link") == "1"}
		st.State, _ = store.NewToken()
		var opts []oauth2.AuthCodeOption
		if p.pkce {
			st.Verifier = oauth2.GenerateVerifier()
			opts = append(opts, oauth2.S256ChallengeOption(st.Verifier))
		}
		raw, _ := json.Marshal(st)
		auth.setCookie(w, oauthCookie, base64.RawURLEncoding.EncodeToString(raw), "/auth/", 10*time.Minute)
		http.Redirect(w, r, p.cfg.AuthCodeURL(st.State, opts...), http.StatusFound)
	})

	// Rückkehr vom Anbieter.
	mux.HandleFunc("GET /auth/callback/{provider}", func(w http.ResponseWriter, r *http.Request) {
		fail := func(msg string) {
			http.Redirect(w, r, "/play/?auth_error="+url.QueryEscape(msg), http.StatusFound)
		}
		p := auth.providers[r.PathValue("provider")]
		if p == nil {
			http.NotFound(w, r)
			return
		}
		var st oauthState
		c, err := r.Cookie(oauthCookie)
		if err == nil {
			raw, derr := base64.RawURLEncoding.DecodeString(c.Value)
			err = errors.Join(derr, json.Unmarshal(raw, &st))
		}
		auth.clearCookie(w, oauthCookie, "/auth/")
		q := r.URL.Query()
		if q.Get("error") != "" {
			fail("Anmeldung bei " + p.Label + " abgebrochen.")
			return
		}
		if err != nil || st.Provider != p.Key || st.State == "" || q.Get("state") != st.State {
			fail("Die Anmeldung ist abgelaufen – bitte noch einmal versuchen.")
			return
		}
		var opts []oauth2.AuthCodeOption
		if p.pkce {
			opts = append(opts, oauth2.VerifierOption(st.Verifier))
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		tok, err := p.cfg.Exchange(ctx, q.Get("code"), opts...)
		if err != nil {
			log.Printf("Anmeldung %s: %v", p.Key, err)
			fail(p.Label + " hat die Anmeldung nicht bestätigt.")
			return
		}
		sub, err := p.fetchSubject(ctx, tok)
		if err != nil {
			log.Printf("Anmeldung %s: %v", p.Key, err)
			fail(p.Label + " hat keine Nutzerkennung geliefert.")
			return
		}

		if st.Link {
			me, err := currentPlayer(r, pool)
			if err != nil {
				fail("Zum Verknüpfen bitte zuerst anmelden.")
				return
			}
			ok, err := store.LinkIdentity(r.Context(), pool, me.ID, p.Key, sub)
			if err != nil {
				serverError(w, err)
				return
			}
			if !ok {
				fail("Dieses " + p.Label + "-Konto gehört schon zu einem anderen Spieler, oder du hast bereits ein anderes verknüpft.")
				return
			}
			http.Redirect(w, r, "/play/?linked="+p.Key, http.StatusFound)
			return
		}

		playerID, err := store.PlayerByIdentity(r.Context(), pool, p.Key, sub)
		switch {
		case errors.Is(err, store.ErrNotFound):
			token, err := store.CreatePending(r.Context(), pool, p.Key, sub)
			if err != nil {
				serverError(w, err)
				return
			}
			auth.setCookie(w, signupCookie, token, "/api/auth/", store.PendingTTL)
			http.Redirect(w, r, "/play/?signup=1", http.StatusFound)
		case err != nil:
			serverError(w, err)
		default:
			if !startSession(w, r, pool, playerID) {
				return
			}
			http.Redirect(w, r, "/play/", http.StatusFound)
		}
	})

	// Angefangene Erstanmeldung (für das Namensformular).
	mux.HandleFunc("GET /api/auth/pending", func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(signupCookie)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "keine Erstanmeldung"})
			return
		}
		prov, _, err := store.Pending(r.Context(), pool, c.Value)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Erstanmeldung abgelaufen – bitte noch einmal anmelden"})
			return
		}
		label := prov
		if p := auth.providers[prov]; p != nil {
			label = p.Label
		}
		writeJSON(w, http.StatusOK, providerView{prov, label})
	})

	// Erstanmeldung abschließen: Spielernamen wählen, Konto anlegen, anmelden.
	mux.HandleFunc("POST /api/auth/signup", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
		}
		if !decode(w, r, &req) {
			return
		}
		c, err := r.Cookie(signupCookie)
		if err != nil {
			clientError(w, "Erstanmeldung abgelaufen – bitte noch einmal anmelden")
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" || utf8.RuneCountInString(name) > 40 {
			clientError(w, "Name fehlt oder ist zu lang (höchstens 40 Zeichen)")
			return
		}
		var p *store.Player
		err = inTx(r.Context(), pool, func(tx pgx.Tx) error {
			prov, sub, err := store.Pending(r.Context(), tx, c.Value)
			if err != nil {
				return userErr("Erstanmeldung abgelaufen – bitte noch einmal anmelden")
			}
			p, err = store.CreatePlayerWithIdentity(r.Context(), tx, name, prov, sub)
			if errors.Is(err, store.ErrNameTaken) {
				return userErr("Der Name „%s“ ist schon vergeben", name)
			}
			if err != nil {
				return err
			}
			return store.DeletePending(r.Context(), tx, c.Value)
		})
		if err != nil {
			writeErr(w, err)
			return
		}
		auth.clearCookie(w, signupCookie, "/api/auth/")
		if startSession(w, r, pool, p.ID) {
			writeJSON(w, http.StatusOK, p)
		}
	})

	mux.HandleFunc("POST /api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookie); err == nil {
			if err := store.DeleteSession(r.Context(), pool, c.Value); err != nil {
				serverError(w, err)
				return
			}
		}
		auth.clearCookie(w, sessionCookie, "/")
		w.WriteHeader(http.StatusNoContent)
	})

	// Verknüpfte Anbieter (Nutzerkonto).
	mux.HandleFunc("GET /api/auth/identities", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		linked, err := store.Identities(r.Context(), pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"linked": linked, "providers": providerList()})
	}))

	mux.HandleFunc("DELETE /api/auth/identities/{provider}", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		ok, err := store.UnlinkIdentity(r.Context(), pool, p.ID, r.PathValue("provider"))
		if err != nil {
			serverError(w, err)
			return
		}
		if !ok {
			clientError(w, "Die letzte Anmeldemöglichkeit lässt sich nicht lösen")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

// startSession meldet den Spieler an (Sitzung + Cookie).
func startSession(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, playerID int) bool {
	token, err := store.CreateSession(r.Context(), pool, playerID)
	if err != nil {
		serverError(w, err)
		return false
	}
	// Das Cookie lebt lange; ob die Sitzung gilt, entscheidet die Datenbank (SessionTTL, verlängert bei Nutzung).
	auth.setCookie(w, sessionCookie, token, "/", 400*24*time.Hour)
	return true
}
