package main

// The book: what is kept about each printer and how a new reading changes it.

import (
	"math"
	"slices"
	"strings"
	"time"
)

// Bounds. Older entries go first.
const (
	maxPrinters = 24
	keepDays    = 5 * 366 // one line a day
	keepChanges = 600
	keepSpells  = 1200
	keepTracks  = 48 // supplies that a printer ever had
)

// Offer is something in a shop, as the user typed it. The first one is what is
// in the printer now.
type Offer struct {
	Name  string  `json:"name"`
	Price float64 `json:"price"`
	Pages int     `json:"pages,omitempty"` // the number on the box
}

// Track follows one supply through its cartridges.
type Track struct {
	Supply
	Began   *time.Time `json:"began,omitempty"`   // when this cartridge was put in, if known
	AtPages int        `json:"atPages,omitempty"` // the page counter then
	Used    float64    `json:"used"`              // percent used up since the first reading, over all cartridges
	Gone    bool       `json:"gone,omitempty"`    // not in the last reading
	Offers  []Offer    `json:"offers,omitempty"`
	Spares  int        `json:"spares,omitempty"`
	Flip    bool       `json:"flip,omitempty"` // a waste box that counts how full it is
	Ups     int        `json:"ups,omitempty"`
	Downs   int        `json:"downs,omitempty"`
	Coarse  float64    `json:"coarse,omitempty"` // greatest common step of the levels seen
	Seen    []int      `json:"seen,omitempty"`   // up to 12 different levels
	Wait    *Wait      `json:"wait,omitempty"`
}

// Wait holds a surprising level until a second reading confirms it. Printers
// report zero or full for a moment while they start.
type Wait struct {
	Level float64   `json:"level"`
	Since time.Time `json:"since"`
}

type Change struct {
	Key    string    `json:"key"`
	Name   string    `json:"name"`
	When   time.Time `json:"when"`
	Left   float64   `json:"left"`            // percent left in the old one, -1 unknown
	Pages  int       `json:"pages,omitempty"` // printed with the old one, 0 unknown
	Manual bool      `json:"manual,omitempty"`
	Loose  bool      `json:"loose,omitempty"` // happened while the printer could not be asked
}

type Spell struct {
	Fault
	From  time.Time  `json:"from"`
	To    *time.Time `json:"to,omitempty"`
	Last  time.Time  `json:"last"`            // last reading that showed it
	Loose bool       `json:"loose,omitempty"` // ended while the printer was silent
}

type Day struct {
	D string             `json:"d"`
	P int                `json:"p"`           // pages since the first reading
	C int                `json:"c,omitempty"` // of these in colour
	U map[string]float64 `json:"u,omitempty"` // Track.Used
	L map[string]float64 `json:"l,omitempty"` // levels, for the export
}

// Counter follows a life counter that may be reset or replaced.
type Counter struct {
	Raw int `json:"raw"` // what the printer says, -1 never
	Sum int `json:"sum"` // since the first reading
}

func (c *Counter) read(n int) {
	switch {
	case n < 0:
		return
	case c.Raw >= 0 && n >= c.Raw:
		c.Sum += n - c.Raw
	}
	c.Raw = n
}

type Printer struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"` // given by the user
	Place     Place     `json:"place"`
	Model     string    `json:"model"`
	Identity  string    `json:"identity,omitempty"`
	Source    string    `json:"source,omitempty"` // ipp or snmp, for supplies and trays
	Count     string    `json:"count,omitempty"`  // ipp or snmp, for pages
	Added     time.Time `json:"added"`
	Seen      time.Time `json:"seen"`   // last answer
	Tried     time.Time `json:"tried"`  // last question
	Silent    int       `json:"silent"` // questions without an answer since then
	Trouble   string    `json:"trouble,omitempty"`
	SourceOut time.Time `json:"sourceOut,omitempty"` // since when Source is missing while the other answers
	Stranger  string    `json:"stranger,omitempty"`  // another printer answers at this address
	Pages     Counter   `json:"pages"`
	Color     Counter   `json:"color"`
	Tracks    []*Track  `json:"tracks"`
	Trays     []*Track  `json:"trays"`
	Days      []Day     `json:"days"`
	Changes   []Change  `json:"changes"`
	Spells    []Spell   `json:"spells"`
	Sample    bool      `json:"-"`

	busy  bool
	again bool // a level waits for a second look
	dirty bool
	saved time.Time
	rev   int
	cache map[string]cached
}

