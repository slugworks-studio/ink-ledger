package main

// What a printer said, in one form for IPP and SNMP.

import (
	"encoding/hex"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxSupplies = 32
	maxTrays    = 12
	maxFaults   = 12
)

// Levels are percent of a full supply. For a waste box they are the room left.
const (
	levelNone = -1 // the printer does not say
	levelSome = -3 // the printer only says that something is left
)

type Supply struct {
	Key   string  `json:"key"` // kind/color, stable when a name changes or the source does
	Kind  string  `json:"kind"`
	Color string  `json:"color,omitempty"`
	Name  string  `json:"name"`
	Level float64 `json:"level"`
	Step  float64 `json:"step,omitempty"` // the smallest change the printer can report, if known
	Low   bool    `json:"low,omitempty"`  // the printer itself says it is low
	Empty bool    `json:"empty,omitempty"`
	Media string  `json:"media,omitempty"`  // trays: the paper in it
	Sheet int     `json:"sheets,omitempty"` // trays: how many sheets fit
	Mark  string  `json:"mark,omitempty"`   // serial number of the cartridge, when the name holds one
	index int     // the printer's own number, to match alerts
}

type Fault struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"` // the printer's own words
}

type Reading struct {
	Model    string
	Name     string
	Identity string // serial number or UUID
	Stopped  bool
	Supplies []Supply
	Trays    []Supply
	Faults   []Fault
	Pages    int // life counter, -1 when the printer has none
	Color    int
}

// clean makes a printer's text safe to keep and short enough to show.
func clean(s string, most int) string {
	if !utf8.ValidString(s) {
		var b strings.Builder
		for _, c := range []byte(s) {
			b.WriteRune(rune(c)) // Latin-1, the usual other one
		}
		s = b.String()
	}
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }), " ")
	if utf8.RuneCountInString(s) > most {
		s = string([]rune(s)[:most-1]) + "…"
	}
	return s
}

// Types of RFC 3805 (PrtMarkerSuppliesTypeTC). IPP writes the same words, some
// printers with dashes, some without.
var snmpKinds = map[int]string{3: "toner", 4: "wastetoner", 5: "ink", 6: "inkcartridge", 7: "inkribbon", 8: "wasteink", 9: "opc", 10: "developer",
	11: "fuseroil", 12: "solidwax", 13: "ribbonwax", 14: "wastewax", 15: "fuser", 16: "coronawire", 17: "fuseroilwick", 18: "cleanerunit", 19: "fusercleaningpad",
	20: "transferunit", 21: "tonercartridge", 22: "fuseroiler", 23: "water", 24: "wastewater", 25: "gluewateradditive", 26: "wastepaper", 27: "bindingsupply",
	28: "bandingsupply", 29: "stitchingwire", 30: "shrinkwrap", 31: "paperwrap", 32: "staples", 33: "inserts", 34: "covers"}

var kinds = map[string]string{"toner": "toner", "tonercartridge": "toner", "ink": "ink", "inkcartridge": "ink", "solidwax": "ink", "inkribbon": "ribbon", "ribbonwax": "ribbon",
	"wastetoner": "waste", "wasteink": "waste", "wastewax": "waste", "wastewater": "waste", "wastepaper": "waste", "opc": "drum", "developer": "developer",
	"fuser": "fuser", "fuseroil": "fuser", "fuseroilwick": "fuser", "fuseroiler": "fuser", "fusercleaningpad": "fuser", "transferunit": "belt",
	"cleanerunit": "cleaner", "coronawire": "drum", "staples": "staples", "stitchingwire": "staples"}

// Words in names, for printers that call everything "other".
var kindWords = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"waste", regexp.MustCompile(`waste|absorber|maintenance (box|cartridge|tank)|resttoner|r[ée]cup|residu|廃|폐|废|廢`)},
	{"belt", regexp.MustCompile(`belt|transfer|courroie|correa|転写|전사|转印|轉印`)},
	{"fuser", regexp.MustCompile(`fus(er|ing)|fixier|定着|정착|定影`)},
	{"drum", regexp.MustCompile(`drum|photoconductor|imaging|trommel|tambour|tambor|ドラム|드럼|感光|硒鼓`)},
	{"developer", regexp.MustCompile(`developer|entwickler|現像|현상|显影|顯影`)},
	{"staples", regexp.MustCompile(`staple|heftklammer|agrafe|grapa`)},
	{"toner", regexp.MustCompile(`toner|トナー|토너|碳粉|墨粉`)},
	{"ink", regexp.MustCompile(`\bink|tinte|encre|tinta|インク|잉크|墨`)},
}

