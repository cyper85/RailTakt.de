package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"

	"trainsimulator/internal/store"
)

// Ganzer Anmeldeablauf gegen einen nachgebauten Anbieter: Erstanmeldung mit Namen, Abmelden, erneut
// anmelden, fremder state. Braucht die Datenbank (DATABASE_URL); legt einen Testspieler an und löscht ihn.
func TestOAuthFlow(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL fehlt")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := store.MigrateGame(ctx, pool); err != nil {
		t.Fatal(err)
	}

	subject := fmt.Sprint(time.Now().UnixNano())
	var verifierSeen string
	prov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_ = r.ParseForm()
			verifierSeen = r.Form.Get("code_verifier")
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"access_token":"tok","token_type":"bearer"}`)
		case "/user":
			if r.Header.Get("Authorization") != "Bearer tok" {
				http.Error(w, "nein", http.StatusUnauthorized)
				return
			}
			fmt.Fprintf(w, `{"user":{"id":%s}}`, subject)
		}
	}))
	defer prov.Close()

	mux := http.NewServeMux()
	app := httptest.NewServer(sameOrigin(mux))
	defer app.Close()
	saved := auth
	defer func() { auth = saved }()
	auth = &authConfig{base: app.URL, providers: map[string]*oauthProvider{}}
	auth.add(&oauthProvider{Key: "fake", Label: "Fake", pkce: true, userURL: prov.URL + "/user", subject: idField("user", "id"),
		cfg: oauth2.Config{ClientID: "id", ClientSecret: "secret",
			Endpoint: oauth2.Endpoint{AuthURL: prov.URL + "/authorize", TokenURL: prov.URL + "/token"}}})
	registerAuthAPI(mux, pool)

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func(method, path, body string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, app.URL+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	login := func() string {
		t.Helper()
		res := do("GET", "/auth/login/fake", "")
		loc, _ := url.Parse(res.Header.Get("Location"))
		if res.StatusCode != http.StatusFound || loc.Query().Get("code_challenge") == "" {
			t.Fatalf("Weg zum Anbieter: %d %s", res.StatusCode, loc)
		}
		res = do("GET", "/auth/callback/fake?code=c&state="+loc.Query().Get("state"), "")
		if verifierSeen == "" {
			t.Error("PKCE-Schlüssel fehlt beim Tausch")
		}
		return res.Header.Get("Location")
	}

	if got := login(); got != "/play/?signup=1" {
		t.Fatalf("Erstanmeldung erwartet, %q", got)
	}
	if res := do("GET", "/api/auth/pending", ""); res.StatusCode != http.StatusOK {
		t.Fatalf("pending: %d", res.StatusCode)
	}
	name := "oauth-test-" + subject
	if res := do("POST", "/api/auth/signup", `{"name":"`+name+`"}`); res.StatusCode != http.StatusOK {
		t.Fatalf("signup: %d", res.StatusCode)
	}
	playerID, err := store.PlayerByIdentity(ctx, pool, "fake", subject)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.DeletePlayer(ctx, pool, playerID) }()

	if res := do("GET", "/api/auth/identities", ""); res.StatusCode != http.StatusOK {
		t.Fatalf("angemeldet erwartet: %d", res.StatusCode)
	}
	if res := do("DELETE", "/api/auth/identities/fake", ""); res.StatusCode != http.StatusBadRequest {
		t.Errorf("letzte Anmeldung darf nicht lösbar sein: %d", res.StatusCode)
	}
	// fremde Seite darf nichts schreiben
	req, _ := http.NewRequest("POST", app.URL+"/api/auth/logout", nil)
	req.Header.Set("Origin", "https://evil.example")
	if res, _ := client.Do(req); res.StatusCode != http.StatusForbidden {
		t.Errorf("fremde Herkunft: %d", res.StatusCode)
	}
	do("POST", "/api/auth/logout", "")
	if res := do("GET", "/api/auth/identities", ""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("nach Abmelden: %d", res.StatusCode)
	}
	if got := login(); got != "/play/" {
		t.Fatalf("bekannter Spieler: %q", got)
	}
	if res := do("GET", "/api/auth/identities", ""); res.StatusCode != http.StatusOK {
		t.Fatalf("wieder angemeldet erwartet: %d", res.StatusCode)
	}
	// falscher state
	do("GET", "/auth/login/fake", "")
	res := do("GET", "/auth/callback/fake?code=c&state=falsch", "")
	if !strings.HasPrefix(res.Header.Get("Location"), "/play/?auth_error=") {
		t.Errorf("falscher state: %q", res.Header.Get("Location"))
	}
}
