package main

import (
	"context"
	"encoding/json"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var start = time.Date(2026, 1, 5, 9, 0, 0, 0, time.Local)

type player struct {
	t   *testing.T
	p   *Printer
	now time.Time
}

func play(t *testing.T) *player { return &player{t, newPrinter("a", "A", Place{}, start), start} }

func (y *player) say(after time.Duration, pages int, level float64, more ...func(*Reading)) (event, again bool) {
	y.now = y.now.Add(after)
	r := &Reading{Pages: pages, Color: -1, Supplies: finish([]Supply{{Kind: "toner", Color: "black", Name: "Black", Level: level}}, 9)}
	for _, f := range more {
		f(r)
	}
	return y.p.take(r, y.now)
}

func (y *player) black() *Track { return y.p.track("toner/black") }

func TestNewCartridgeNeedsTwoReadings(t *testing.T) {
	y := play(t)
	y.say(0, 100, 20)
	y.say(time.Hour, 200, 13)
	if _, again := y.say(time.Hour, 200, 100); !again || len(y.p.Changes) != 0 {
		t.Fatal("believed at once")
	}
	if event, _ := y.say(3*time.Minute, 200, 100); !event || len(y.p.Changes) != 1 || y.p.Changes[0].Left != 13 || y.black().Used != 7 {
		t.Fatalf("%+v %+v", y.p.Changes, y.black())
	}
	y.say(time.Hour, 1200, 60)
	y.say(3*time.Minute, 1200, 60)
	y.say(time.Hour, 1200, 100)
	y.say(3*time.Minute, 1200, 100)
	if c := y.p.Changes[1]; c.Pages != 1000 || c.Left != 60 || y.black().Used != 47 {
		t.Fatalf("%+v %v", c, y.black().Used)
	}
}

func TestStartOfThePrinterIsNotACartridge(t *testing.T) {
	y := play(t)
	y.say(0, 100, 64)
	for _, odd := range []float64{0, 100, levelNone} {
		y.say(time.Hour, 100, odd)
		y.say(3*time.Minute, 100, 64)
	}
	y.say(time.Hour, 100, 65) // rounding
	y.say(time.Hour, 100, 63)
	if len(y.p.Changes) != 0 || y.black().Used != 2 || y.black().Level != 63 {
		t.Fatalf("%+v %+v", y.p.Changes, y.black())
	}
}

func TestSerialNumberShowsAnEqualLevelSwap(t *testing.T) {
	y := play(t)
	mark := func(s string) func(*Reading) { return func(r *Reading) { r.Supplies[0].Mark = s } }
	y.say(0, 1, 100, mark("AAA"))
	y.say(time.Hour, 1, 100, mark("BBB"))
	if len(y.p.Changes) != 1 {
		t.Fatal(y.p.Changes)
	}
}

func TestTonerWithoutNumbers(t *testing.T) {
	y := play(t)
	low := func(r *Reading) { r.Supplies[0].Low = true }
	pages := 0
	for d := range 60 { // 50 pages a day, low at 2 000, changed at 2 400
		pages += 50
		if d >= 40 && d < 48 {
			y.say(24*time.Hour, pages, levelSome, low)
			continue
		}
		y.say(24*time.Hour-3*time.Minute, pages, levelSome)
		y.say(3*time.Minute, pages, levelSome)
	}
	if len(y.p.Changes) != 1 || y.p.Changes[0].Pages != 0 {
		t.Fatalf("%+v", y.p.Changes)
	}
	tr := y.black()
	if o := y.p.outlook(tr, y.now); o.State != "none" {
		t.Error("a forecast out of nothing", o)
	}
	tr.Offers = []Offer{{"Box", 60, 2400}}
	y.p.rev++
	level, life, ok := y.p.guess(tr)
	if !ok || life != 2400 || math.Abs(level-75) > 4 {
		t.Error(level, life, ok)
	}
	o := y.p.outlook(tr, y.now)
	if o.State != "days" || !o.Paged || o.Low > 36 || o.High < 36 {
		t.Error(o)
	}
	// One whole cartridge seen counts more than the box.
	for d := range 40 {
		pages += 50
		y.say(24*time.Hour, pages, levelSome, func(r *Reading) { r.Supplies[0].Low = d > 30 })
	}
	y.say(time.Hour, pages, levelSome)
	y.say(time.Hour, pages, levelSome)
	if y.p.life(tr) != y.p.Changes[1].Pages || y.p.Changes[1].Pages < 2400 {
		t.Error(y.p.life(tr), y.p.Changes)
	}
}

func TestChangeByHand(t *testing.T) {
	y := play(t)
	for d := range 30 {
		y.say(24*time.Hour, d*10, levelSome)
	}
	y.black().Spares = 2
	y.p.changedOn(y.black(), start.AddDate(0, 0, 11))
	y.p.changedOn(y.black(), y.now)
	if c := y.p.Changes; len(c) != 2 || c[1].Pages < 180 || c[1].Pages > 200 || y.black().Spares != 0 {
		t.Fatalf("%+v", c)
	}
}

func TestWasteBoxThatCountsUp(t *testing.T) {
	y := play(t)
	say := func(v float64) {
		y.now = y.now.Add(24 * time.Hour)
		y.p.take(&Reading{Pages: -1, Color: -1, Supplies: []Supply{{Key: "waste", Kind: "waste", Level: v}}}, y.now)
	}
	for v := 10.0; v <= 40; v += 2 {
		say(v)
	}
	w := y.p.track("waste")
	if !w.Flip || w.Level != 60 || len(y.p.Changes) != 0 {
		t.Fatalf("%+v", w)
	}
	if o := y.p.outlook(w, y.now.AddDate(0, 0, 1)); o.State != "early" {
		t.Error(o)
	}
}

func TestFaultsAndSilence(t *testing.T) {
	y := play(t)
	jam := func(r *Reading) { r.addFault("jam", "rear") }
	y.say(0, 1, 50)
	y.say(time.Hour, 1, 50, jam)
	y.say(3*time.Minute, 1, 50, jam)
	y.say(3*time.Minute, 1, 50)
	if s := y.p.Spells; len(s) != 1 || s[0].To == nil || s[0].To.Sub(s[0].From) != 6*time.Minute || s[0].Loose {
		t.Fatalf("%+v", s)
	}
	y.say(time.Hour, 1, 50, jam)
	last := y.now
	for range 3 {
		y.now = y.now.Add(time.Hour)
		y.p.silence(y.now, "silent")
	}
	y.say(time.Hour, 1, 50)
	if s := y.p.Spells[1]; s.To == nil || !s.To.Equal(last) || !s.Loose {
		t.Fatalf("%+v", s)
	}
}

func TestCounterReset(t *testing.T) {
	c := Counter{Raw: -1}
	for _, n := range []int{500, 510, -1, 3, 10} {
		c.read(n)
	}
	if c.Sum != 17 || c.Raw != 10 {
		t.Error(c)
	}
}

func TestDaysWithoutReadingShareTheUse(t *testing.T) {
	y := play(t)
	y.say(0, 0, 90)
	y.say(5*24*time.Hour, 50, 85)
	y.say(24*time.Hour, 60, 85)
	y.say(24*time.Hour, 99, 85) // today is not a full day
	got := y.p.dailyPages(100, y.now)
	if len(got) != 6 || got[0] != 10 || got[4] != 10 || got[5] != 10 {
		t.Error(got)
	}
	if m := y.p.months(); len(m) != 1 || m[0].Pages != 99 {
		t.Error(m)
	}
}

// Many made-up offices whose future is known: how often is the true day inside
// the range that the app names? It says about eight in ten.
func TestRangeIsHonest(t *testing.T) {
	for _, c := range []struct {
		name                  string
		perDay, weekend, step float64
		days                  int
		burst                 bool
	}{
		{"office", 40, 0, 1, 60, false}, {"home", 6, 1.2, 1, 90, true}, {"home, three weeks known", 8, 1, 1, 21, false}, {"steps of ten", 25, 0.2, 10, 80, true},
	} {
		in, told, under, width := 0, 0, 0, 0.0
		for run := range 400 {
			r := rand.New(rand.NewPCG(uint64(run), 3))
			y := play(t)
			y.p.ID = string(rune('a' + run%26))
			pages, left, busy, each := 0.0, 100.0, 1.0, 100/(1500+r.Float64()*1500)
			day := func(d int) {
				if c.burst && d%7 == 0 {
					busy = 0.4 + 1.6*r.Float64()
				}
				n := c.perDay * busy * 2 * r.Float64()
				if w := y.now.Weekday(); w == 0 || w == 6 {
					n *= c.weekend
				}
				pages += n
				left -= n * each * (0.8 + 0.4*r.Float64())
			}
			for d := range c.days {
				y.now = y.now.Add(23 * time.Hour)
				day(d)
				if left < 15 {
					left = 100
				}
				v := math.Ceil(left/c.step) * c.step
				y.say(30*time.Minute, int(pages), v)
				y.say(30*time.Minute, int(pages), v)
			}
			o := y.p.outlook(y.black(), y.now)
			if o.State != "days" {
				continue
			}
			told++
			width += float64(o.High-o.Low) / float64(o.Mid)
			d := 0
			for ; left > 0; d++ {
				y.now = y.now.Add(24 * time.Hour)
				day(d + c.days)
			}
			if d >= o.Low && (d <= o.High || o.High == 0) {
				in++
			} else if d < o.Low {
				under++
			}
		}
		share := float64(in) / float64(told)
		t.Logf("%-24s told %d of 400, inside %.0f %%, sooner %.0f %%, range %.0f %% of the middle", c.name, told, share*100, float64(under)/float64(told)*100, width/float64(told)*100)
		if share < 0.7 || share > 0.95 || told < 300 {
			t.Errorf("%s: %.2f of %d", c.name, share, told)
		}
	}
}

func TestTooEarlyAndHardlyUsed(t *testing.T) {
	use := make([]float64, 10)
	if o := lasting(use, 80, 1, 0, 1); o.State != "early" || o.Need != 4 {
		t.Error(o)
	}
	if o := lasting(make([]float64, 30), 80, 1, 0, 1); o.State != "idle" {
		t.Error(o)
	}
	if o := lasting(make([]float64, 100), 80, 1, 0, 1); o.State != "long" {
		t.Error(o)
	}
}

func TestCostAndChoice(t *testing.T) {
	y := play(t)
	level := 100.0
	for d := range 90 { // 2 000 pages from one cartridge, 20 pages a day
		level -= 1
		if level <= 10 {
			level = 100
		}
		y.say(24*time.Hour-3*time.Minute, (d+1)*20, level)
		y.say(3*time.Minute, (d+1)*20, level)
	}
	tr := y.black()
	tr.Offers = []Offer{{"Small", 50, 1000}, {"Large", 80, 2500}, {"Huge", 150, 20000}}
	if e := y.p.each(tr, y.now); math.Abs(e-0.025) > 0.001 {
		t.Error("price of a page", e)
	}
	c := y.p.choices(tr, y.now)
	if !c[1].Best || c[2].Best || math.Abs(c[0].Page-0.025) > 0.001 || math.Abs(c[2].Months-65.8) > 3 {
		t.Errorf("%+v", c)
	}
}

func watchFor(t *testing.T, dir string) *Watch {
	w, err := open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestBookSurvivesDamage(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/settings.json", []byte(`{"every":1}`), 0o600)
	os.WriteFile(d+"/printer-aa.json", []byte(`{"id":"aa","na`), 0o600)
	os.WriteFile(d+"/printer-bb.json", []byte(`{"id":"cc","name":"x"}`), 0o600)
	os.WriteFile(d+"/printer-dd.json", []byte(`{"id":"dd","name":"x","tracks":[null]}`), 0o600)
	w := watchFor(t, d)
	if len(w.damaged) != 3 || len(w.printers) != 1 || w.settings.Every != 15 {
		t.Fatal(w.damaged, len(w.printers), w.settings)
	}
	if _, err := os.Stat(d + "/printer-aa.json.damaged"); err != nil {
		t.Fatal(err)
	}
	if again := watchFor(t, d); len(again.damaged) != 0 {
		t.Fatal(again.damaged)
	}
}

func TestPageAPI(t *testing.T) {
	d := t.TempDir()
	w := watchFor(t, d)
	answer := Said{IPP: &Reading{Model: "M<b>1", Name: "Desk", Identity: "u1", Pages: 7, Color: -1, Supplies: finish([]Supply{{Kind: "ink", Color: "black", Name: "K", Level: 40}}, 9)}}
	w.ask = func(context.Context, *Place) Said { return answer }
	h := w.handler(context.Background())
	do := func(method, path, body string, want int) map[string]any {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		o := httptest.NewRecorder()
		h.ServeHTTP(o, r)
		out := map[string]any{}
		json.Unmarshal(o.Body.Bytes(), &out)
		if o.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, o.Code, o.Body)
		}
		return out
	}
	do("POST", "/sample", "{}", 200)
	if s := do("GET", "/state", "", 200); s["sample"] != true || len(s["printers"].([]any)) != 2 {
		t.Fatal(s)
	}
	do("DELETE", "/printers/21", "", 409)
	do("GET", "/ledger/21?all=1", "", 200)
	do("POST", "/printers", `{"address":"ftp://x"}`, 400)
	id := do("POST", "/printers", `{"address":"10.0.0.9"}`, 200)["id"].(string)
	do("POST", "/printers", `{"address":"10.0.0.10"}`, 409)
	if s := do("GET", "/state", "", 200); s["sample"] != false {
		t.Fatal("the sample stayed")
	}
	do("PUT", "/printers/"+id+"/supply", `{"key":"ink/black","spares":1,"offers":[{"name":"x","price":10,"pages":100}]}`, 200)
	do("PUT", "/printers/"+id+"/supply", `{"key":"ink/black","spares":-1}`, 400)
	do("PUT", "/printers/"+id+"/supply", `{"key":"nope"}`, 400)
	do("POST", "/printers/"+id+"/changed", `{"key":"ink/black","on":"`+time.Now().AddDate(0, 0, 2).Format(time.DateOnly)+`"}`, 400)
	do("POST", "/printers/"+id+"/changed", `{"key":"ink/black","on":"`+time.Now().Format(time.DateOnly)+`"}`, 200)
	do("PUT", "/settings", `{"every":60,"lead":3,"currency":"EUR"}`, 200)
	do("PUT", "/settings", `{"every":1,"lead":3,"currency":"EUR"}`, 400)
	do("PUT", "/printers/"+id, `{"name":" New ","address":"10.0.0.9"}`, 200)
	do("POST", "/scan", `{"net":"8.8.8.0/24"}`, 400)
	if again := watchFor(t, d); len(again.printers) != 1 || again.printers[0].Name != "New" || again.settings.Every != 60 || len(again.printers[0].Changes) != 1 {
		t.Fatal("not on disk")
	}
	// Another printer at the same address must not write into this book.
	answer.IPP = &Reading{Model: "Z", Identity: "u2", Pages: 90000, Color: -1}
	do("POST", "/printers/"+id+"/ask", "{}", 200)
	if p := w.printers[0]; p.Stranger != "Z" || p.Pages.Sum != 0 {
		t.Fatalf("%+v", p)
	}
	do("DELETE", "/printers/"+id, "", 200)
	if l, _ := filepath.Glob(d + "/printer-*"); len(l) != 0 {
		t.Fatal(l)
	}
	do("GET", "/ledger/"+id, "", 404)
	if (http.StatusOK) != 200 {
		t.Fatal()
	}
}