func kindOf(word, name string) string {
	if k := kinds[strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.ToLower(word))]; k != "" {
		// Several makers file the drum under "toner" or the belt under "other".
		if k != "toner" && k != "ink" {
			return k
		}
		if low := strings.ToLower(name); !strings.Contains(low, "toner") && kindWords[3].re.MatchString(low) {
			return "drum"
		}
		return k
	}
	low := strings.ToLower(name)
	for _, w := range kindWords {
		if w.re.MatchString(low) {
			return w.kind
		}
	}
	return "other"
}

// colorWords is searched in order, so that "light cyan" is found before "cyan".
var colorWords = []struct {
	color string
	re    *regexp.Regexp
}{
	{"tricolor", regexp.MustCompile(`tri-?colou?r|three.?colou?r|cmy\b|cyan.*magenta.*yellow|dreifarb|3色`)},
	{"lightcyan", regexp.MustCompile(`(light|photo|hell|pale)[ -]?cyan|cyan (clair|light)|ライトシアン|\blc\b`)},
	{"lightmagenta", regexp.MustCompile(`(light|photo|hell|pale)[ -]?magenta|magenta (clair|light)|ライトマゼンタ|\blm\b`)},
	{"photoblack", regexp.MustCompile(`photo[ -]?(black|schwarz)|フォトブラック|\bpbk\b`)},
	{"matteblack", regexp.MustCompile(`matte?[ -]?black|マットブラック|\bmbk\b`)},
	{"lightgray", regexp.MustCompile(`light[ -]?(gr[ae]y|black)|ライトグレ`)},
	{"gray", regexp.MustCompile(`gr[ae]y|grau|gris|グレー|회색|灰`)},
	{"black", regexp.MustCompile(`black|schwarz|noir|negr|nero|preto|ブラック|黒|검정|블랙|黑|\b(bk|pgbk)\b`)},
	{"cyan", regexp.MustCompile(`cyan|cian|zyan|シアン|시안|사이안|청록|青|\bc\b`)},
	{"magenta", regexp.MustCompile(`magenta|マゼンタ|마젠타|마젠|자홍|品红|洋紅|洋红|\bm\b`)},
	{"yellow", regexp.MustCompile(`yellow|gelb|jaune|amarill|amarel|giallo|イエロー|노랑|옐로|黄|黃|\by\b`)},
	{"red", regexp.MustCompile(`\bred\b|\brot\b|rouge|rojo|レッド|빨강`)},
	{"blue", regexp.MustCompile(`blue|blau|bleu|azul|ブルー|파랑`)},
	{"green", regexp.MustCompile(`green|grün|vert\b|verde|グリーン|초록`)},
	{"orange", regexp.MustCompile(`orange|naranja|オレンジ`)},
	{"white", regexp.MustCompile(`white|weiß|blanc|blanco|ホワイト|흰`)},
	{"clear", regexp.MustCompile(`clear|gloss|chroma optimizer|transparent|クリア|투명`)},
}

func colorOf(words ...string) string {
	for _, w := range words {
		low := strings.ToLower(w)
		if strings.HasPrefix(low, "#") {
			if c := colorOfHex(low); c != "" {
				return c
			}
			continue
		}
		for _, c := range colorWords {
			if c.re.MatchString(low) {
				return c.color
			}
		}
	}
	return ""
}

// colorOfHex names an sRGB value of marker-colors. Several values in one string
// mean a cartridge with several inks.
func colorOfHex(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 14 && strings.Count(s, "#") >= 2 {
		return "tricolor"
	}
	if len(s) != 7 {
		return ""
	}
	b, err := hex.DecodeString(s[1:])
	if err != nil {
		return ""
	}
	lo, hi := min(b[0], b[1], b[2]), max(b[0], b[1], b[2])
	bit := func(c byte) int {
		if int(c)*2 > int(lo)+int(hi) {
			return 1
		}
		return 0
	}
	if hi-lo < 40 {
		switch {
		case hi < 70:
			return "black"
		case hi < 170:
			return "gray"
		case hi < 240:
			return "lightgray"
		}
		return "clear"
	}
	light := lo > 110
	switch bit(b[0])<<2 | bit(b[1])<<1 | bit(b[2]) {
	case 0b011:
		if light {
			return "lightcyan"
		}
		return "cyan"
	case 0b101:
		if light {
			return "lightmagenta"
		}
		return "magenta"
	case 0b110:
		return "yellow"
	case 0b100:
		return "red"
	case 0b010:
		return "green"
	}
	return "blue"
}

