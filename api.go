package main

// What the page asks for.

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"time"

	"ink-ledger/tos"
)

type supplyView struct {
	Key     string     `json:"key"`
	Kind    string     `json:"kind"`
	Color   string     `json:"color,omitempty"`
	Name    string     `json:"name"`
	Level   float64    `json:"level"` // -1 not known, -3 something left
	Guess   bool       `json:"guess,omitempty"`
	Low     bool       `json:"low,omitempty"`
	Empty   bool       `json:"empty,omitempty"`
	Media   string     `json:"media,omitempty"`
	Sheets  int        `json:"sheets,omitempty"`
	Began   *time.Time `json:"began,omitempty"`
	Look    Outlook    `json:"look"`
	Total   *Outlook   `json:"total,omitempty"` // with the spares
	Life    int        `json:"life,omitempty"`
	Spares  int        `json:"spares"`
	Offers  []Offer    `json:"offers,omitempty"`
	Choices []Choice   `json:"choices,omitempty"`
	Each    float64    `json:"each,omitempty"`
}

type printerView struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Model    string       `json:"model"`
	Address  string       `json:"address"`
	Custom   bool         `json:"custom,omitempty"` // a community name of its own
	Added    time.Time    `json:"added"`
	Seen     *time.Time   `json:"seen"`
	Silent   int          `json:"silent"`
	Trouble  string       `json:"trouble,omitempty"`
	Stranger string       `json:"stranger,omitempty"`
	Pages    int          `json:"pages"` // the printer's own counter, -1 none
	Source   string       `json:"source,omitempty"`
	Supplies []supplyView `json:"supplies"`
	Trays    []supplyView `json:"trays"`
	Now      []Spell      `json:"now"` // faults that are open
	Watched  int          `json:"watched"`
}

func round2(f float64) float64 { return float64(int(finite(f)*1e5+0.5)) / 1e5 }

func (w *Watch) view(p *Printer, now time.Time) printerView {
	v := printerView{ID: p.ID, Name: p.Name, Model: p.Model, Address: p.Place.String(), Custom: p.Place.Community != "", Added: p.Added, Silent: p.Silent, Trouble: p.Trouble,
		Stranger: p.Stranger, Pages: p.Pages.Raw, Source: p.Source, Supplies: []supplyView{}, Trays: []supplyView{}, Now: []Spell{}, Watched: len(p.dailyPages(400, now))}
	if !p.Seen.IsZero() {
		v.Seen = &p.Seen
	}
	one := func(t *Track) supplyView {
		s := supplyView{Key: t.Key, Kind: t.Kind, Color: t.Color, Name: t.Name, Level: t.Level, Low: t.Low, Empty: t.Empty, Media: t.Media, Sheets: t.Sheet, Began: t.Began,
			Look: p.outlook(t, now), Spares: t.Spares, Offers: t.Offers, Choices: p.choices(t, now), Life: p.life(t), Each: round2(p.each(t, now))}
		if level, _, ok := p.guess(t); ok {
			s.Level, s.Guess = level, true
		}
		if t.Spares > 0 {
			o := p.outlookWith(t, now, t.Spares)
			s.Total = &o
		}
		for i := range s.Choices {
			s.Choices[i].Page = round2(s.Choices[i].Page)
		}
		return s
	}
	for _, t := range p.Tracks {
		if !t.Gone {
			v.Supplies = append(v.Supplies, one(t))
		}
	}
	for _, t := range p.Trays {
		if !t.Gone {
			s := one(t)
			s.Choices, s.Offers = nil, nil
			v.Trays = append(v.Trays, s)
		}
	}
	for _, s := range p.Spells {
		if s.To == nil {
			v.Now = append(v.Now, s)
		}
	}
	return v
}

func (w *Watch) shown() []*Printer {
	if len(w.printers) == 0 {
		return w.sample
	}
	return w.printers
}

func (w *Watch) find(id string) *Printer {
	for _, p := range w.shown() {
		if p.ID == id {
			return p
		}
	}
	return nil
}

const listed = 14 // changes and faults on the page; the file has all

type month struct {
	M     string `json:"m"`
	Pages int    `json:"pages"`
	Color int    `json:"color"`
	Part  bool   `json:"part,omitempty"` // watched for only a part of it
}

