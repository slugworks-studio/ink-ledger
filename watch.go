package main

// The daily work: asking each printer when it is time, and keeping the files.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"ink-ledger/tos"
)

type Settings struct {
	Every    int    `json:"every"`    // minutes between questions
	Lead     int    `json:"lead"`     // days from ordering to having it
	Currency string `json:"currency"` // ISO 4217, for prices typed by the user
}

func (s Settings) sound() bool {
	return slices.Contains([]int{5, 15, 60, 240}, s.Every) && s.Lead >= 0 && s.Lead <= 60 && regexp.MustCompile(`^([A-Z]{3})?$`).MatchString(s.Currency)
}

type Watch struct {
	mu       sync.Mutex
	dir      string
	settings Settings
	printers []*Printer
	damaged  []string // files that could not be read at the start
	noSave   bool
	sample   []*Printer
	scan     *Scan
	ask      func(context.Context, *Place) Said // askPrinter; tests put their own here
	now      func() time.Time
	wake     chan struct{}
	room     chan struct{}
	work     sync.WaitGroup
}

const (
	stepEvery = 15 * time.Second
	askLimit  = 25 * time.Second
	soonAgain = 3 * time.Minute // while something is wrong or a level needs a second look
	saveEvery = 6 * time.Hour   // a disk may sleep; a printer repeats its counters anyway
)

func open(dir string) (*Watch, error) {
	w := &Watch{dir: dir, settings: Settings{Every: 15, Lead: 5}, ask: askPrinter, now: time.Now, wake: make(chan struct{}, 1), room: make(chan struct{}, 4)}
	aside := func(file string, err error) {
		log.Printf("[ERROR] [book] %v; the file is kept as %s.damaged", err, filepath.Base(file))
		os.Rename(file, file+".damaged")
		w.damaged = append(w.damaged, filepath.Base(file))
	}
	if f := filepath.Join(dir, "settings.json"); true {
		if err := tos.Load(f, &w.settings); err != nil || !w.settings.sound() {
			if err == nil {
				err = errors.New("settings.json: values out of range")
			}
			aside(f, err)
			w.settings = Settings{Every: 15, Lead: 5}
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "printer-*.json"))
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		p := &Printer{}
		if err := tos.Load(f, p); err != nil || "printer-"+p.ID+".json" != filepath.Base(f) {
			if err == nil {
				err = errors.New(filepath.Base(f) + ": the name does not fit the content")
			}
			aside(f, err)
			continue
		}
		p.Tracks = slices.DeleteFunc(p.Tracks, func(t *Track) bool { return t == nil })
		p.Trays = slices.DeleteFunc(p.Trays, func(t *Track) bool { return t == nil })
		p.saved = w.now()
		if len(w.printers) < maxPrinters {
			w.printers = append(w.printers, p)
		}
	}
	slices.SortStableFunc(w.printers, func(a, b *Printer) int { return a.Added.Compare(b.Added) })
	return w, nil
}

func (w *Watch) file(p *Printer) string { return filepath.Join(w.dir, "printer-"+p.ID+".json") }

// save writes one printer. The caller holds the lock.
func (w *Watch) save(p *Printer) error {
	if p.Sample {
		return nil
	}
	b, err := json.Marshal(p)
	if err == nil {
		err = tos.SaveBytes(w.file(p), append(b, '\n'))
	}
	if err != nil {
		if !w.noSave {
			log.Printf("[ERROR] [book] could not save: %v", err)
		}
		w.noSave = true
		return err
	}
	w.noSave, p.dirty, p.saved = false, false, w.now()
	return nil
}

func (w *Watch) run(ctx context.Context) {
	tick := time.NewTicker(stepEvery)
	defer tick.Stop()
	for {
		w.step(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-w.wake:
		}
	}
}

func (w *Watch) step(ctx context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	for _, p := range w.printers {
		if p.dirty && now.Sub(p.saved) > saveEvery {
			w.save(p)
		}
		if p.busy || now.Sub(p.Tried) < w.pause(p) && !p.Tried.After(now) {
			continue
		}
		p.busy = true
		w.work.Go(func() {
			select {
			case w.room <- struct{}{}:
				defer func() { <-w.room }()
				w.visit(ctx, p)
			case <-ctx.Done():
			}
		})
	}
}

func (w *Watch) pause(p *Printer) time.Duration {
	every := time.Duration(w.settings.Every) * time.Minute
	switch {
	case p.Silent > 3: // off or asleep; no hurry
		return max(every, 15*time.Minute)
	case p.again || p.faulty():
		return min(every, soonAgain)
	}
	return every
}

// visit asks one printer and writes the answer down.
func (w *Watch) visit(ctx context.Context, p *Printer) {
	w.mu.Lock()
	at := p.Place
	w.mu.Unlock()
	limit, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	s := w.ask(limit, &at)
	if ctx.Err() != nil {
		return // the app is closing; the printer is not to blame
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	p.busy = false
	if !slices.Contains(w.printers, p) {
		return
	}
	now := w.now()
	if s.Err != nil {
		p.silence(now, trouble(s.Err))
		return
	}
	if p.Place.Host == at.Host && p.Place.Port == at.Port { // not changed meanwhile
		p.Place.URL, p.Place.Version = at.URL, at.Version
	}
	r := p.pick(s, now)
	if p.strange(s) {
		p.Tried, p.Stranger = now, r.Model
		p.rev++
		return
	}
	event, again := p.take(r, now)
	p.again = again
	if event || p.saved.IsZero() {
		w.save(p)
	}
}

func trouble(err error) string {
	var name *net.DNSError
	switch {
	case errors.Is(err, errOutside):
		return "outside"
	case errors.Is(err, errNeedsLogin):
		return "login"
	case errors.Is(err, errNotPrinter):
		return "other"
	case errors.As(err, &name):
		return "name"
	}
	return "silent"
}

func (w *Watch) close() {
	w.work.Wait()
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, p := range w.printers {
		if p.dirty {
			w.save(p)
		}
	}
	if w.scan != nil && w.scan.stop != nil {
		w.scan.stop()
	}
}

func (w *Watch) poke() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func newID() string {
	b := make([]byte, 5)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func niceName(r *Reading) string {
	name := r.Name
	if name == "" || strings.EqualFold(name, "printer") {
		name = r.Model
	}
	return clean(name, 60)
}
