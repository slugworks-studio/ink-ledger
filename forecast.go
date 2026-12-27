package main

// How long a supply will last, from what was really used, and how sure that is.

import (
	"hash/fnv"
	"math"
	"math/rand/v2"
	"slices"
	"time"
)

const (
	lookBack = 120  // days of use that count
	horizon  = 1095 // nothing is said about later days
	futures  = 300
)

// Outlook says in how many days a supply is used up. Low to High holds the
// true day in about eight of ten cases.
type Outlook struct {
	State string  `json:"state"` // days, long, early, idle, none
	Low   int     `json:"low,omitempty"`
	Mid   int     `json:"mid,omitempty"`
	High  int     `json:"high,omitempty"` // 0: later than three years
	Rate  float64 `json:"rate,omitempty"` // percent a day
	Need  int     `json:"need,omitempty"` // early: days of watching still missing
	Paged bool    `json:"paged,omitempty"`
}

type cached struct {
	rev  int
	day  string
	look Outlook
}

const fewestDays = 14

// lasting draws many futures out of the past. Each one first draws weeks to
// make a past that could just as well have happened, then plays weeks of that
// past until the supply is empty. The first draw widens the range when little
// is known, the second when printing comes in bursts.
// vague is how far the size of a full supply itself may be off, as a part of it.
func lasting(use []float64, level, step, vague float64, seed uint64) Outlook {
	n, sum := len(use), 0.0
	for _, u := range use {
		sum += u
	}
	if n < fewestDays {
		return Outlook{State: "early", Need: fewestDays - n}
	}
	if sum < max(3, 2*step) {
		// Hardly used. If even a little more than was seen lasts for long, that is worth saying.
		if n >= 45 && level/((sum+step)/float64(n)) > 365 {
			return Outlook{State: "long"}
		}
		return Outlook{State: "idle"}
	}
	sums := make([]float64, n+1)
	for i, u := range use {
		sums[i+1] = sums[i] + u
	}
	r := rand.New(rand.NewPCG(seed, 7))
	// One week fewer than were seen: with few of them, drawing as many as there
	// are would look surer than it is.
	world := make([]int, max(2, n/7-1))
	ends := make([]int, futures)
	for f := range ends {
		for i := range world {
			world[i] = r.IntN(n - 6)
		}
		// The numbers are rounded, and nobody knows whether up or down: the first
		// and the last level that gave the sum may each be off by a part of a step.
		// Up is more likely: printers do not like to say less than there is. Weeks
		// to come may also be unlike any seen, all the more when few were seen.
		scale := max(0.2, 1+(1.4*r.Float64()-0.4)*step/sum) * math.Exp(r.NormFloat64()*(vague+0.18/math.Sqrt(float64(n)/7)))
		left := max(0.1, level+(1.25*r.Float64()-1)*step) / scale
		day := 0
		for day < horizon {
			from := world[r.IntN(len(world))]
			if week := sums[from+7] - sums[from]; week < left {
				left -= week
				day += 7
				continue
			}
			for i := from; i < from+7; i++ {
				day++
				if left -= use[i]; left <= 0 {
					break
				}
			}
			break
		}
		ends[f] = min(day, horizon)
	}
	slices.Sort(ends)
	o := Outlook{State: "days", Low: ends[futures/10], Mid: ends[futures/2], High: ends[futures*9/10], Rate: sum / float64(n)}
	if o.High >= horizon {
		o.High = 0
	}
	if o.Mid >= horizon {
		return Outlook{State: "long", Rate: o.Rate}
	}
	return o
}

// guess gives a level to a supply whose printer names none: pages printed since
// it was put in, against the pages it is good for.
func (p *Printer) guess(t *Track) (level float64, life int, ok bool) {
	if t.Level >= 0 || t.Kind == "waste" || p.Pages.Raw < 0 {
		return 0, 0, false
	}
	if life = p.life(t); life <= 0 || t.Began == nil {
		return 0, life, false
	}
	level = max(0, 100-100*float64(p.Pages.Sum-t.AtPages)/float64(life))
	if t.Low {
		level = min(level, 12)
	} else if t.Level == levelSome {
		level = max(level, 2) // the printer still sees something
	}
	if t.Empty {
		level = 0
	}
	return round1(level), life, true
}

// life is how many pages one cartridge gives: seen here, else as on the box.
func (p *Printer) life(t *Track) int {
	n, sum := 0, 0
	for _, c := range p.Changes {
		if c.Key == t.Key && c.Pages > 0 && c.Left < 0 {
			n++
			sum += c.Pages
		}
	}
	if n > 0 {
		return sum / n
	}
	if len(t.Offers) > 0 {
		return t.Offers[0].Pages
	}
	return 0
}

func (p *Printer) outlook(t *Track, now time.Time) Outlook {
	return p.outlookWith(t, now, 0)
}

