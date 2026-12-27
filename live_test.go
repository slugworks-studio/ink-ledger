package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// These tests talk to other people's software. tools/real.sh starts it and
// sets the variables; without them they are skipped.

func read(t *testing.T, address, community string) (Said, Place) {
	t.Helper()
	at, ok := parsePlace(address)
	if !ok {
		t.Fatal(address)
	}
	at.Community = community
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	return askPrinter(ctx, &at), at
}

func show(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestLiveIPP(t *testing.T) {
	where := os.Getenv("INK_IPP") // host:port of ippeveprinter
	if where == "" {
		t.Skip("INK_IPP not set")
	}
	for _, a := range []string{where, "ipps://" + where, "ipp://" + where + "/ipp/print", "http://" + where} {
		s, at := read(t, a, "")
		if s.Err != nil || s.IPP == nil {
			t.Fatal(a, s.Err)
		}
		t.Log(a, at.URL, show(s.IPP))
		if s.IPP.Model != "Acme Jet 9" || !strings.HasPrefix(s.IPP.Identity, "urn:uuid:") || len(s.IPP.Supplies) != 2 || s.IPP.Supplies[0].Kind != "waste" || s.IPP.Supplies[1].Key != "toner/black" {
			t.Error(show(s.IPP))
		}
		if len(s.IPP.Trays) != 2 || s.IPP.Trays[0].Level != 40 {
			t.Error("trays", show(s.IPP.Trays))
		}
	}
}

// A print job goes through ippeveprinter with ipptool; tools/engine.sh reports
// new levels and a jam the way a driver does.
func TestLivePrinting(t *testing.T) {
	where, dir := os.Getenv("INK_IPP"), os.Getenv("INK_DIR")
	if where == "" || dir == "" {
		t.Skip("INK_IPP or INK_DIR not set")
	}
	job := func(level string, jam bool) *Reading {
		os.WriteFile(dir+"/level", []byte(level), 0o644)
		if jam {
			os.WriteFile(dir+"/jam", nil, 0o644)
		} else {
			os.Remove(dir + "/jam")
		}
		out, err := exec.Command("ipptool", "-tI", "-f", dir+"/page.pdf", "ipp://"+where+"/ipp/print", "print-job.test").CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		time.Sleep(1500 * time.Millisecond)
		s, _ := read(t, where, "")
		if s.IPP == nil {
			t.Fatal(s.Err)
		}
		return s.IPP
	}
	now := time.Date(2026, 3, 1, 9, 0, 0, 0, time.Local)
	p := newPrinter("x", "x", Place{}, now)
	take := func(r *Reading, hours int) { now = now.Add(time.Duration(hours) * time.Hour); p.take(r, now) }
	take(job("61", false), 0)
	take(job("60", false), 24)
	r := job("59", true)
	take(r, 24)
	if len(r.Faults) != 1 || r.Faults[0].Code != "jam" {
		t.Error("jam not seen", show(r.Faults))
	}
	take(job("100", false), 1)
	take(job("100", false), 1)
	black := p.track("toner/black")
	if black == nil {
		t.Fatal(show(p.Tracks))
	}
	t.Log(show(black), show(p.Changes), show(p.Spells))
	if black.Level != 100 || black.Used != 2 || len(p.Changes) != 1 || p.Changes[0].Left != 59 {
		t.Error("levels", show(p.Tracks), show(p.Changes))
	}
	if len(p.Spells) != 1 || p.Spells[0].To == nil {
		t.Error("spells", show(p.Spells))
	}
}

func TestLiveSNMP(t *testing.T) {
	where := os.Getenv("INK_SNMP") // host:port of snmpsim serving testdata/
	if where == "" {
		t.Skip("INK_SNMP not set")
	}
	for name, want := range map[string]string{
		"brother-mfc-9465cdn": "toner/black:-3 toner/cyan:-3 toner/magenta:-3 toner/yellow:-3 waste:-3 belt:97.8 drum:63.3 pages:9170 trays:1 faults:",
		"hp-q7516a":           "toner/black:69 pages:40211 trays:0 faults:",
		"hp-officejet-8600":   "other:-1 other/2:-1 other/3:-1 other/4:-1 pages:-1 trays:0 faults:",
		"lexmark-colour":      "toner/cyan:90 toner/magenta:83 toner/yellow:76low toner/black:69 drum/cyan:62 drum/magenta:55 drum/yellow:48 drum/black:41 waste:34 fuser:27 belt:20 pages:120400 trays:0 faults:jam(Paper jam, tray 1) open()",
	} {
		s, at := read(t, "snmp://"+where, name)
		if s.SNMP == nil {
			t.Error(name, s.Err)
			continue
		}
		if got := sum(s.SNMP); got != want || at.Version != 2 {
			t.Errorf("%s v%d\n got %s\nwant %s", name, at.Version, got, want)
		}
		old, _ := parsePlace("snmp://" + where) // the same with v1, where a missing column is an error for the whole question
		old.Community, old.Version = name, 1
		if r, err := readSNMP(context.Background(), &old); err != nil || sum(r) != want {
			t.Error(name, "v1", err, r)
		}
	}
}

// The agent of Ubuntu's own net-snmp: first as it is, on a machine that is no
// printer, then with a supply table laid over it.
func TestLiveNetSNMP(t *testing.T) {
	plain, printer := os.Getenv("INK_SNMPD"), os.Getenv("INK_SNMPD_PRINTER")
	if plain == "" {
		t.Skip("INK_SNMPD not set")
	}
	if s, _ := read(t, "snmp://"+plain, ""); s.Err != errNotPrinter {
		t.Error("a computer was taken for a printer", s.Err)
	}
	if s, _ := read(t, "snmp://"+plain, "wrong"); s.Err != errSilent {
		t.Error("wrong community", s.Err)
	}
	for _, v := range []int{1, 2} {
		at, _ := parsePlace("snmp://" + printer)
		at.Version = v
		r, err := readSNMP(context.Background(), &at)
		if err != nil {
			t.Fatal(v, err)
		}
		if got := sum(r); got != "toner/black:92.5 drum/black:-3 pages:3123456789 trays:0 faults:" {
			t.Error(v, got)
		}
	}
}