func newPrinter(id, name string, at Place, now time.Time) *Printer {
	return &Printer{ID: id, Name: name, Place: at, Added: now, Pages: Counter{Raw: -1}, Color: Counter{Raw: -1}}
}

func (p *Printer) track(key string) *Track {
	for _, list := range [][]*Track{p.Tracks, p.Trays} {
		for _, t := range list {
			if t.Key == key {
				return t
			}
		}
	}
	return nil
}

// pick joins the two answers. Supplies, trays and pages always come from the
// same source, because the two may count differently.
func (p *Printer) pick(s Said, now time.Time) *Reading {
	better := func() string {
		switch {
		case s.IPP == nil:
			return "snmp"
		case s.SNMP == nil:
			return "ipp"
		case known(s.SNMP.Supplies) > known(s.IPP.Supplies), known(s.SNMP.Supplies) == known(s.IPP.Supplies) && len(s.SNMP.Supplies) > len(s.IPP.Supplies):
			return "snmp"
		}
		return "ipp"
	}
	by := map[string]*Reading{"ipp": s.IPP, "snmp": s.SNMP}
	if p.Source == "" {
		p.Source = better()
	}
	if by[p.Source] == nil || len(by[p.Source].Supplies) == 0 && len(by[better()].Supplies) > 0 {
		if p.SourceOut.IsZero() {
			p.SourceOut = now
		}
		if now.Sub(p.SourceOut) > 24*time.Hour { // it will not come back: the printer's settings were changed
			p.Source, p.Count, p.SourceOut = better(), "", time.Time{}
			p.Pages.Raw, p.Color.Raw = -1, -1 // the other counter may stand elsewhere
		}
	} else {
		p.SourceOut = time.Time{}
	}
	out := Reading{Pages: -1, Color: -1}
	if r := by[p.Source]; r != nil {
		out = *r
	}
	if p.Count == "" {
		for _, k := range []string{"snmp", "ipp"} {
			if r := by[k]; r != nil && r.Pages >= 0 {
				p.Count = k
				break
			}
		}
	}
	out.Pages, out.Color = -1, -1
	if r := by[p.Count]; r != nil {
		out.Pages, out.Color = r.Pages, r.Color
	}
	if out.Color < 0 && s.IPP != nil {
		out.Color = s.IPP.Color
	}
	out.Faults = nil
	for _, r := range []*Reading{s.IPP, s.SNMP} {
		if r == nil {
			continue
		}
		out.Stopped = out.Stopped || r.Stopped
		for _, f := range r.Faults {
			out.addFault(f.Code, f.Detail)
		}
		for _, to := range []*string{&out.Model, &out.Name} {
			if from := map[*string]string{&out.Model: r.Model, &out.Name: r.Name}[to]; *to == "" {
				*to = from
			}
		}
	}
	// Two sources, two serial numbers: keep to one of them.
	out.Identity = ""
	for _, r := range []*Reading{s.IPP, s.SNMP} {
		if r != nil && r.Identity != "" && (out.Identity == "" || r.Identity == p.Identity) {
			out.Identity = r.Identity
		}
	}
	return &out
}

// strange tells whether both ways to know the printer name another one.
func (p *Printer) strange(s Said) bool {
	if p.Identity == "" {
		return false
	}
	other := false
	for _, r := range []*Reading{s.IPP, s.SNMP} {
		if r != nil && r.Identity != "" {
			if r.Identity == p.Identity {
				return false
			}
			other = r.Model != p.Model
		}
	}
	return other
}