// share turns a level and a capacity into percent, with the special values of
// RFC 3805: -1 no limit, -2 unknown, -3 at least something is left.
func share(level, most int, percent bool) (value, step float64) {
	switch {
	case level == -3:
		return levelSome, 0
	case level < 0:
		return levelNone, 0
	case percent && level <= 100:
		return float64(level), 0
	case most > 0:
		return min(100, float64(level)*100/float64(most)), 100 / float64(most)
	case level == 0:
		return levelNone, 0 // zero of an unknown number says nothing
	}
	return levelNone, 0
}

// Samsung and Xerox write the serial number of the cartridge into its name.
var serial = regexp.MustCompile(`(?i)[,; ]*\bS/?N[:;, ]+([A-Z0-9-]{6,40})`)

// finish gives every supply its key and drops what is too much.
func finish(list []Supply, most int) []Supply {
	if len(list) > most {
		list = list[:most]
	}
	seen := map[string]int{}
	for i := range list {
		s := &list[i]
		if m := serial.FindStringSubmatchIndex(s.Name); m != nil {
			s.Mark = clean(s.Name[m[2]:m[3]], 40)
			s.Name = s.Name[:m[0]] + s.Name[m[1]:]
		}
		s.Name = strings.Trim(clean(s.Name, 80), " ,;")
		s.Media = clean(s.Media, 60)
		if s.Step < 1 {
			s.Step = 0
		}
		s.Level = float64(int(s.Level*10+0.5*sign(s.Level))) / 10
		key := s.Kind
		if s.Color != "" {
			key += "/" + s.Color
		}
		if seen[key]++; seen[key] > 1 {
			key += "/" + strconv.Itoa(seen[key])
		}
		s.Key = key
	}
	return list
}

func sign(f float64) float64 {
	if f < 0 {
		return -1
	}
	return 1
}