func TestOwnNetworks(t *testing.T) {
	table := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\nbond0\t00000000\t0101A8C0\t0003\t0\t0\t0\t00000000\t0\nbond0\t0000A8C0\t00000000\t0001\t0\t0\t0\t0000FFFF\t0\ndocker0\t000011AC\t00000000\t0001\t0\t0\t0\t0000FFFF\t0\neth1\t00000008\t00000000\t0001\t0\t0\t0\t000000FF\t0\n"
	got := netsOf(table, func(netip.Addr) (netip.Addr, bool) { return netip.MustParseAddr("192.168.7.9"), true })
	if len(got) != 1 || got[0].Masked().String() != "192.168.7.0/24" {
		t.Error(got)
	}
}

func TestBounds(t *testing.T) {
	y := play(t)
	for d := range 6 * 366 {
		y.now = start.AddDate(0, 0, d)
		r := &Reading{Pages: d * 9, Color: d, Model: "M"}
		for i := range 40 {
			r.Supplies = append(r.Supplies, Supply{Kind: "ink", Color: strings.Repeat("x", 1+(d*7+i)%90), Name: "n", Level: float64(100 - d%100)})
		}
		r.Supplies = finish(r.Supplies, maxSupplies)
		if d%2 == 0 {
			r.addFault("jam", strings.Repeat("y", 4000))
		}
		y.p.take(r, y.now)
	}
	b, _ := json.Marshal(y.p)
	t.Logf("%d days, %d supplies, %d faults: %.1f MB", len(y.p.Days), len(y.p.Tracks), len(y.p.Spells), float64(len(b))/1e6)
	if len(y.p.Days) > keepDays || len(y.p.Tracks) > keepTracks || len(y.p.Spells) > keepSpells || len(b) > 4<<20 {
		t.Error("grows without end")
	}
}