func (p *Printer) silence(now time.Time, why string) {
	p.Tried, p.Trouble = now, why
	p.Silent++
	p.rev++
	// After a day without a word nobody can say when a fault ended.
	for i := range p.Spells {
		if s := &p.Spells[i]; s.To == nil && now.Sub(s.Last) > 24*time.Hour {
			end := s.Last
			s.To, s.Loose, p.dirty = &end, true, true
		}
	}
}

const surprise = 8 // percent; larger jumps wait for a second reading

// take writes a reading into the book. It returns true when something
// happened that must not be lost, or when a second look is needed soon.
func (p *Printer) take(r *Reading, now time.Time) (event, again bool) {
	silent := p.Silent > 1
	gap := now.Sub(p.Seen)
	p.Seen, p.Tried, p.Silent, p.Trouble, p.Stranger = now, now, 0, "", ""
	p.rev++
	if r.Model != "" {
		p.Model = r.Model
	}
	if p.Identity == "" {
		p.Identity = r.Identity
	}
	p.Pages.read(r.Pages)
	p.Color.read(r.Color)

	follow := func(list []*Track, now_ []Supply, paper bool) []*Track {
		if len(now_) == 0 {
			return list // the source did not answer this time
		}
		for _, t := range list {
			t.Gone = true
		}
		for _, s := range now_ {
			if paper {
				s.Key = "tray/" + s.Key
			}
			i := slices.IndexFunc(list, func(t *Track) bool { return t.Key == s.Key })
			if i < 0 {
				if len(list) >= keepTracks {
					continue
				}
				list = append(list, &Track{Supply: s, Coarse: s.Step})
				i = len(list) - 1
				list[i].see(s.Level)
				continue
			}
			t := list[i]
			t.Gone = false
			e, a := p.move(t, s, now, silent, gap, paper)
			event, again = event || e, again || a
		}
		return list
	}
	p.Tracks = follow(p.Tracks, r.Supplies, false)
	p.Trays = follow(p.Trays, r.Trays, true)
	if p.faults(r.Faults, now, silent) {
		event = true
	}
	p.today(now)
	p.dirty = true
	return event, again
}

// move takes a new level for a known supply.
func (p *Printer) move(t *Track, s Supply, now time.Time, silent bool, gap time.Duration, paper bool) (event, again bool) {
	if t.Flip && s.Level >= 0 {
		s.Level = 100 - s.Level
		s.Empty = s.Level == 0
	}
	old := t.Supply
	swapped := old.Mark != "" && s.Mark != "" && old.Mark != s.Mark
	settle := func() { t.Supply, t.Wait = s, nil }
	sure := func() bool { // the same surprise twice, at least a minute apart
		if t.Wait != nil && math.Abs(t.Wait.Level-s.Level) <= 3 && now.Sub(t.Wait.Since) >= time.Minute {
			return true
		}
		if t.Wait == nil || math.Abs(t.Wait.Level-s.Level) > 3 {
			t.Wait = &Wait{s.Level, now}
		}
		return false
	}
	switch {
	case old.Level >= 0 && s.Level >= 0:
		d := s.Level - old.Level
		t.see(s.Level)
		if t.Kind == "waste" && !swapped && math.Abs(d) < surprise && d != 0 {
			// A waste box can only lose room. One that keeps gaining counts the other way.
			if d > 0 {
				t.Ups++
			} else {
				t.Downs++
			}
			if t.Ups >= 4 && t.Downs == 0 {
				t.Flip, t.Ups, t.Used, t.Wait = !t.Flip, 0, 0, nil
				s.Level = 100 - s.Level
				t.Supply = s
				for i := range p.Days {
					delete(p.Days[i].U, t.Key)
					delete(p.Days[i].L, t.Key)
				}
				return true, false
			}
		}
		switch {
		case swapped:
			p.change(t, s, now, old.Level, silent, paper)
			settle()
			return true, false
		case math.Abs(d) >= surprise && gap < 6*time.Hour || d >= surprise:
			if !sure() {
				return false, true
			}
			if d > 0 {
				p.change(t, s, now, old.Level, silent, paper)
				event = true
			} else {
				t.Used += -d
			}
			settle()
		case d < 0:
			t.Used += -d
			settle()
		default:
			// One or two percent up is rounding. The level follows, the use stays.
			settle()
		}
	case old.Level >= 0 || s.Level >= 0:
		// The printer began or stopped to give a number.
		if s.Level == levelNone && !sure() {
			return false, true
		}
		settle()
		t.see(s.Level)
	default:
		// No numbers. A supply that was low and is not any more was changed.
		bad := func(x Supply) bool { return x.Low || x.Empty }
		if swapped || bad(old) && !bad(s) {
			if !swapped && !sure() {
				return false, true
			}
			p.change(t, s, now, -1, silent, paper)
			event = true
		}
		settle()
	}
	return event, again
}