// pairs reads "name=value;name=value;" of PWG 5100.13.
func pairs(s string) map[string]string {
	out := map[string]string{}
	for _, p := range strings.Split(s, ";") {
		if k, v, ok := strings.Cut(p, "="); ok && len(out) < 32 {
			out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	return out
}

func whole(m map[string]string, key string, none int) int {
	if n, err := strconv.Atoi(m[key]); err == nil {
		return n
	}
	return none
}

func fromIPP(a *ippAnswer) *Reading {
	r := &Reading{Model: a.text("printer-make-and-model"), Name: a.text("printer-info"), Pages: -1, Color: -1}
	if r.Name == "" {
		r.Name = a.text("printer-name")
	}
	if r.Identity = a.text("printer-uuid"); r.Identity == "" {
		id := pairs(strings.ReplaceAll(a.text("printer-device-id"), ":", "="))
		for _, k := range []string{"sn", "sern", "serialnumber"} {
			if id[k] != "" {
				r.Identity = id[k]
			}
		}
	}
	state, _ := a.number("printer-state")
	r.Stopped = state == 5
	var low, empty bool
	for _, w := range a.texts("printer-state-reasons") {
		code, bad := reasonOf(w, r.Stopped)
		low = low || strings.Contains(w, "-low") && !strings.HasPrefix(w, "media")
		empty = empty || strings.HasPrefix(w, "toner-empty") || strings.HasPrefix(w, "marker-supply-empty") || strings.HasPrefix(w, "marker-ink-empty")
		if bad {
			r.addFault(code, "")
		}
	}
	r.Supplies = ippSupplies(a)
	// The reasons do not say which supply. With one supply there is no question.
	if inks := slices.Collect(func(yield func(int) bool) {
		for i, s := range r.Supplies {
			if s.Kind == "toner" || s.Kind == "ink" {
				if !yield(i) {
					return
				}
			}
		}
	}); len(inks) == 1 {
		r.Supplies[inks[0]].Low = r.Supplies[inks[0]].Low || low
		r.Supplies[inks[0]].Empty = empty
	}

	ready := a.texts("media-ready")
	raw := a.texts("printer-input-tray")
	for i, t := range raw {
		m := pairs(t)
		s := Supply{Kind: "paper", Name: m["name"], Sheet: whole(m, "maxcapacity", 0), Media: m["medianame"], index: whole(m, "index", i+1)}
		s.Level, s.Step = share(whole(m, "level", -2), s.Sheet, strings.EqualFold(m["unit"], "percent"))
		s.Empty = s.Level == 0
		if s.Media == "" && len(ready) == len(raw) {
			s.Media = ready[i]
		}
		if strings.EqualFold(s.Name, "auto") || strings.Contains(strings.ToLower(m["type"]), "manual") && s.Level < 0 {
			continue // not a tray that holds paper
		}
		r.Trays = append(r.Trays, s)
	}
	r.Trays = finish(r.Trays, maxTrays)

	for _, n := range []string{"printer-impressions-completed", "printer-pages-completed", "printer-media-sheets-completed"} {
		if v, ok := a.number(n); ok && v >= 0 {
			r.Pages = v
			break
		}
	}
	for _, n := range []string{"printer-impressions-completed-col", "printer-pages-completed-col"} {
		if v := a.Attrs[n]; len(v) > 0 && v[0].Members != nil {
			mono, color := 0, 0
			for k, m := range v[0].Members {
				if len(m) == 0 || m[0].Tag != tagInteger || m[0].Int < 0 {
					continue
				}
				switch {
				case strings.HasPrefix(k, "full-color"), strings.HasPrefix(k, "process-color"), strings.HasPrefix(k, "highlight-color"):
					color += m[0].Int
				default:
					mono += m[0].Int
				}
			}
			if r.Color = color; r.Pages < 0 {
				r.Pages = mono + color
			}
			break
		}
	}
	return r
}

func ippSupplies(a *ippAnswer) []Supply {
	names, types, colors, levels := a.texts("marker-names"), a.texts("marker-types"), a.texts("marker-colors"), a.numbers("marker-levels")
	at := func(list []string, i, all int) string {
		if len(list) == all {
			return list[i]
		}
		return ""
	}
	var plain []Supply
	lows, highs := a.numbers("marker-low-levels"), a.numbers("marker-high-levels")
	for i := range names {
		s := Supply{Name: names[i], Kind: kindOf(at(types, i, len(names)), names[i]), Color: colorOf(at(colors, i, len(names)), names[i]), Level: levelNone, index: i + 1}
		if len(levels) == len(names) {
			s.Level, _ = share(levels[i], 100, true)
			// marker-levels of a waste box say how full it is, not the room left.
			if s.Kind == "waste" && s.Level >= 0 {
				s.Level = 100 - s.Level
			}
			if len(lows) == len(names) && s.Kind != "waste" && s.Level >= 0 && lows[i] > 0 && lows[i] < 50 {
				s.Low = int(s.Level) <= lows[i]
			}
			if len(highs) == len(names) && s.Kind == "waste" && s.Level >= 0 && highs[i] > 50 && highs[i] < 100 {
				s.Low = 100-int(s.Level) >= highs[i]
			}
		}
		plain = append(plain, s)
	}
	var rich []Supply
	described := a.texts("printer-supply-description")
	raw := a.texts("printer-supply")
	for i, t := range raw {
		m := pairs(t)
		if m["type"] == "" && m["level"] == "" {
			continue
		}
		s := Supply{Name: at(described, i, len(raw)), index: whole(m, "index", i+1)}
		if s.Name == "" {
			s.Name = at(names, i, len(raw))
		}
		s.Kind = kindOf(m["type"], s.Name)
		if strings.EqualFold(m["class"], "receptacleThatIsFilled") {
			s.Kind = "waste"
		}
		s.Color = colorOf(m["colorantname"], at(colors, i, len(raw)), s.Name)
		s.Level, s.Step = share(whole(m, "level", -2), whole(m, "maxcapacity", -2), strings.EqualFold(m["unit"], "percent"))
		rich = append(rich, s)
	}
	for i := range rich { // the older attributes may know a level that the newer do not
		if len(rich) == len(plain) && rich[i].Level < 0 && plain[i].Level >= 0 {
			rich[i].Level = plain[i].Level
		}
		if len(rich) == len(plain) {
			rich[i].Low = plain[i].Low
		}
	}
	list := rich
	if known(plain) > known(rich) || len(rich) == 0 {
		list = plain
	}
	for i := range list {
		tidy(&list[i])
	}
	return finish(list, maxSupplies)
}

func tidy(s *Supply) {
	if s.Kind == "waste" || s.Kind == "belt" || s.Kind == "fuser" || s.Kind == "staples" || s.Kind == "cleaner" {
		s.Color = ""
	}
	if s.Level == 0 {
		s.Empty = true
	}
}

func known(list []Supply) (n int) {
	for _, s := range list {
		if s.Level >= 0 {
			n++
		}
	}
	return
}

func (r *Reading) addFault(code, detail string) {
	if code == "" {
		return
	}
	detail = clean(detail, 120)
	for i := range r.Faults {
		if r.Faults[i].Code == code {
			if r.Faults[i].Detail == "" {
				r.Faults[i].Detail = detail
			}
			return
		}
	}
	if len(r.Faults) < maxFaults {
		r.Faults = append(r.Faults, Fault{code, detail})
	}
}

var reasons = map[string]string{"media-jam": "jam", "cover-open": "open", "door-open": "open", "interlock-open": "open", "media-empty": "paper", "media-needed": "paper",
	"input-tray-missing": "tray", "toner-empty": "empty", "marker-supply-empty": "empty", "marker-ink-empty": "empty", "marker-supply-missing": "missing",
	"marker-waste-full": "waste", "marker-waste-ink-receptacle-full": "waste", "marker-waste-toner-receptacle-full": "waste", "output-area-full": "output",
	"output-tray-missing": "tray", "opc-life-over": "drum", "developer-empty": "empty", "fuser-over-temp": "heat", "fuser-under-temp": "heat", "paused": "paused",
	"shutdown": "", "none": "", "other": "other", "spool-area-full": "", "timed-out": "", "connecting-to-device": "", "stopped-partly": "", "stopping": "", "moving-to-paused": ""}

// reasonOf turns a printer-state-reasons keyword into a fault, if it is one.
// RFC 8011 5.4.12: "-report" may be ignored; without an ending it is an error
// when the printer has stopped.
func reasonOf(word string, stopped bool) (code string, bad bool) {
	base, grade := word, ""
	for _, g := range []string{"report", "warning", "error"} {
		if b, ok := strings.CutSuffix(word, "-"+g); ok {
			base, grade = b, g
		}
	}
	code, listed := reasons[base]
	if !listed {
		if grade == "error" {
			return "other", true
		}
		return "", false
	}
	if grade == "" {
		grade = "warning"
		if stopped {
			grade = "error"
		}
	}
	// An open door or a jam is one whatever the ending. Paper missing in a tray
	// that nobody uses is not.
	return code, code != "" && (grade == "error" || code == "jam" || code == "open")
}

// Names of the Printer MIB, RFC 3805, and the Host Resources MIB, RFC 2790.
var (
	mibSystem   = oid{1, 3, 6, 1, 2, 1, 1}            // 1: sysDescr
	mibDevice   = oid{1, 3, 6, 1, 2, 1, 25, 3, 2, 1}  // 3: description, 5: running, warning or down
	mibPrinter  = oid{1, 3, 6, 1, 2, 1, 25, 3, 5, 1}  // 1: status, 2: error bits
	mibGeneral  = oid{1, 3, 6, 1, 2, 1, 43, 5, 1, 1}  // 16: name, 17: serial number
	mibInput    = oid{1, 3, 6, 1, 2, 1, 43, 8, 2, 1}  // 2 type, 8 unit, 9 most, 10 level, 12 media, 13 name, 18 description
	mibMarker   = oid{1, 3, 6, 1, 2, 1, 43, 10, 2, 1} // 3 unit, 4 life count
	mibSupplies = oid{1, 3, 6, 1, 2, 1, 43, 11, 1, 1} // 3 colorant, 4 class, 5 type, 6 name, 7 unit, 8 most, 9 level
	mibColorant = oid{1, 3, 6, 1, 2, 1, 43, 12, 1, 1} // 4 value
	mibAlerts   = oid{1, 3, 6, 1, 2, 1, 43, 18, 1, 1} // 2 severity, 4 group, 5 index, 7 code, 8 text
)

// Codes of prtAlertCode that are faults when they stop the printer, by group of ten.
func alertFault(group, code int) string {
	switch code {
	case 3, 5, 18, 501:
		return "open"
	case 8:
		return "jam"
	case 808, 809, 810:
		return "paper"
	case 9, 801, 901:
		if group == 11 {
			return "missing"
		}
		return "tray"
	case 1101, 1102, 1103, 1114:
		return "empty"
	case 1115:
		return "missing"
	case 1109, 1110:
		return "waste"
	case 1112:
		return "drum"
	case 903, 1303:
		return "output"
	case 1001, 1002, 1003, 1004, 35, 36, 38:
		return "heat"
	case 13, 11, 17:
		switch group {
		case 8:
			return "paper"
		case 11:
			return "empty"
		}
	case 15:
		if group == 11 {
			return "waste"
		}
		return "output"
	}
	return ""
}

type snmpTables struct {
	System, Device, Printer, General, Input, Marker, Supplies, Colorant, Alerts []snmpRow
}

func fromSNMP(t *snmpTables) *Reading {
	r := &Reading{Pages: -1, Color: -1}
	first := func(rows []snmpRow, c uint32, most int) string {
		for _, w := range rows {
			if s := clean(w.text(c), most); s != "" {
				return s
			}
		}
		return ""
	}
	// The printer's own row in the device table; other rows are its network card and memory.
	if len(t.Printer) > 0 {
		for _, d := range t.Device {
			if slices.Equal(d.Key, t.Printer[0].Key) {
				r.Model = clean(d.text(3), 120)
				r.Stopped = d.int(5, 0) == 5
			}
		}
	}
	if r.Model == "" {
		r.Model = first(t.System, 1, 120)
	}
	r.Name, r.Identity = first(t.General, 16, 120), first(t.General, 17, 120)

	colorants := map[int]string{}
	for _, c := range t.Colorant {
		colorants[c.last()] = c.text(4)
	}
	for _, s := range t.Supplies {
		word := snmpKinds[s.int(5, 1)]
		v := Supply{Name: s.text(6), index: s.last()}
		v.Kind = kindOf(word, v.Name)
		if s.int(4, 0) == 4 {
			v.Kind = "waste"
		}
		v.Color = colorOf(colorants[s.int(3, 0)], v.Name)
		v.Level, v.Step = share(s.int(9, -2), s.int(8, -2), s.int(7, 0) == 19)
		tidy(&v)
		r.Supplies = append(r.Supplies, v)
	}
	r.Supplies = finish(r.Supplies, maxSupplies)

	for _, s := range t.Input {
		v := Supply{Kind: "paper", Name: s.text(13), Media: s.text(12), Sheet: max(0, s.int(9, 0)), index: s.last()}
		if clean(v.Name, 9) == "" {
			v.Name = s.text(18)
		}
		v.Level, v.Step = share(s.int(10, -2), v.Sheet, false)
		v.Empty = v.Level == 0
		if kind := s.int(2, 0); kind == 5 && v.Level < 0 { // sheetFeedManual
			continue
		}
		r.Trays = append(r.Trays, v)
	}
	r.Trays = finish(r.Trays, maxTrays)

	for _, m := range t.Marker {
		// impressions(7), sheets(8) and, from before the units were kept to, anything else but time and length
		if u := m.int(3, 7); u == 7 || u == 8 || u <= 2 {
			if n := m.int(4, -1); n >= 0 && r.Pages < 0 {
				r.Pages = n
			}
		}
	}

	for _, a := range t.Alerts {
		group, at, code, text := a.int(4, 0), a.int(5, -1), a.int(7, 0), a.text(8)
		if group == 11 {
			for i := range r.Supplies {
				if s := &r.Supplies[i]; s.index == at {
					s.Low = s.Low || slices.Contains([]int{10, 12, 14, 16, 1104, 1105, 1106, 1107, 1108, 1111, 1113}, code)
					s.Empty = s.Empty || slices.Contains([]int{11, 13, 15, 17, 1101, 1102, 1103, 1109, 1110, 1112, 1114}, code)
				}
			}
		}
		f := alertFault(group, code)
		if critical := a.int(2, 0) == 3; f != "" && (critical || f == "jam" || f == "open") {
			r.addFault(f, text)
		} else if f == "" && critical && r.Stopped {
			r.addFault("other", text)
		}
	}
	// Error bits of RFC 2790, for printers without an alert table.
	if len(t.Printer) > 0 {
		bits := []byte(t.Printer[0].text(2))
		on := func(n int) bool { return n/8 < len(bits) && bits[n/8]&(0x80>>(n%8)) != 0 }
		for _, b := range []struct {
			bit   int
			code  string
			whole bool // counts only when the printer has stopped
		}{{1, "paper", true}, {3, "empty", true}, {4, "open", false}, {5, "jam", false}, {8, "tray", true}, {9, "tray", true}, {10, "missing", true}, {12, "output", true}} {
			if on(b.bit) && (r.Stopped || !b.whole) {
				r.addFault(b.code, "")
			}
		}
		if on(2) && len(r.Supplies) == 1 {
			r.Supplies[0].Low = true
		}
	}
	return r
}