// months adds up the days of the book. A gap between two readings is spread evenly.
func (p *Printer) months() []month {
	var out []month
	at := func(m string) *month {
		if n := len(out); n == 0 || out[n-1].M != m {
			out = append(out, month{M: m})
		}
		return &out[len(out)-1]
	}
	var pages, color, before, beforeC float64
	var last time.Time
	sums := map[string][2]float64{}
	for i, x := range p.Days {
		d, err := time.Parse(time.DateOnly, x.D)
		if err != nil {
			continue
		}
		if i > 0 && !last.IsZero() {
			n := max(1, int(d.Sub(last).Hours()/24+0.5))
			pages, color = max(0, float64(x.P)-before)/float64(n), max(0, float64(x.C)-beforeC)/float64(n)
			for k := range n {
				m := last.AddDate(0, 0, k+1).Format("2006-01")
				s := sums[m]
				sums[m] = [2]float64{s[0] + pages, s[1] + color}
				at(m)
			}
		} else {
			at(d.Format("2006-01")).Part = d.Day() > 1
		}
		last, before, beforeC = d, float64(x.P), float64(x.C)
	}
	for i := range out {
		s := sums[out[i].M]
		out[i].Pages, out[i].Color = int(s[0]+0.5), int(s[1]+0.5)
	}
	return out
}

func (w *Watch) ledger(p *Printer, now time.Time, all bool) map[string]any {
	recent := p.dailyPages(30, now)
	sum := 0.0
	for _, v := range recent {
		sum += v
	}
	perDay := -1.0
	if len(recent) >= 3 {
		perDay = round1(sum / float64(len(recent)))
	}
	today := 0
	if n := len(p.Days); n > 1 && p.Days[n-1].D == now.Format(time.DateOnly) {
		today = p.Days[n-1].P - p.Days[n-2].P
	}
	months := p.months()
	if n := len(months); n > 24 {
		months = months[n-24:]
	}
	year := now.AddDate(-1, 0, 0)
	perYear := map[string]int{}
	for _, c := range p.Changes {
		if c.When.After(year) {
			perYear[c.Key]++
		}
	}
	type used struct {
		Key  string  `json:"key"`
		Year float64 `json:"year"` // full cartridges a year at the pace of the days watched
	}
	pace := []used{}
	for _, t := range p.Tracks {
		if percent, _, days := p.used365(t, now); !t.Gone && t.Level >= 0 && days >= 60 && percent >= 5 {
			pace = append(pace, used{t.Key, round1(percent / float64(days) * 365 / 100)})
		}
	}
	c := p.cost(now)
	c.Page, c.Wasted = round2(c.Page), round2(c.Wasted)
	out := map[string]any{"id": p.ID, "name": p.Name, "months": months, "perDay": perDay, "today": today, "cost": c, "changedYear": perYear, "pace": pace, "watched": len(p.dailyPages(365, now)),
		"hasColor": p.Color.Raw >= 0, "hasPages": p.Pages.Raw >= 0}
	changes, spells := slices.Clone(p.Changes), slices.Clone(p.Spells)
	slices.Reverse(changes)
	slices.SortStableFunc(spells, func(a, b Spell) int { return cmp.Compare(b.From.Unix(), a.From.Unix()) })
	if !all {
		out["moreChanges"], out["moreFaults"] = max(0, len(changes)-listed), max(0, len(spells)-listed)
		changes, spells = changes[:min(listed, len(changes))], spells[:min(listed, len(spells))]
	} else {
		out["days"] = p.Days
	}
	if changes == nil {
		changes = []Change{}
	}
	if spells == nil {
		spells = []Spell{}
	}
	out["changes"], out["faults"] = changes, spells
	return out
}