// see learns how fine the printer's numbers are.
func (t *Track) see(level float64) {
	if level < 0 || level != math.Trunc(level) || t.Coarse > 1 || len(t.Seen) >= 12 {
		return
	}
	if n := int(level); !slices.Contains(t.Seen, n) {
		t.Seen = append(t.Seen, n)
	}
}

// step is the smallest change that the numbers of this supply can show.
func (t *Track) step() float64 {
	if t.Coarse > 1 {
		return t.Coarse
	}
	g := 0
	for _, n := range t.Seen {
		for a, b := g, n; ; {
			if b == 0 {
				g = a
				break
			}
			a, b = b, a%b
		}
	}
	if len(t.Seen) >= 3 && g >= 5 {
		return float64(g)
	}
	return 1
}

func (p *Printer) change(t *Track, s Supply, now time.Time, left float64, loose, paper bool) {
	c := Change{Key: t.Key, Name: t.Name, When: now, Left: left, Loose: loose}
	if t.Began != nil && p.Pages.Raw >= 0 {
		c.Pages = p.Pages.Sum - t.AtPages
	}
	// Pushed again by hand soon after the printer showed it: the same change.
	if n := len(p.Changes); !paper && n > 0 {
		for i := n - 1; i >= 0 && now.Sub(p.Changes[i].When) < 48*time.Hour; i-- {
			if q := &p.Changes[i]; q.Key == t.Key && q.Manual {
				q.Left, q.Manual = left, false
				if left >= 0 {
					return
				}
			}
		}
	}
	// With coarse numbers, some of the last step was used before the change and never seen.
	if step := t.step(); step >= 5 && left > 0 && !paper {
		t.Used += min(left, step/2)
	}
	at := now
	t.Began, t.AtPages = &at, p.Pages.Sum
	if paper {
		return // filling a tray is not worth a line
	}
	if t.Spares > 0 {
		t.Spares--
	}
	p.addChange(c)
}

func (p *Printer) addChange(c Change) {
	i := len(p.Changes)
	for i > 0 && p.Changes[i-1].When.After(c.When) {
		i--
	}
	p.Changes = slices.Insert(p.Changes, i, c)
	if n := len(p.Changes) - keepChanges; n > 0 {
		p.Changes = slices.Delete(p.Changes, 0, n)
	}
}

// changedOn is the user saying "I put a new one in that day".
func (p *Printer) changedOn(t *Track, when time.Time) {
	at := p.pagesOn(when)
	c := Change{Key: t.Key, Name: t.Name, When: when, Left: -1, Manual: true}
	if t.Began != nil && when.After(*t.Began) && at >= t.AtPages {
		c.Pages = at - t.AtPages
	}
	if t.Began == nil || when.After(*t.Began) {
		t.Began, t.AtPages = &when, at
	}
	if t.Spares > 0 {
		t.Spares--
	}
	p.addChange(c)
	p.rev++
	p.dirty = true
}

