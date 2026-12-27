package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func sum(r *Reading) string {
	var b strings.Builder
	for _, s := range r.Supplies {
		fmt.Fprintf(&b, "%s:%v", s.Key, s.Level)
		if s.Low {
			b.WriteString("low")
		}
		if s.Empty {
			b.WriteString("empty")
		}
		b.WriteString(" ")
	}
	fmt.Fprintf(&b, "pages:%d trays:%d faults:", r.Pages, len(r.Trays))
	for i, f := range r.Faults {
		if i > 0 {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "%s(%s)", f.Code, f.Detail)
	}
	return b.String()
}

func str(tag byte, list ...string) (out []ippValue) {
	for _, s := range list {
		out = append(out, ippValue{Tag: tag, Text: s})
	}
	return
}

func num(list ...int) (out []ippValue) {
	for _, n := range list {
		out = append(out, ippValue{Tag: tagInteger, Int: n})
	}
	return
}

func TestSpecialLevels(t *testing.T) {
	for _, c := range []struct {
		level, most int
		percent     bool
		want        float64
	}{
		{8280, 12000, false, 69}, {19740, 21000, false, 94}, {-3, -2, false, levelSome}, {-3, 100, false, levelSome}, {-2, 100, false, levelNone}, {-1, -1, false, levelNone},
		{40, -2, true, 40}, {40, 0, true, 40}, {0, -2, false, levelNone}, {0, 100, false, 0}, {150, 100, false, 100}, {77, -2, false, levelNone}, {-9, 100, true, levelNone},
	} {
		if got, _ := share(c.level, c.most, c.percent); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}

func TestNamesOfColoursAndKinds(t *testing.T) {
	for in, want := range map[string]string{
		"black": "black", "Schwarze Tonerkassette": "black", "Cartouche d'encre noire": "black", "シアンインク": "cyan", "검정 토너": "black", "黄色墨盒": "yellow", "Light Cyan Ink": "lightcyan",
		"Cartucho magenta": "magenta", "Matte Black": "matteblack", "Tri-color Cartridge": "tricolor", "Photo Black": "photoblack", "TK-5240C": "", "Toner (K)": "",
		"#00FFFF#FF00FF#FFFF00": "tricolor", "#000000": "black", "#00ffff": "cyan", "#E4007F": "magenta", "#ffff00": "yellow", "#00AEEF": "cyan", "#zzz": "", "none": "", "Gray": "gray", "Waste Toner Box": "",
	} {
		if got := colorOf(in); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
	for _, c := range [][3]string{{"other", "Belt Unit", "belt"}, {"tonerCartridge", "Drum Cartridge", "drum"}, {"toner-cartridge", "Black Toner", "toner"}, {"waste-ink", "", "waste"},
		{"", "Maintenance Box", "waste"}, {"other", "Imaging Unit", "drum"}, {"unknown", "Something", "other"}, {"opc", "x", "drum"}, {"wasteToner", "Resttonerbehälter", "waste"}} {
		if got := kindOf(c[0], c[1]); got != c[2] {
			t.Errorf("%v: got %q", c, got)
		}
	}
}

func TestIPPSupplies(t *testing.T) {
	a := &ippAnswer{Attrs: map[string][]ippValue{
		"printer-state":         {{Tag: tagEnum, Int: 5}},
		"printer-state-reasons": str(tagKeyword, "marker-supply-low-warning", "media-empty-error", "media-low-report"),
		"marker-names":          str(0x42, "Black", "Colour", "Waste ink"),
		"marker-types":          str(tagKeyword, "ink-cartridge", "inkCartridge", "waste-ink"),
		"marker-colors":         str(0x42, "#000000", "#00FFFF#FF00FF#FFFF00", "none"),
		"marker-levels":         num(33, -3, 20),
		"marker-low-levels":     num(35, 10, 0),
		"marker-high-levels":    num(100, 100, 95),
		"printer-impressions-completed-col": {{Tag: tagCollection, Members: map[string][]ippValue{
			"monochrome": num(700), "full-color": num(200), "full-color-two-sided": num(100), "blank": num(-5)}}},
	}}
	r := fromIPP(a)
	if got := sum(r); got != "ink/black:33low ink/tricolor:-3 waste:80 pages:1000 trays:0 faults:paper()" || r.Color != 300 {
		t.Error(got, r.Color)
	}
	// printer-supply that knows less than the older attributes
	a.Attrs["printer-supply"] = str(0x30, "type=ink;maxcapacity=100;level=-2;colorantname=black", "TYPE=Ink; MaxCapacity=100; Level=-2;", "class=receptacleThatIsFilled;type=wasteInk;level=-2;")
	if got := sum(fromIPP(a)); !strings.HasPrefix(got, "ink/black:33low ink/tricolor:-3") && !strings.HasPrefix(got, "ink/black:33low ink/tricolor:-1") {
		t.Error(got)
	}
	// rubbish must not break anything
	a.Attrs["printer-supply"] = str(0x30, "", ";;;==", "level", strings.Repeat("a=b;", 9000))
	a.Attrs["marker-names"] = append(a.Attrs["marker-names"], num(4)...)
	fromIPP(a)
}

// testdata/ippeveprinter.bin is the answer of cups-ipp-utils 2.4.7 as it came over the wire.
func TestRecordedIPPAnswer(t *testing.T) {
	b, err := os.ReadFile("testdata/ippeveprinter.bin")
	if err != nil {
		t.Fatal(err)
	}
	a, err := ippParse(b)
	if err != nil {
		t.Fatal(err)
	}
	if got := sum(fromIPP(a)); got != "waste:25 toner/black:75 pages:-1 trays:2 faults:" {
		t.Error(got)
	}
	for i := range b { // cut anywhere, it ends in an answer or an error
		ippParse(b[:i])
	}
}

func TestReasons(t *testing.T) {
	for _, c := range []struct {
		word    string
		stopped bool
		code    string
		bad     bool
	}{{"media-jam-error", true, "jam", true}, {"media-jam", false, "jam", true}, {"media-jam-report", false, "jam", true}, {"media-empty-warning", false, "paper", false}, {"media-empty", true, "paper", true},
		{"none", false, "", false}, {"cover-open-warning", false, "open", true}, {"vendor-thing-error", true, "other", true}, {"vendor-thing-warning", false, "", false}, {"toner-low-report", false, "", false}} {
		if code, bad := reasonOf(c.word, c.stopped); code != c.code && c.bad || bad != c.bad {
			t.Errorf("%+v: got %s %v", c, code, bad)
		}
	}
}

func TestSerialNumberInName(t *testing.T) {
	l := finish([]Supply{{Kind: "toner", Color: "black", Name: "Black Toner S/N:CRUM-10042512345", Level: 40}}, 9)
	if l[0].Name != "Black Toner" || l[0].Mark != "CRUM-10042512345" {
		t.Errorf("%+v", l[0])
	}
}

func TestPlaces(t *testing.T) {
	for in, want := range map[string]string{"192.168.1.20": "192.168.1.20", " Printer.LAN ": "printer.lan", "ipp://10.0.0.5:631/ipp/print": "10.0.0.5:631/ipp/print", "http://10.0.0.5/hp/device/info.html": "10.0.0.5",
		"snmp://10.0.0.5:1161": "snmp://10.0.0.5:1161", "ipps://a:4431/x": "ipps://a:4431/x", "fe80::1": "[fe80::1]", "https://nas:631/printers/Office": "nas:631/printers/Office",
		"": "-", "ftp://x": "-", "http://u:p@h/": "-", "a b": "-", "x:99999": "-", "<b>": "-", "10.0.0.5/../../etc": "10.0.0.5/../../etc"} {
		p, ok := parsePlace(in)
		got := "-"
		if ok {
			got = p.String()
		}
		if got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
	s, _ := read(t, "8.8.8.8", "")
	if s.Err != errOutside {
		t.Error("would have spoken to the internet", s.Err)
	}
}

func FuzzIPP(f *testing.F) {
	if b, err := os.ReadFile("testdata/ippeveprinter.bin"); err == nil {
		f.Add(b)
	}
	f.Add([]byte("\x02\x00\x00\x00\x00\x00\x00\x01\x04\x34\x00\x01a\x00\x00\x4a\x00\x00\x00\x01b\x21\x00\x00\x00\x04\x00\x00\x00\x07\x37\x00\x00\x00\x00\x03"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if a, err := ippParse(b); err == nil {
			check(t, fromIPP(a))
		}
	})
}

func check(t *testing.T, r *Reading) {
	if len(r.Supplies) > maxSupplies || len(r.Trays) > maxTrays || len(r.Faults) > maxFaults {
		t.Fatal("too much")
	}
	seen := map[string]bool{}
	for _, s := range append(r.Supplies, r.Trays...) {
		if s.Level != levelNone && s.Level != levelSome && (s.Level < 0 || s.Level > 100) || len(s.Name) > 400 {
			t.Fatalf("%+v", s)
		}
	}
	for _, s := range r.Supplies {
		if seen[s.Key] {
			t.Fatal("twice", s.Key)
		}
		seen[s.Key] = true
	}
}

func FuzzPairs(f *testing.F) {
	f.Add("index=1;class=receptacleThatIsFilled;type=wasteToner;unit=percent;maxcapacity=100;level=25;colorantname=unknown;", "Waste S/N:ABCDEF12", "#00ffff")
	f.Fuzz(func(t *testing.T, supply, name, color string) {
		check(t, fromIPP(&ippAnswer{Attrs: map[string][]ippValue{"printer-supply": str(0x30, supply, supply), "printer-supply-description": str(0x41, name, name), "marker-names": str(0x42, name),
			"marker-colors": str(0x42, color), "printer-input-tray": str(0x30, supply), "printer-state-reasons": str(tagKeyword, name)}}))
	})
}