func BenchmarkState(b *testing.B) {
	now := start.AddDate(1, 0, 0)
	w := &Watch{now: func() time.Time { return now }}
	w.sample = samplePrinters(now)
	for range b.N {
		for _, p := range w.sample {
			p.rev++
			w.view(p, now)
			w.ledger(p, now, false)
		}
	}
}

// One way of reading is switched off in the printer: after a day the other one
// takes over, and its counter, which stands elsewhere, adds no pages.
func TestOtherWayTakesOver(t *testing.T) {
	y := play(t)
	list := finish([]Supply{{Kind: "toner", Color: "black", Level: 50}}, 9)
	both := Said{IPP: &Reading{Pages: 90, Color: -1, Supplies: list}, SNMP: &Reading{Pages: 5000, Color: -1, Supplies: list}}
	y.p.take(y.p.pick(both, y.now), y.now)
	for h := range 30 {
		at := y.now.Add(time.Duration(h) * time.Hour)
		y.p.take(y.p.pick(Said{SNMP: both.SNMP}, at), at)
	}
	y.p.Count, y.p.Pages.Raw = "ipp", 90
	y.p.SourceOut, y.p.Source = y.now.AddDate(0, 0, -2), "ipp"
	at := y.now.AddDate(0, 0, 3)
	y.p.take(y.p.pick(Said{SNMP: both.SNMP}, at), at)
	if y.p.Source != "snmp" || y.p.Count != "snmp" || y.p.Pages.Sum != 0 || y.p.Pages.Raw != 5000 || len(y.p.Changes) != 0 {
		t.Fatalf("%s %s %+v", y.p.Source, y.p.Count, y.p.Pages)
	}
}