// pagesOn is the counter at the end of the day before when.
func (p *Printer) pagesOn(when time.Time) int {
	d, n := when.Format(time.DateOnly), 0
	for _, x := range p.Days {
		if x.D >= d {
			break
		}
		n = x.P
	}
	if when.Format(time.DateOnly) >= p.Seen.Format(time.DateOnly) {
		n = p.Pages.Sum
	}
	return n
}

func (p *Printer) faults(list []Fault, now time.Time, silent bool) (event bool) {
	for i := range p.Spells {
		s := &p.Spells[i]
		if s.To != nil {
			continue
		}
		j := slices.IndexFunc(list, func(f Fault) bool { return f.Code == s.Code })
		if j >= 0 {
			if s.Last = now; list[j].Detail != "" {
				s.Detail = list[j].Detail
			}
			list = slices.Delete(slices.Clone(list), j, j+1)
			continue
		}
		end := now
		if silent {
			end, s.Loose = s.Last, true
		}
		s.To, event = &end, true
	}
	for _, f := range list {
		p.Spells = append(p.Spells, Spell{Fault: f, From: now, Last: now})
		event = true
	}
	if n := len(p.Spells) - keepSpells; n > 0 {
		p.Spells = slices.Delete(p.Spells, 0, n)
	}
	return event
}

func (p *Printer) faulty() bool {
	return slices.ContainsFunc(p.Spells, func(s Spell) bool { return s.To == nil })
}

// today writes the line of this day.
func (p *Printer) today(now time.Time) {
	d := now.Format(time.DateOnly)
	if n := len(p.Days); n == 0 || p.Days[n-1].D < d {
		p.Days = append(p.Days, Day{D: d})
	} else if p.Days[n-1].D > d {
		return // the clock went back; that day is already written
	}
	x := &p.Days[len(p.Days)-1]
	x.P, x.C = p.Pages.Sum, p.Color.Sum
	x.U, x.L = map[string]float64{}, map[string]float64{}
	for _, list := range [][]*Track{p.Tracks, p.Trays} {
		for _, t := range list {
			if t.Gone {
				continue
			}
			if t.Level >= 0 {
				x.U[t.Key] = round1(t.Used)
				x.L[t.Key] = t.Level
			}
		}
	}
	if n := len(p.Days) - keepDays; n > 0 {
		p.Days = slices.Delete(p.Days, 0, n)
	}
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

// daily spreads what a running total gained over the days up to the last full
// one, oldest first. A day without a reading shares the gain of the next.
func (p *Printer) daily(most int, now time.Time, total func(Day) (float64, bool)) []float64 {
	var out []float64
	today := now.Format(time.DateOnly)
	var last time.Time
	var before float64
	// One line a day at most, so older lines cannot matter.
	for _, x := range p.Days[max(0, len(p.Days)-most-2):] {
		v, ok := total(x)
		if !ok || x.D >= today {
			continue
		}
		d, err := time.Parse(time.DateOnly, x.D)
		if err != nil {
			continue
		}
		if !last.IsZero() {
			n := int(d.Sub(last).Hours()/24 + 0.5)
			if n > most {
				n = most
			}
			for range n {
				out = append(out, max(0, v-before)/float64(n))
			}
		}
		last, before = d, v
	}
	// Days since the last reading are not known and are left out.
	if len(out) > most {
		out = out[len(out)-most:]
	}
	return out
}

func (p *Printer) dailyPages(most int, now time.Time) []float64 {
	if p.Pages.Raw < 0 {
		return nil
	}
	return p.daily(most, now, func(d Day) (float64, bool) { return float64(d.P), true })
}

func (p *Printer) dailyUse(key string, most int, now time.Time) []float64 {
	return p.daily(most, now, func(d Day) (float64, bool) { v, ok := d.U[key]; return v, ok })
}

func trim(s string, most int) string { return clean(strings.TrimSpace(s), most) }
