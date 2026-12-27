package main

// Getting to a printer: addresses, the choice between IPP and SNMP, and the
// search in the NAS's own network.

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var errOutside = errors.New("outside")

// home tells whether an address belongs to a private network. The app speaks to
// nothing else, so nobody can use it to reach out into the internet.
func home(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || netip.MustParsePrefix("100.64.0.0/10").Contains(a)
}

// dialer checks the address after the name was looked up, so a name cannot lead elsewhere.
func dialer(timeout time.Duration) *net.Dialer {
	return &net.Dialer{Timeout: timeout, Control: func(_, address string, _ syscall.RawConn) error {
		if a, err := netip.ParseAddrPort(address); err != nil || !home(a.Addr()) {
			return errOutside
		}
		return nil
	}}
}

// Place is where a printer is and what was learnt about reaching it.
type Place struct {
	Host      string `json:"host"`
	Port      int    `json:"port,omitempty"` // only when the user gave one
	Path      string `json:"path,omitempty"`
	Only      string `json:"only,omitempty"` // "ipp" or "snmp" when the user wrote it in front
	Secure    bool   `json:"secure,omitempty"`
	Community string `json:"community,omitempty"`
	URL       string `json:"url,omitempty"`     // the IPP address that answered
	Version   int    `json:"version,omitempty"` // 1: SNMP v1 answered, 2: v2c
}

// parsePlace accepts what people copy: 192.168.1.20, printer.lan:631,
// ipp://192.168.1.20/ipp/print, snmp://192.168.1.20.
func parsePlace(s string) (p Place, ok bool) {
	s = strings.TrimSpace(s)
	if len(s) > 200 || s == "" {
		return p, false
	}
	scheme := ""
	if i := strings.Index(s, "://"); i >= 0 {
		scheme = strings.ToLower(s[:i])
	} else {
		if a, err := netip.ParseAddr(s); err == nil && a.Is6() {
			s = "[" + s + "]"
		}
		s = "any://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil || u.Hostname() == "" {
		return p, false
	}
	p.Host, p.Path = strings.ToLower(u.Hostname()), strings.TrimSuffix(u.EscapedPath(), "/")
	for _, c := range p.Host {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune(".-_:%", c)) {
			return p, false
		}
	}
	if u.Port() != "" {
		if p.Port, err = strconv.Atoi(u.Port()); err != nil || p.Port < 1 || p.Port > 65535 {
			return p, false
		}
	}
	switch scheme {
	case "", "any":
	case "http", "https": // the address of the printer's own page: only the host is of use
		if p.Path != "" && !strings.HasPrefix(p.Path, "/ipp") && !strings.HasPrefix(p.Path, "/printers/") {
			p.Path = ""
		}
		if p.Port == 80 || p.Port == 443 || p.Port == 8080 {
			p.Port = 0
		}
	case "ipp":
		p.Only = "ipp"
	case "ipps":
		p.Only, p.Secure = "ipp", true
	case "snmp":
		p.Only, p.Path = "snmp", ""
	default:
		return p, false
	}
	return p, true
}

func (p Place) String() string {
	s := p.Host
	if strings.Contains(s, ":") {
		s = "[" + s + "]"
	}
	if p.Port > 0 {
		s += ":" + strconv.Itoa(p.Port)
	}
	if p.Only == "snmp" {
		s = "snmp://" + s
	} else if p.Secure {
		s = "ipps://" + s
	}
	return s + p.Path
}

var ippPaths = []string{"/ipp/print", "/ipp", "/ipp/printer", "/", "/ipp/port1"}

// readIPP uses the address that worked before, or finds one.
func readIPP(ctx context.Context, p *Place) (*Reading, error) {
	c := ippClient(dialer(4 * time.Second).DialContext)
	two := [2]byte{2, 0}
	if p.URL != "" {
		a, err := ippAsk(ctx, c, p.URL, two, ippWanted)
		if err == nil {
			return fromIPP(a), nil
		}
		if !errors.Is(err, errNoIPP) && !errors.Is(err, errNeedsTLS) {
			return nil, err
		}
	}
	host := net.JoinHostPort(p.Host, strconv.Itoa(max(p.Port, 631)))
	if p.Port > 0 {
		host = net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	}
	paths := ippPaths
	if p.Path != "" {
		paths = []string{p.Path}
	}
	scheme, last := "http", errNoIPP
	if p.Secure {
		scheme = "https"
	}
	for i := 0; i < len(paths); i++ {
		target := scheme + "://" + host + paths[i]
		a, err := ippAsk(ctx, c, target, two, ippWanted)
		if err == nil {
			p.URL = target
			return fromIPP(a), nil
		}
		if last = err; errors.Is(err, errNoIPP) {
			continue
		}
		// Refused in plain text: the same path again, encrypted.
		var netErr net.Error
		quiet := errors.As(err, &netErr) && netErr.Timeout() || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, errOutside) || ctx.Err() != nil
		if scheme == "http" && !quiet {
			scheme = "https"
			i--
			continue
		}
		return nil, err
	}
	return nil, last
}

