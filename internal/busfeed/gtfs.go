package busfeed

import (
	"archive/zip"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"trainsimulator/internal/geo"
)

// FromGTFS wertet einen GTFS-Fahrplan aus (Verzeichnis oder ZIP-Datei): alle Busfahrten (route_type 3 bzw. 700–799)
// und Fährfahrten (4 bzw. 1000–1299, ohne die nach fe.Skip) am Stichtag day (JJJJMMTT). Leer = der
// Dienstag mit den meisten Busfahrten in den ersten acht Wochen der Gültigkeit (ein Schultag ohne
// Ferien; manche Unternehmen liefern nur wenige Monate). Liefert auch den verwendeten Stichtag.
func FromGTFS(dir, day string, fe Ferries, stations []Station) (map[int]Result, string, error) {
	type lineInfo struct {
		name  string
		ferry bool
	}
	lineOf := map[string]lineInfo{}
	if err := readCSV(dir, "routes.txt", func(get func(string) string) {
		rt, _ := strconv.Atoi(get("route_type"))
		name := get("agency_id") + "|" + get("route_short_name")
		switch {
		case rt == 3 || (rt >= 700 && rt < 800):
			lineOf[get("route_id")] = lineInfo{name, false}
		case rt == 4 || (rt >= 1000 && rt < 1300):
			lineOf[get("route_id")] = lineInfo{name, true}
		}
	}); err != nil {
		return nil, "", err
	}
	type tripInfo struct {
		line    lineInfo
		service string
	}
	tripsOf := map[string]tripInfo{}
	perService := map[string]int{}
	if err := readCSV(dir, "trips.txt", func(get func(string) string) {
		if l, ok := lineOf[get("route_id")]; ok {
			tripsOf[get("trip_id")] = tripInfo{l, get("service_id")}
			perService[get("service_id")]++
		}
	}); err != nil {
		return nil, "", err
	}
	cal, err := loadCalendar(dir)
	if err != nil {
		return nil, "", err
	}
	if day == "" {
		day = cal.busiestTuesday(perService)
		if day == "" {
			return nil, "", errors.New("kein Dienstag mit Busfahrten im Fahrplan")
		}
	}
	active, err := cal.activeOn(day)
	if err != nil {
		return nil, "", err
	}
	tripLine := map[string]lineInfo{}
	for id, t := range tripsOf {
		if active[t.service] {
			tripLine[id] = t.line
		}
	}

	ix := newIndex(stations)
	stopIdx := map[string]int{}
	skipStop := map[int]bool{} // Anleger einer Insel mit Fährhafen
	if err := readCSV(dir, "stops.txt", func(get func(string) string) {
		lat, err1 := strconv.ParseFloat(get("stop_lat"), 64)
		lon, err2 := strconv.ParseFloat(get("stop_lon"), 64)
		if err1 == nil && err2 == nil {
			p := geo.Point{Lon: lon, Lat: lat}
			i := ix.addStop(p)
			stopIdx[get("stop_id")] = i
			if fe.skip(p) {
				skipStop[i] = true
			}
		}
	}); err != nil {
		return nil, "", err
	}
	byID := map[string]*trip{}
	var trips []*trip
	dropped := map[*trip]bool{}
	if err := readCSV(dir, "stop_times.txt", func(get func(string) string) {
		id := get("trip_id")
		l, ok := tripLine[id]
		if !ok {
			return
		}
		si, ok := stopIdx[get("stop_id")]
		if !ok {
			return
		}
		t := byID[id]
		if t == nil {
			t = &trip{line: l.name, ferry: l.ferry}
			byID[id] = t
			trips = append(trips, t)
		}
		if t.ferry && skipStop[si] {
			dropped[t] = true
		}
		t.stops = append(t.stops, si)
	}); err != nil {
		return nil, "", err
	}
	if len(dropped) > 0 {
		kept := trips[:0]
		for _, t := range trips {
			if !dropped[t] {
				kept = append(kept, t)
			}
		}
		trips = kept
	}
	ix.finish(trips)
	return ix.analyse(), day, nil
}

