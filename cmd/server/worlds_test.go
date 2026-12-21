package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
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

// Mehrere Welten: Portal und eine Welt als Testserver, ein nachgebauter Anbieter, ein eigenes
// Kontenverzeichnis (vorübergehende Datenbank). Erstanmeldung mit Welt und Namen, Übergabe an die Welt,
// erneutes Anmelden (gleich zur Welt), verbrauchter Schlüssel, Verknüpfen eines zweiten Anbieters,
// Name über alle Welten eindeutig, Konto löschen gibt den Namen frei.
// Braucht die Datenbank (DATABASE_URL); legt Testspieler an und löscht sie.
func TestWorldsPortalFlow(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL fehlt")
	}
	ctx := context.Background()
	game, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer game.Close()
	if err := store.MigrateGame(ctx, game); err != nil {
		t.Fatal(err)
	}
	// Verzeichnis in einer eigenen, vorübergehenden Datenbank
	dbName := fmt.Sprint("rt_accounts_test_", time.Now().UnixNano())
	if _, err := game.Exec(ctx, "CREATE DATABASE "+dbName+" TEMPLATE template0"); err != nil {
		t.Skip("Testdatenbank anlegen:", err)
	}
	defer func() { _, _ = game.Exec(ctx, "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)") }()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = dbName
	accounts, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer accounts.Close()
	if err := store.MigrateAccounts(ctx, accounts); err != nil {
		t.Fatal(err)
	}

	// Anbieter: fake und fake2 liefern je eine Kennung (subjects[pfad])
	stamp := fmt.Sprint(time.Now().UnixNano())
	subjects := map[string]string{"/user": "a" + stamp, "/user2": "b" + stamp}
	prov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"access_token":"tok","token_type":"bearer"}`)
		default:
			fmt.Fprintf(w, `{"id":%q}`, subjects[r.URL.Path])
		}
	}))
	defer prov.Close()

	portalMux, worldMux := http.NewServeMux(), http.NewServeMux()
	portal := httptest.NewServer(sameOrigin(portalMux))
	defer portal.Close()
	world := httptest.NewServer(sameOrigin(worldMux))
	defer world.Close()

	savedAuth, savedDir := auth, directory
	defer func() { auth, directory = savedAuth, savedDir }()
	auth = &authConfig{base: portal.URL, providers: map[string]*oauthProvider{}}
	for _, k := range []string{"fake", "fake2"} {
		path := map[string]string{"fake": "/user", "fake2": "/user2"}[k]
		auth.add(&oauthProvider{Key: k, Label: k, userURL: prov.URL + path, subject: idField("id"),
			cfg: oauth2.Config{ClientID: "id", ClientSecret: "secret",
				Endpoint: oauth2.Endpoint{AuthURL: prov.URL + "/authorize", TokenURL: prov.URL + "/token"}}})
	}
	w := store.World{ID: "test" + stamp, Name: "Testwelt", NameEn: "Test world", URL: world.URL, Open: true}
	if err := store.RegisterWorld(ctx, accounts, w); err != nil {
		t.Fatal(err)
	}
	directory = &worldDirectory{pool: accounts, world: w, portal: portal.URL}
	registerPortal(portalMux, accounts)
	registerAuthAPI(worldMux, game)

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func(method, target, body string) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(method, target, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res, string(b)
	}
	follow := func(res *http.Response) string { return res.Header.Get("Location") }
	// Anmeldung, beginnend in der Welt: Welt → Portal → Anbieter → Portal; liefert, wohin das Portal schickt
	login := func(provider, query string) string {
		t.Helper()
		res, _ := do("GET", world.URL+"/auth/login/"+provider+query, "")
		toPortal := follow(res)
		if !strings.HasPrefix(toPortal, portal.URL+"/auth/login/"+provider) {
			t.Fatalf("Welt schickt nicht ins Portal: %d %q", res.StatusCode, toPortal)
		}
		res, _ = do("GET", toPortal, "")
		loc, _ := url.Parse(follow(res))
		res, _ = do("GET", portal.URL+"/auth/callback/"+provider+"?code=c&state="+loc.Query().Get("state"), "")
		return follow(res)
	}
	signup := func(name string) (*http.Response, string) {
		return do("POST", portal.URL+"/api/portal/signup", fmt.Sprintf(`{"world":%q,"name":%q}`, w.ID, name))
	}
	var created []int
	defer func() {
		for _, id := range created {
			_ = store.DeletePlayer(ctx, game, id)
		}
	}()

	// Erstanmeldung: Seite „Welt wählen“, dann Welt und Name
	if got := login("fake", ""); got != "/en/world.html" {
		t.Fatalf("Erstanmeldung: Seite „Welt wählen“ erwartet, %q", got)
	}
	if res, body := do("GET", portal.URL+"/api/portal/pending", ""); res.StatusCode != http.StatusOK || !strings.Contains(body, `"fake"`) {
		t.Fatalf("pending: %d %s", res.StatusCode, body)
	}
	if _, body := do("GET", portal.URL+"/api/portal/worlds", ""); !strings.Contains(body, w.ID) {
		t.Fatalf("Welt fehlt in der Auswahl: %s", body)
	}
	name := "welten-test-" + stamp
	res, body := signup(name)
	var out struct{ URL string }
	if res.StatusCode != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil || !strings.HasPrefix(out.URL, world.URL+"/auth/handoff?t=") {
		t.Fatalf("signup: %d %s", res.StatusCode, body)
	}
	res, _ = do("GET", out.URL, "")
	if follow(res) != "/play/" {
		t.Fatalf("Übergabe: %d %q", res.StatusCode, follow(res))
	}
	playerID, err := store.PlayerByIdentity(ctx, game, "fake", subjects["/user"])
	if err != nil {
		t.Fatal("Spieler in der Welt nicht angelegt:", err)
	}
	created = append(created, playerID)
	if a, err := store.AccountOfPlayer(ctx, accounts, w.ID, playerID); err != nil || a.Name != name {
		t.Fatalf("Konto im Verzeichnis: %+v %v", a, err)
	}
	if res, _ := do("GET", world.URL+"/api/auth/identities", ""); res.StatusCode != http.StatusOK {
		t.Fatalf("in der Welt angemeldet erwartet: %d", res.StatusCode)
	}
	// verbrauchter Schlüssel
	if res, _ := do("GET", out.URL, ""); !strings.Contains(follow(res), "auth_error=auth.expired") {
		t.Errorf("Schlüssel zweimal eingelöst: %q", follow(res))
	}

	// Abmelden, erneut anmelden: gleich zur Welt
	do("POST", world.URL+"/api/auth/logout", "")
	got := login("fake", "")
	if !strings.HasPrefix(got, world.URL+"/auth/handoff?t=") {
		t.Fatalf("bekanntes Konto: %q", got)
	}
	if res, _ := do("GET", got, ""); follow(res) != "/play/" {
		t.Fatalf("zweite Übergabe: %q", follow(res))
	}
	// /play/ im Portal führt zur Welt dieses Browsers
	if res, _ := do("GET", portal.URL+"/play/?x=1", ""); follow(res) != world.URL+"/play/?x=1" {
		t.Errorf("Portal /play/: %q", follow(res))
	}

	// zweiten Anbieter verknüpfen
	got = login("fake2", "?link=1")
	if !strings.HasPrefix(got, world.URL+"/auth/handoff?t=") {
		t.Fatalf("Verknüpfen: %q", got)
	}
	if res, _ := do("GET", got, ""); follow(res) != "/play/?linked=fake2" {
		t.Fatalf("Verknüpfen in der Welt: %q", follow(res))
	}
	if _, body := do("GET", world.URL+"/api/auth/identities", ""); !strings.Contains(body, "fake2") {
		t.Errorf("fake2 nicht verknüpft: %s", body)
	}
	if a, err := store.AccountByIdentity(ctx, accounts, "fake2", subjects["/user2"]); err != nil || a.Name != name {
		t.Errorf("fake2 nicht im Verzeichnis: %+v %v", a, err)
	}

	// Ein neuer Spieler bekommt denselben Namen nicht
	do("POST", world.URL+"/api/auth/logout", "")
	subjects["/user"] = "c" + stamp
	if got := login("fake", ""); got != "/en/world.html" {
		t.Fatalf("zweite Erstanmeldung: %q", got)
	}
	if res, body := signup(name); res.StatusCode != http.StatusBadRequest || !strings.Contains(body, "err.nameTaken") {
		t.Errorf("Name doppelt: %d %s", res.StatusCode, body)
	}
	// Konto löschen gibt den Namen frei (wie DELETE /api/account)
	if err := store.DeletePlayer(ctx, game, playerID); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteAccountOf(ctx, accounts, w.ID, playerID); err != nil {
		t.Fatal(err)
	}
	res, body = signup(name)
	if res.StatusCode != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil {
		t.Fatalf("Name nach dem Löschen: %d %s", res.StatusCode, body)
	}
	if res, _ := do("GET", out.URL, ""); follow(res) != "/play/" {
		t.Fatalf("Übergabe neues Konto: %q", follow(res))
	}
	if id, err := store.PlayerByIdentity(ctx, game, "fake", subjects["/user"]); err == nil {
		created = append(created, id)
	} else {
		t.Error("neuer Spieler fehlt:", err)
	}
}

// Abgleich beim Umstieg: Spieler der Welt kommen ins Verzeichnis, ein Name, den eine andere Welt schon
// hat, wird übersprungen; ein zweiter Lauf ändert nichts.
func TestSyncWorldPlayers(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL fehlt")
	}
	ctx := context.Background()
	game, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer game.Close()
	dbName := fmt.Sprint("rt_accounts_test_", time.Now().UnixNano())
	if _, err := game.Exec(ctx, "CREATE DATABASE "+dbName+" TEMPLATE template0"); err != nil {
		t.Skip("Testdatenbank anlegen:", err)
	}
	defer func() { _, _ = game.Exec(ctx, "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)") }()
	cfg, _ := pgxpool.ParseConfig(dsn)
	cfg.ConnConfig.Database = dbName
	accounts, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer accounts.Close()
	if err := store.MigrateAccounts(ctx, accounts); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		if err := store.RegisterWorld(ctx, accounts, store.World{ID: id, Name: id, URL: "https://" + id}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.CreateAccount(ctx, accounts, "Max", "b", "osm", "99"); err != nil {
		t.Fatal(err)
	}
	players := []store.SyncPlayer{
		{ID: 1, Name: "Anna", Identities: [][2]string{{"osm", "1"}, {"google", "g1"}}},
		{ID: 2, Name: "Max", Identities: [][2]string{{"osm", "2"}}},  // Name gehört Welt b
		{ID: 3, Name: "Ole", Identities: [][2]string{{"osm", "99"}}}, // Anmeldung gehört Welt b
	}
	added, skipped, err := store.SyncWorldPlayers(ctx, accounts, "a", players)
	if err != nil {
		t.Fatal(err)
	}
	if added != 2 || fmt.Sprint(skipped) != "[Max Ole (osm)]" {
		t.Errorf("eingetragen %d, übersprungen %v", added, skipped)
	}
	if a, err := store.AccountByIdentity(ctx, accounts, "google", "g1"); err != nil || a.Name != "Anna" || a.PlayerID == nil || *a.PlayerID != 1 {
		t.Errorf("Anna: %+v %v", a, err)
	}
	added, _, err = store.SyncWorldPlayers(ctx, accounts, "a", players)
	if err != nil || added != 0 {
		t.Errorf("zweiter Lauf: %d %v", added, err)
	}
	worlds, err := store.Worlds(ctx, accounts)
	if err != nil || len(worlds) != 2 || worlds[0].Players != 2 || worlds[1].Players != 1 {
		t.Errorf("Welten %+v %v", worlds, err)
	}
}