func readSNMP(ctx context.Context, p *Place) (*Reading, error) {
	port := 161
	if p.Only == "snmp" && p.Port > 0 {
		port = p.Port
	}
	conn, err := dialer(4*time.Second).DialContext(ctx, "udp", net.JoinHostPort(p.Host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	community := p.Community
	if community == "" {
		community = "public"
	}
	t := &snmpTalk{conn: conn, community: community, wait: 1500 * time.Millisecond, tries: 2, left: 600}
	versions := []int{1, 0}
	if p.Version > 0 {
		versions = []int{p.Version - 1}
	}
	var system []snmpRow
	for _, v := range versions {
		t.version = v
		if system, err = t.table(ctx, mibSystem, 1); err == nil {
			p.Version = v + 1
			break
		}
	}
	if err != nil {
		p.Version = 0
		return nil, err
	}
	all := &snmpTables{System: system}
	for _, q := range []struct {
		to      *[]snmpRow
		entry   oid
		columns []uint32
	}{
		{&all.Supplies, mibSupplies, []uint32{3, 4, 5, 6, 7, 8, 9}},
		{&all.Colorant, mibColorant, []uint32{4}},
		{&all.Marker, mibMarker, []uint32{3, 4}},
		{&all.Input, mibInput, []uint32{2, 8, 9, 10, 12, 13, 18}},
		{&all.General, mibGeneral, []uint32{16, 17}},
		{&all.Printer, mibPrinter, []uint32{1, 2}},
		{&all.Device, mibDevice, []uint32{3, 5}},
		{&all.Alerts, mibAlerts, []uint32{2, 4, 5, 7, 8}},
	} {
		rows, err := t.table(ctx, q.entry, q.columns...)
		if err != nil {
			// Half an answer could look like a supply that has gone.
			return nil, err
		}
		*q.to = rows
	}
	if len(all.Supplies)+len(all.Marker)+len(all.General) == 0 {
		return nil, errNotPrinter
	}
	return fromSNMP(all), nil
}

var errNotPrinter = errors.New("something answers there, but it is not a printer")

// Said is what both ways brought.
type Said struct {
	IPP, SNMP *Reading
	Err       error // set when neither answered
}

func askPrinter(ctx context.Context, p *Place) Said {
	var s Said
	var err1, err2 error
	a, b := *p, *p
	var both sync.WaitGroup
	if p.Only != "snmp" {
		both.Go(func() { s.IPP, err1 = readIPP(ctx, &a) })
	}
	if p.Only != "ipp" {
		both.Go(func() { s.SNMP, err2 = readSNMP(ctx, &b) })
	}
	both.Wait()
	p.URL, p.Version = a.URL, b.Version
	if s.IPP == nil && s.SNMP == nil {
		s.Err = errSilent
		for _, e := range []error{errOutside, errNeedsLogin, errNotPrinter} {
			if errors.Is(err1, e) || errors.Is(err2, e) {
				s.Err = e
				break
			}
		}
		var name *net.DNSError
		if errors.As(err1, &name) || errors.As(err2, &name) {
			s.Err = name
		}
	}
	return s
}

// The search. It only runs when somebody asks for it.

type Found struct {
	Address  string `json:"address"`
	Model    string `json:"model"`
	Identity string `json:"-"`
	Known    string `json:"known,omitempty"` // the printer in the book that this is
	Moved    bool   `json:"moved,omitempty"` // it is in the book under another address
}

type Scan struct {
	mu      sync.Mutex
	Net     string  `json:"net"`
	Asked   int     `json:"asked"`
	All     int     `json:"all"`
	Running bool    `json:"running"`
	Found   []Found `json:"found"`
	stop    context.CancelFunc
}

// ownNets lists the /24 networks the NAS is in. It reads the route table, because
// the usual way needs a kind of socket that the service is not allowed to open.
func ownNets() []netip.Prefix {
	b, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return nil
	}
	return netsOf(string(b), func(to netip.Addr) (netip.Addr, bool) {
		c, err := net.Dial("udp4", netip.AddrPortFrom(to, 9).String()) // sends nothing
		if err != nil {
			return netip.Addr{}, false
		}
		defer c.Close()
		a, err := netip.ParseAddrPort(c.LocalAddr().String())
		return a.Addr(), err == nil
	})
}

func netsOf(routes string, own func(netip.Addr) (netip.Addr, bool)) (out []netip.Prefix) {
	for _, line := range strings.Split(routes, "\n") {
		f := strings.Fields(line)
		if len(f) < 8 || f[2] != "00000000" {
			continue // a heading, or a way out through a gateway
		}
		for _, virtual := range []string{"docker", "br-", "veth", "virbr", "tun", "tap", "wg", "tailscale", "zt"} {
			if strings.HasPrefix(f[0], virtual) {
				f = nil
				break
			}
		}
		if f == nil {
			continue
		}
		n, err := strconv.ParseUint(f[1], 16, 32)
		if err != nil {
			continue
		}
		first := netip.AddrFrom4([4]byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n>>24) | 1}) // the kernel writes it backwards
		if !first.IsPrivate() {
			continue
		}
		me, ok := own(first)
		if !ok || !me.Is4() || !me.IsPrivate() {
			continue
		}
		p := netip.PrefixFrom(me, 24)
		if !slices.ContainsFunc(out, func(q netip.Prefix) bool { return q.Masked() == p.Masked() }) && len(out) < 4 {
			out = append(out, p)
		}
	}
	return
}