// outlookWith counts spare cartridges in the cupboard too.
func (p *Printer) outlookWith(t *Track, now time.Time, spares int) Outlook {
	if t.Gone || t.Kind == "other" && t.Level < 0 {
		return Outlook{State: "none"}
	}
	key := t.Key + "+" + string(rune('0'+min(spares, 60)))
	day := now.Format(time.DateOnly)
	if c, ok := p.cache[key]; ok && c.rev == p.rev && c.day == day {
		return c.look
	}
	h := fnv.New64a()
	h.Write([]byte(p.ID + t.Key + day))
	seed := h.Sum64()
	pages := p.dailyPages(lookBack, now)
	printed := 0.0
	for _, v := range pages {
		printed += v
	}
	var o Outlook
	if level, life, ok := p.guess(t); ok {
		use := make([]float64, len(pages))
		for i, v := range pages {
			use[i] = v * 100 / float64(life)
		}
		// How many pages a cartridge gives is itself only known roughly.
		o = lasting(use, level+100*float64(spares), 1, 0.15, seed)
		o.Paged = true
	} else if t.Level < 0 {
		o = Outlook{State: "none"}
	} else {
		use, step := p.dailyUse(t.Key, lookBack, now), t.step()
		sum := 0.0
		for _, v := range use {
			sum += v
		}
		// The page counter shows on which days printing happened, the level only
		// the days on which it crossed a percent. Together they tell more.
		if t.Kind != "paper" && printed >= 30 && len(pages) >= len(use) && sum >= max(3, 2*step) {
			pages = pages[len(pages)-len(use):]
			printed = 0
			for _, v := range pages {
				printed += v
			}
			if printed >= 30 {
				use = slices.Clone(pages)
				for i := range use {
					use[i] *= sum / printed
				}
			}
		}
		o = lasting(use, t.Level+100*float64(spares), step, 0, seed)
	}
	if p.cache == nil || len(p.cache) > 200 {
		p.cache = map[string]cached{}
	}
	p.cache[key] = cached{p.rev, day, o}
	return o
}

// Cost of a printed page, from the prices that the user typed.
type Cost struct {
	Page    float64 `json:"page"`    // for all supplies with a price
	Counted int     `json:"counted"` // how many supplies are in it
	Missing int     `json:"missing"` // supplies in use without a price
	Wasted  float64 `json:"wasted"`  // price of what was left in changed cartridges, in 365 days
}

// used365 is percent used and pages printed in the last year of the book.
func (p *Printer) used365(t *Track, now time.Time) (percent, pages float64, days int) {
	use := p.dailyUse(t.Key, 365, now)
	for _, v := range use {
		percent += v
	}
	all := p.dailyPages(365, now)
	if len(all) > len(use) && t.Level >= 0 {
		all = all[len(all)-len(use):]
	}
	for _, v := range all {
		pages += v
	}
	return percent, pages, len(all)
}

// each is what this supply costs for one page, 0 when that is not known.
func (p *Printer) each(t *Track, now time.Time) float64 {
	if len(t.Offers) == 0 || t.Offers[0].Price <= 0 {
		return 0
	}
	percent, pages, _ := p.used365(t, now)
	if t.Level >= 0 && pages >= 30 && percent >= max(5, 2*t.step()) {
		return t.Offers[0].Price * percent / 100 / pages
	}
	if n := p.life(t); n > 0 {
		return t.Offers[0].Price / float64(n)
	}
	return 0
}

func (p *Printer) cost(now time.Time) (c Cost) {
	for _, t := range p.Tracks {
		if t.Gone {
			continue
		}
		if e := p.each(t, now); e > 0 {
			c.Page += e
			c.Counted++
		} else if t.Kind == "ink" || t.Kind == "toner" {
			c.Missing++
		}
	}
	for _, x := range p.Changes {
		if t := p.track(x.Key); t != nil && x.Left > 0 && len(t.Offers) > 0 && t.Kind != "waste" && now.Sub(x.When) < 365*24*time.Hour {
			c.Wasted += t.Offers[0].Price * x.Left / 100
		}
	}
	return
}

// Choice weighs an offer against the real use of this printer.
type Choice struct {
	Offer
	Page   float64 `json:"page"`   // price of one page
	Months float64 `json:"months"` // how long it would last here, 0 unknown
	Best   bool    `json:"best,omitempty"`
}

const tooLong = 24 // months; ink dries and boxes have a date

func (p *Printer) choices(t *Track, now time.Time) []Choice {
	if len(t.Offers) == 0 {
		return nil
	}
	// The box counts pages covered to 5 %. What this printer really gets out of
	// the one in it says how far that is from the truth here.
	truth := 1.0
	if percent, pages, _ := p.used365(t, now); t.Level >= 0 && t.Offers[0].Pages > 0 && percent >= 10 && pages >= 30 {
		truth = pages * 100 / percent / float64(t.Offers[0].Pages)
	} else if n := p.life(t); n > 0 && t.Offers[0].Pages > 0 {
		truth = float64(n) / float64(t.Offers[0].Pages)
	}
	perDay := 0.0
	if d := p.dailyPages(lookBack, now); len(d) >= fewestDays {
		for _, v := range d {
			perDay += v / float64(len(d))
		}
	}
	var out []Choice
	best := -1
	for _, o := range t.Offers {
		c := Choice{Offer: o}
		if o.Pages > 0 && o.Price > 0 {
			c.Page = o.Price / (float64(o.Pages) * truth)
			if perDay > 0 {
				c.Months = round1(float64(o.Pages) * truth / perDay / 30.4)
			}
		}
		out = append(out, c)
		if i := len(out) - 1; c.Page > 0 && (best < 0 || c.Page < out[best].Page) && c.Months <= tooLong {
			best = i
		}
	}
	if best >= 0 && len(out) > 1 {
		out[best].Best = true
	}
	return out
}

func finite(f float64) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}
