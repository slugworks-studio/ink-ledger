package main

// Made-up printers, so that the app can be looked at without one. They live in
// memory only and went through the same code as real readings.

import (
	"math"
	"math/rand/v2"
	"time"
)

// paperJam and the like in a made-up year, by day before today.
type mishap struct {
	day     int
	code    string
	detail  string
	minutes int
}

type fake struct {
	name, model string
	perDay      float64 // pages on a working day
	colored     float64 // part of them in colour
	weekend     float64 // a weekend day against a working day
	start       int     // page counter a year ago
	supplies    []fakeSupply
	trays       []Supply
	mishaps     []mishap
	mute        bool // toner that only says "some left"
}

type fakeSupply struct {
	Supply
	pages  float64 // one cartridge lasts for this many
	color  bool    // used by colour pages only
	left   float64 // full or partly used a year ago
	change float64 // changed at this level
	offers []Offer
	spares int
}

// live plays a year and returns the printer as the book would have it.
func (f fake) live(id string, now time.Time, days int, seed uint64) *Printer {
	r := rand.New(rand.NewPCG(seed, 1))
	p := newPrinter(id, f.name, Place{Host: "192.168.1." + id}, now.AddDate(0, 0, -days))
	p.Sample = true
	pages, color := float64(f.start), float64(f.start)*f.colored
	left := make([]float64, len(f.supplies))
	for i, s := range f.supplies {
		left[i] = s.left
	}
	paper := make([]float64, len(f.trays))
	for i := range paper {
		paper[i] = 80
	}
	busy := 1.0
	say := func(at time.Time, faults []Fault) {
		read := &Reading{Model: f.model, Pages: int(pages), Color: int(color), Faults: faults}
		for i, s := range f.supplies {
			v := s.Supply
			v.Level = math.Ceil(left[i])
			if f.mute && v.Kind == "toner" {
				v.Low, v.Empty, v.Level = left[i] < 6, false, levelSome
			}
			read.Supplies = append(read.Supplies, v)
		}
		for i, t := range f.trays {
			t.Level = math.Round(paper[i])
			read.Trays = append(read.Trays, t)
		}
		read.Supplies, read.Trays = finish(read.Supplies, maxSupplies), finish(read.Trays, maxTrays)
		p.take(read, at)
	}
	for d := days; d >= 0; d-- {
		day := now.AddDate(0, 0, -d)
		if d%7 == 0 {
			busy = 0.6 + r.Float64()*0.9
		}
		n := f.perDay * busy * (0.3 + 1.4*r.Float64())
		if w := day.Weekday(); w == time.Saturday || w == time.Sunday {
			n *= f.weekend
		}
		if d == 0 {
			n *= 0.4
		}
		for part := range 3 {
			at := day.Add(time.Duration(part-2) * 40 * time.Minute)
			pages += n / 3
			color += n / 3 * f.colored
			for i, s := range f.supplies {
				use := n / 3
				if s.color {
					use *= f.colored * 2
				}
				if left[i] -= use * 100 / s.pages; left[i] <= s.change && part == 0 {
					left[i] = 100
				}
				left[i] = max(0, left[i])
			}
			for i, t := range f.trays {
				if paper[i] -= n / 3 / float64(len(f.trays)) * 100 / float64(max(1, t.Sheet)); paper[i] < 6 {
					paper[i] = 100
				}
			}
			say(at, nil)
		}
		for _, m := range f.mishaps {
			if m.day == d && d > 0 {
				at := time.Date(day.Year(), day.Month(), day.Day(), 9+d%8, 7*d%60, 0, 0, day.Location())
				say(at, []Fault{{m.code, m.detail}})
				say(at.Add(time.Duration(m.minutes)*time.Minute), nil)
			} else if m.day == d {
				say(day, []Fault{{m.code, m.detail}})
			}
		}
	}
	for i, s := range f.supplies {
		if i < len(p.Tracks) {
			p.Tracks[i].Offers, p.Tracks[i].Spares = s.offers, s.spares
		}
	}
	p.dirty = false
	return p
}

func ink(kind, color, name string) Supply { return Supply{Kind: kind, Color: color, Name: name} }

func samplePrinters(now time.Time) []*Printer {
	f := sampleFakes()
	return []*Printer{f[0].live("21", now, 372, 11), f[1].live("34", now, 372, 5)}
}

func sampleFakes() [2]fake {
	study := fake{name: "Study", model: "Sample colour inkjet", perDay: 9, colored: 0.55, weekend: 1.3, start: 2140,
		supplies: []fakeSupply{
			{Supply: ink("ink", "black", "Black ink"), pages: 1050, left: 62, change: 7, offers: []Offer{{"Standard", 24.9, 1000}, {"XL", 38.9, 2200}}},
			{Supply: ink("ink", "cyan", "Cyan ink"), pages: 760, color: true, left: 100, change: 4, offers: []Offer{{"Standard", 16.9, 700}, {"XL", 27.9, 1600}}, spares: 1},
			{Supply: ink("ink", "magenta", "Magenta ink"), pages: 700, color: true, left: 71, change: 4, offers: []Offer{{"Standard", 16.9, 700}, {"XL", 27.9, 1600}}},
			{Supply: ink("ink", "yellow", "Yellow ink"), pages: 640, color: true, left: 38, change: 4, offers: []Offer{{"Standard", 16.9, 700}, {"XL", 27.9, 1600}}},
			{Supply: ink("waste", "", "Maintenance box"), pages: 9000, left: 84, change: 2, offers: []Offer{{"Box", 12, 0}}},
		},
		trays:   []Supply{{Kind: "paper", Name: "Cassette 1", Media: "A4 plain", Sheet: 100}, {Kind: "paper", Name: "Rear tray", Media: "Photo 10 × 15", Sheet: 20}},
		mishaps: []mishap{{211, "jam", "Paper jam in the rear", 12}, {96, "paper", "", 640}, {41, "open", "", 6}, {17, "jam", "Paper jam in cassette 1", 25}}}
	office := fake{name: "Office", model: "Sample black laser", perDay: 46, weekend: 0.05, start: 18210,
		supplies: []fakeSupply{
			{Supply: ink("toner", "black", "Black toner"), pages: 2950, left: 45, change: 3, offers: []Offer{{"3 000 pages", 72, 3000}}},
			{Supply: ink("drum", "", "Drum unit"), pages: 24000, left: 70, change: 1, offers: []Offer{{"Drum", 99, 0}}},
		},
		trays:   []Supply{{Kind: "paper", Name: "Tray 1", Media: "A4 plain", Sheet: 250}},
		mishaps: []mishap{{302, "jam", "Jam inside", 9}, {188, "paper", "Tray 1", 74}, {63, "paper", "Tray 1", 210}, {0, "paper", "Tray 1", 0}}}
	return [2]fake{study, office}
}