const scanGap = 40 * time.Millisecond // 25 addresses a second at most

func (s *Scan) run(ctx context.Context, p netip.Prefix, probe func(context.Context, string) (*Reading, bool)) {
	base := p.Masked().Addr().As4()
	room := make(chan struct{}, 12)
	var all sync.WaitGroup
	tick := time.NewTicker(scanGap)
	defer tick.Stop()
	for i := 1; i < 255; i++ {
		base[3] = byte(i)
		a := netip.AddrFrom4(base)
		if a == p.Addr() {
			s.count()
			continue // the NAS itself
		}
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
		if ctx.Err() != nil {
			break
		}
		room <- struct{}{}
		all.Go(func() {
			defer func() { <-room; s.count() }()
			if r, ok := probe(ctx, a.String()); ok {
				s.mu.Lock()
				s.Found = append(s.Found, Found{Address: a.String(), Model: r.Model, Identity: r.Identity})
				s.mu.Unlock()
			}
		})
	}
	all.Wait()
	s.mu.Lock()
	s.Running = false
	s.mu.Unlock()
}

func (s *Scan) count() { s.mu.Lock(); s.Asked++; s.mu.Unlock() }

// probe asks one address whether a printer is there: one connection to port 631
// and, when that is closed, one SNMP question that only printers can answer.
func probe(ctx context.Context, host string) (*Reading, bool) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if c, err := dialer(700*time.Millisecond).DialContext(ctx, "tcp", net.JoinHostPort(host, "631")); err == nil {
		c.Close()
		if r, err := readIPP(ctx, &Place{Host: host}); err == nil {
			return r, true
		}
	}
	c, err := dialer(time.Second).DialContext(ctx, "udp", net.JoinHostPort(host, "161"))
	if err != nil {
		return nil, false
	}
	defer c.Close()
	t := &snmpTalk{conn: c, community: "public", wait: 700 * time.Millisecond, tries: 1, left: 4}
	general, err := t.table(ctx, mibGeneral, 17)
	if err != nil {
		return nil, false
	}
	if len(general) == 0 {
		if marker, err := t.table(ctx, mibMarker, 4); err != nil || len(marker) == 0 {
			return nil, false
		}
	}
	t.left = 14
	system, _ := t.table(ctx, mibSystem, 1)
	printer, _ := t.table(ctx, mibPrinter, 1)
	device, _ := t.table(ctx, mibDevice, 3)
	return fromSNMP(&snmpTables{System: system, General: general, Printer: printer, Device: device}), true
}