// handler answers the page.
func (w *Watch) handler(ctx context.Context) http.Handler {
	m := http.NewServeMux()
	ok := func(rw http.ResponseWriter) { tos.Reply(rw, 200, map[string]bool{"ok": true}) }
	locked := func(f func(http.ResponseWriter, *http.Request)) func(http.ResponseWriter, *http.Request) {
		return func(rw http.ResponseWriter, r *http.Request) { w.mu.Lock(); defer w.mu.Unlock(); f(rw, r) }
	}
	// A change of the book that must be on disk before the page says so.
	kept := func(rw http.ResponseWriter, p *Printer) {
		if err := w.save(p); err != nil {
			tos.Fail(rw, 500, "noSave")
			return
		}
		ok(rw)
	}
	mine := func(rw http.ResponseWriter, r *http.Request) *Printer {
		p := w.find(r.PathValue("id"))
		if p == nil {
			tos.Fail(rw, 404, "gone")
		} else if p.Sample {
			tos.Fail(rw, 409, "sample")
			p = nil
		}
		return p
	}

	m.HandleFunc("GET /state", locked(func(rw http.ResponseWriter, r *http.Request) {
		now := w.now()
		list := []printerView{}
		for _, p := range w.shown() {
			list = append(list, w.view(p, now))
		}
		nets := []string{}
		for _, n := range ownNets() {
			nets = append(nets, n.Masked().String())
		}
		tos.Reply(rw, 200, map[string]any{"now": now, "today": now.Format(time.DateOnly), "settings": w.settings, "printers": list, "nets": nets, "damaged": w.damaged, "noSave": w.noSave,
			"sample": len(w.printers) == 0 && len(w.sample) > 0, "full": len(w.printers) >= maxPrinters})
	}))

	m.HandleFunc("GET /ledger/{id}", locked(func(rw http.ResponseWriter, r *http.Request) {
		if p := w.find(r.PathValue("id")); p != nil {
			tos.Reply(rw, 200, w.ledger(p, w.now(), r.URL.Query().Get("all") == "1"))
			return
		}
		tos.Fail(rw, 404, "gone")
	}))

	m.HandleFunc("POST /printers", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Address, Community string
			Anyway             bool // keep an address that does not answer yet
		}
		if !tos.Body(rw, r, &in) {
			return
		}
		at, good := parsePlace(in.Address)
		if !good || len(in.Community) > 64 {
			tos.Fail(rw, 400, "address")
			return
		}
		at.Community = in.Community
		limit, cancel := context.WithTimeout(ctx, 16*time.Second)
		defer cancel()
		w.mu.Lock()
		full := len(w.printers) >= maxPrinters
		ask := w.ask
		w.mu.Unlock()
		if full {
			tos.Fail(rw, 409, "full")
			return
		}
		s := ask(limit, &at)
		if s.Err != nil && (!in.Anyway || trouble(s.Err) != "silent") {
			tos.Fail(rw, 422, trouble(s.Err))
			return
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		now := w.now()
		p := newPrinter(newID(), at.Host, at, now)
		if s.Err != nil {
			p.silence(now, trouble(s.Err))
		} else {
			first := p.pick(s, now)
			for _, q := range w.printers {
				if q.Identity != "" && (s.IPP != nil && s.IPP.Identity == q.Identity || s.SNMP != nil && s.SNMP.Identity == q.Identity) {
					tos.Fail(rw, 409, "twice")
					return
				}
			}
			if n := niceName(first); n != "" {
				p.Name = n
			}
			p.take(first, now)
		}
		if err := w.save(p); err != nil {
			tos.Fail(rw, 500, "noSave")
			return
		}
		w.printers = append(w.printers, p)
		w.sample = nil
		tos.Reply(rw, 200, map[string]string{"id": p.ID})
	})

	m.HandleFunc("PUT /printers/{id}", locked(func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Name, Address, Community string }
		if !tos.Body(rw, r, &in) {
			return
		}
		p := mine(rw, r)
		if p == nil {
			return
		}
		at, good := parsePlace(in.Address)
		name := trim(in.Name, 60)
		if !good || name == "" || len(in.Community) > 64 {
			tos.Fail(rw, 400, "address")
			return
		}
		at.Community = in.Community
		if at.Community == "" && p.Place.Host == at.Host {
			at.Community = p.Place.Community
		}
		p.Name = name
		if at.String() != p.Place.String() || at.Community != p.Place.Community {
			p.Place, p.Tried, p.Stranger = at, time.Time{}, ""
			w.poke()
		}
		p.rev++
		kept(rw, p)
	}))

	m.HandleFunc("DELETE /printers/{id}", locked(func(rw http.ResponseWriter, r *http.Request) {
		p := mine(rw, r)
		if p == nil {
			return
		}
		if err := os.Remove(w.file(p)); err != nil && !errors.Is(err, os.ErrNotExist) {
			tos.Fail(rw, 500, "noSave")
			return
		}
		w.printers = slices.DeleteFunc(w.printers, func(q *Printer) bool { return q == p })
		ok(rw)
	}))

	// The printer at this address is another one and the user says that is right.
	m.HandleFunc("POST /printers/{id}/accept", locked(func(rw http.ResponseWriter, r *http.Request) {
		if p := mine(rw, r); p != nil {
			p.Identity, p.Stranger, p.Tried = "", "", time.Time{}
			w.poke()
			kept(rw, p)
		}
	}))

	m.HandleFunc("POST /printers/{id}/ask", func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		p := mine(rw, r)
		if p == nil {
			w.mu.Unlock()
			return
		}
		free := !p.busy
		p.busy = true
		w.mu.Unlock()
		if free {
			w.visit(ctx, p)
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		tos.Reply(rw, 200, map[string]bool{"answered": p.Silent == 0})
	})

	m.HandleFunc("PUT /printers/{id}/supply", locked(func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Key    string
			Spares int
			Offers []Offer
		}
		if !tos.Body(rw, r, &in) {
			return
		}
		p := mine(rw, r)
		if p == nil {
			return
		}
		t := p.track(in.Key)
		if t == nil || in.Spares < 0 || in.Spares > 50 || len(in.Offers) > 4 {
			tos.Fail(rw, 400, "value")
			return
		}
		for i := range in.Offers {
			o := &in.Offers[i]
			o.Name = trim(o.Name, 60)
			if finite(o.Price) != o.Price || o.Price < 0 || o.Price > 1e8 || o.Pages < 0 || o.Pages > 1e7 {
				tos.Fail(rw, 400, "value")
				return
			}
		}
		t.Spares, t.Offers = in.Spares, in.Offers
		p.rev++
		kept(rw, p)
	}))

	m.HandleFunc("POST /printers/{id}/changed", locked(func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Key, On string }
		if !tos.Body(rw, r, &in) {
			return
		}
		p := mine(rw, r)
		if p == nil {
			return
		}
		t := p.track(in.Key)
		when, err := time.ParseInLocation(time.DateOnly, in.On, time.Local)
		now := w.now()
		if t == nil || err != nil || when.After(now) || now.Sub(when) > 10*366*24*time.Hour {
			tos.Fail(rw, 400, "value")
			return
		}
		if in.On == now.Format(time.DateOnly) {
			when = now
		}
		p.changedOn(t, when)
		kept(rw, p)
	}))

	// Taking back a change that was not one.
	m.HandleFunc("POST /printers/{id}/unchange", locked(func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Key  string
			When time.Time
		}
		if !tos.Body(rw, r, &in) {
			return
		}
		p := mine(rw, r)
		if p == nil {
			return
		}
		p.Changes = slices.DeleteFunc(p.Changes, func(c Change) bool { return c.Key == in.Key && c.When.Equal(in.When) })
		if t := p.track(in.Key); t != nil && t.Began != nil && t.Began.Equal(in.When) {
			t.Began, t.AtPages = nil, 0
			for _, c := range p.Changes {
				if c.Key == in.Key {
					at := c.When
					t.Began, t.AtPages = &at, p.pagesOn(at)
				}
			}
		}
		p.rev++
		kept(rw, p)
	}))

	m.HandleFunc("PUT /settings", locked(func(rw http.ResponseWriter, r *http.Request) {
		in := w.settings
		if !tos.Body(rw, r, &in) {
			return
		}
		if !in.sound() {
			tos.Fail(rw, 400, "value")
			return
		}
		if err := tos.Save(w.dir+"/settings.json", in); err != nil {
			tos.Fail(rw, 500, "noSave")
			return
		}
		w.settings = in
		ok(rw)
	}))

	m.HandleFunc("POST /sample", locked(func(rw http.ResponseWriter, r *http.Request) {
		if len(w.printers) == 0 {
			w.sample = samplePrinters(w.now())
		}
		ok(rw)
	}))
	m.HandleFunc("DELETE /sample", locked(func(rw http.ResponseWriter, r *http.Request) { w.sample = nil; ok(rw) }))

	m.HandleFunc("POST /scan", locked(func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Net string }
		if !tos.Body(rw, r, &in) {
			return
		}
		if w.scan != nil {
			w.scan.mu.Lock()
			running := w.scan.Running
			w.scan.mu.Unlock()
			if running {
				ok(rw)
				return
			}
		}
		nets := ownNets()
		i := slices.IndexFunc(nets, func(n netip.Prefix) bool { return n.Masked().String() == in.Net })
		if i < 0 {
			tos.Fail(rw, 400, "net")
			return
		}
		run, stop := context.WithCancel(ctx)
		s := &Scan{Net: in.Net, All: 254, Running: true, Found: []Found{}, stop: stop}
		w.scan = s
		go s.run(run, nets[i], probe)
		ok(rw)
	}))
	m.HandleFunc("GET /scan", locked(func(rw http.ResponseWriter, r *http.Request) {
		if w.scan == nil {
			tos.Reply(rw, 200, map[string]any{"asked": 0})
			return
		}
		w.scan.mu.Lock()
		defer w.scan.mu.Unlock()
		found := slices.Clone(w.scan.Found)
		for i := range found {
			f := &found[i]
			for _, p := range w.printers {
				same := p.Identity != "" && f.Identity == p.Identity
				if same || p.Place.Host == f.Address {
					f.Known, f.Moved = p.Name, same && p.Place.Host != f.Address
				}
			}
		}
		slices.SortFunc(found, func(a, b Found) int {
			x, _ := netip.ParseAddr(a.Address)
			y, _ := netip.ParseAddr(b.Address)
			return x.Compare(y)
		})
		tos.Reply(rw, 200, map[string]any{"net": w.scan.Net, "asked": w.scan.Asked, "all": w.scan.All, "running": w.scan.Running, "found": found})
	}))
	m.HandleFunc("DELETE /scan", locked(func(rw http.ResponseWriter, r *http.Request) {
		if w.scan != nil {
			w.scan.stop()
		}
		ok(rw)
	}))
	return m
}