// calendar: Verkehrstage aus calendar.txt und calendar_dates.txt.
type calendar struct {
	weekly []calRow
	except map[string]map[string]bool // Datum → service_id → fährt (true) / fällt aus (false)
	lo, hi string
}

type calRow struct {
	service, start, end string
	days                [7]bool // Sonntag = 0 wie time.Weekday
}

func loadCalendar(dir string) (*calendar, error) {
	c := &calendar{except: map[string]map[string]bool{}, lo: "99999999", hi: "00000000"}
	names := [7]string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}
	err := readCSV(dir, "calendar.txt", func(get func(string) string) {
		r := calRow{service: get("service_id"), start: get("start_date"), end: get("end_date")}
		for i, n := range names {
			r.days[i] = get(n) == "1"
		}
		c.weekly = append(c.weekly, r)
		c.lo, c.hi = min(c.lo, r.start), max(c.hi, r.end)
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	err = readCSV(dir, "calendar_dates.txt", func(get func(string) string) {
		d := get("date")
		if c.except[d] == nil {
			c.except[d] = map[string]bool{}
		}
		c.except[d][get("service_id")] = get("exception_type") == "1"
		c.lo, c.hi = min(c.lo, d), max(c.hi, d)
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return c, nil
}

func (c *calendar) activeOn(day string) (map[string]bool, error) {
	t, err := time.Parse("20060102", day)
	if err != nil {
		return nil, fmt.Errorf("Stichtag %q: %w", day, err)
	}
	active := map[string]bool{}
	for _, r := range c.weekly {
		if r.days[t.Weekday()] && r.start <= day && day <= r.end {
			active[r.service] = true
		}
	}
	for s, on := range c.except[day] {
		active[s] = on
	}
	return active, nil
}

// busiestTuesday: der Dienstag mit den meisten Fahrten in den ersten acht Wochen der Gültigkeit.
func (c *calendar) busiestTuesday(perService map[string]int) string {
	t, err := time.Parse("20060102", c.lo)
	if err != nil {
		return ""
	}
	for t.Weekday() != time.Tuesday {
		t = t.AddDate(0, 0, 1)
	}
	best, bestN := "", 0
	for range 8 {
		day := t.Format("20060102")
		if day > c.hi {
			break
		}
		active, _ := c.activeOn(day)
		n := 0
		for s, on := range active {
			if on {
				n += perService[s]
			}
		}
		if n > bestN {
			best, bestN = day, n
		}
		t = t.AddDate(0, 0, 7)
	}
	return best
}

// openFile öffnet eine Datei des Feeds – aus einem Verzeichnis oder direkt aus der ZIP-Datei.
func openFile(src, name string) (io.ReadCloser, error) {
	if !strings.HasSuffix(strings.ToLower(src), ".zip") {
		return os.Open(filepath.Join(src, name))
	}
	z, err := zip.OpenReader(src)
	if err != nil {
		return nil, err
	}
	for _, zf := range z.File {
		if zf.Name == name {
			rc, err := zf.Open()
			if err != nil {
				z.Close()
				return nil, err
			}
			return zipFile{rc, z}, nil
		}
	}
	z.Close()
	return nil, fmt.Errorf("%s: %w", name, os.ErrNotExist)
}

type zipFile struct {
	io.ReadCloser
	z *zip.ReadCloser
}

func (f zipFile) Close() error { f.ReadCloser.Close(); return f.z.Close() }

// readCSV liest eine GTFS-Datei und ruft f für jede Zeile mit Zugriff nach Spaltennamen auf.
func readCSV(dir, name string, f func(get func(string) string)) error {
	fh, err := openFile(dir, name)
	if err != nil {
		return err
	}
	defer fh.Close()
	r := csv.NewReader(fh)
	r.ReuseRecord = true
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.TrimPrefix(h, string(rune(0xFEFF)))] = i // Byte-Order-Mark am Dateianfang
	}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		f(func(c string) string {
			if i, ok := col[c]; ok && i < len(rec) {
				return rec[i]
			}
			return ""
		})
	}
}
