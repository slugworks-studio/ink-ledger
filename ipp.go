package main

// IPP: one question (Get-Printer-Attributes) and a reader for the answer.
// RFC 8010 for the encoding, RFC 8011 for the operation.

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	ippMaxAnswer = 1 << 20 // bytes; an answer to our short list is a few thousand
	ippMaxValues = 20000
	ippMaxDepth  = 6 // collections inside collections
)

// Tags of RFC 8010 section 3.5.
const (
	tagOperation  = 0x01
	tagEnd        = 0x03
	tagPrinter    = 0x04
	tagInteger    = 0x21
	tagBoolean    = 0x22
	tagEnum       = 0x23
	tagCollection = 0x34
	tagTextLang   = 0x35
	tagNameLang   = 0x36
	tagEndColl    = 0x37
	tagKeyword    = 0x44
	tagURI        = 0x45
	tagCharset    = 0x47
	tagLanguage   = 0x48
	tagMember     = 0x4a
)

// ippValue is one value. Text is the raw bytes of everything that is not a number.
type ippValue struct {
	Tag     byte
	Int     int
	Text    string
	Members map[string][]ippValue
}

type ippAnswer struct {
	Status int
	Attrs  map[string][]ippValue // the first printer group
}

var errIPP = errors.New("the IPP answer could not be read")

// The attributes that the app asks for. Naming them keeps the answer short.
var ippWanted = []string{
	"printer-make-and-model", "printer-info", "printer-name", "printer-uuid", "printer-device-id", "printer-serial-number",
	"printer-state", "printer-state-reasons", "printer-alert", "printer-alert-description",
	"marker-names", "marker-types", "marker-colors", "marker-levels", "marker-low-levels", "marker-high-levels",
	"printer-supply", "printer-supply-description", "printer-input-tray", "media-ready",
	"printer-impressions-completed", "printer-impressions-completed-col", "printer-pages-completed", "printer-pages-completed-col",
	"printer-media-sheets-completed",
}

func ippRequest(version [2]byte, id uint32, printerURI string, wanted []string) []byte {
	b := []byte{version[0], version[1], 0x00, 0x0b}
	b = binary.BigEndian.AppendUint32(b, id)
	put := func(tag byte, name, value string) {
		b = append(b, tag)
		b = binary.BigEndian.AppendUint16(b, uint16(len(name)))
		b = append(b, name...)
		b = binary.BigEndian.AppendUint16(b, uint16(len(value)))
		b = append(b, value...)
	}
	b = append(b, tagOperation)
	put(tagCharset, "attributes-charset", "utf-8")
	put(tagLanguage, "attributes-natural-language", "en")
	put(tagURI, "printer-uri", printerURI)
	name := "requested-attributes"
	for _, w := range wanted {
		put(tagKeyword, name, w)
		name = "" // RFC 8010 3.1.5: further values have no name
	}
	return append(b, tagEnd)
}

type ippReader struct {
	b     []byte
	count int
}

func (r *ippReader) byte() (byte, error) {
	if len(r.b) == 0 {
		return 0, errIPP
	}
	c := r.b[0]
	r.b = r.b[1:]
	return c, nil
}

func (r *ippReader) field() (string, error) {
	if len(r.b) < 2 {
		return "", errIPP
	}
	n := int(binary.BigEndian.Uint16(r.b))
	if n > 0x7fff || len(r.b) < 2+n {
		return "", errIPP
	}
	s := string(r.b[2 : 2+n])
	r.b = r.b[2+n:]
	return s, nil
}

// item reads name and value after a value tag and, for a collection, its members.
func (r *ippReader) item(tag byte, depth int) (name string, v ippValue, err error) {
	if r.count++; r.count > ippMaxValues {
		return "", v, errIPP
	}
	if name, err = r.field(); err != nil {
		return
	}
	raw, err := r.field()
	if err != nil {
		return
	}
	v = ippValue{Tag: tag, Text: raw}
	switch tag {
	case tagInteger, tagEnum:
		if len(raw) != 4 {
			return name, v, errIPP
		}
		v.Int, v.Text = int(int32(binary.BigEndian.Uint32([]byte(raw)))), ""
	case tagBoolean:
		if len(raw) != 1 {
			return name, v, errIPP
		}
		v.Int, v.Text = int(raw[0]), ""
	case tagTextLang, tagNameLang:
		in := ippReader{b: []byte(raw)}
		if _, err = in.field(); err != nil {
			return
		}
		if v.Text, err = in.field(); err != nil {
			return
		}
	case tagCollection:
		v.Text = ""
		v.Members, err = r.collection(depth + 1)
	}
	return
}

func (r *ippReader) collection(depth int) (map[string][]ippValue, error) {
	if depth > ippMaxDepth {
		return nil, errIPP
	}
	out, member := map[string][]ippValue{}, ""
	for {
		tag, err := r.byte()
		if err != nil {
			return nil, err
		}
		if tag < 0x10 {
			return nil, errIPP // a group cannot begin inside a collection
		}
		_, v, err := r.item(tag, depth)
		if err != nil {
			return nil, err
		}
		switch tag {
		case tagEndColl:
			return out, nil
		case tagMember:
			member = v.Text
		default:
			out[member] = append(out[member], v)
		}
	}
}

func ippParse(b []byte) (*ippAnswer, error) {
	if len(b) < 9 || b[0] < 1 || b[0] > 9 {
		return nil, errIPP
	}
	a := &ippAnswer{Status: int(binary.BigEndian.Uint16(b[2:])), Attrs: map[string][]ippValue{}}
	r := ippReader{b: b[8:]}
	group, printers, last := byte(0), 0, ""
	for {
		tag, err := r.byte()
		if err != nil {
			// Some printers forget the end tag. What came before is complete.
			if len(a.Attrs) > 0 {
				return a, nil
			}
			return nil, err
		}
		if tag == tagEnd {
			return a, nil
		}
		if tag < 0x10 {
			if group, last = tag, ""; tag == tagPrinter {
				printers++
			}
			continue
		}
		name, v, err := r.item(tag, 0)
		if err != nil {
			return nil, err
		}
		if name == "" {
			name = last
		}
		last = name
		if group == tagPrinter && printers == 1 && name != "" {
			a.Attrs[name] = append(a.Attrs[name], v)
		}
	}
}

func (a *ippAnswer) text(name string) string {
	if v := a.Attrs[name]; len(v) > 0 && v[0].Tag >= 0x30 {
		return clean(v[0].Text, 120)
	}
	return ""
}

func (a *ippAnswer) texts(name string) (out []string) {
	for _, v := range a.Attrs[name] {
		if v.Tag >= 0x30 {
			out = append(out, v.Text)
		} else {
			out = append(out, "")
		}
	}
	return
}

func (a *ippAnswer) number(name string) (int, bool) {
	if v := a.Attrs[name]; len(v) > 0 && (v[0].Tag == tagInteger || v[0].Tag == tagEnum) {
		return v[0].Int, true
	}
	return 0, false
}

func (a *ippAnswer) numbers(name string) (out []int) {
	for _, v := range a.Attrs[name] {
		if v.Tag == tagInteger {
			out = append(out, v.Int)
		}
	}
	return
}

// ippClient talks to printers only: no proxy, no redirects, no second connection.
// Printers make their own certificates and some know only old TLS versions, so the
// certificate is not checked. Nothing secret is ever sent.
func ippClient(dial func(ctx context.Context, network, addr string) (net.Conn, error)) *http.Client {
	var suites []uint16
	for _, s := range append(tls.CipherSuites(), tls.InsecureCipherSuites()...) {
		suites = append(suites, s.ID)
	}
	return &http.Client{
		Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10, DisableCompression: true,
			ResponseHeaderTimeout: 6 * time.Second, TLSHandshakeTimeout: 6 * time.Second,
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10, CipherSuites: suites}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

var (
	errNeedsTLS   = errors.New("the printer wants an encrypted connection")
	errNeedsLogin = errors.New("the printer asks for a password")
	errNoIPP      = errors.New("no IPP at this path")
)

// ippAsk sends the question once. target is http:// or https://.
func ippAsk(ctx context.Context, c *http.Client, target string, version [2]byte, wanted []string) (*ippAnswer, error) {
	u, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	named := *u
	named.Scheme = map[string]string{"http": "ipp", "https": "ipps"}[u.Scheme]
	req, err := http.NewRequestWithContext(ctx, "POST", target, bytes.NewReader(ippRequest(version, 1, named.String(), wanted)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/ipp")
	req.Header.Set("Accept", "application/ipp")
	req.Header.Set("User-Agent", "InkLedger")
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUpgradeRequired || (res.StatusCode/100 == 3 && strings.HasPrefix(res.Header.Get("Location"), "https:")):
		return nil, errNeedsTLS
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return nil, errNeedsLogin
	case res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/ipp"):
		return nil, errNoIPP
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, ippMaxAnswer+1))
	if err != nil && len(b) == 0 {
		return nil, err
	}
	if len(b) > ippMaxAnswer {
		return nil, errIPP
	}
	a, err := ippParse(b)
	if err != nil {
		return nil, err
	}
	switch {
	case a.Status == 0x0503 && version[0] == 2: // server-error-version-not-supported
		return ippAsk(ctx, c, target, [2]byte{1, 1}, wanted)
	case a.Status == 0x0400 && len(wanted) > 1: // an old printer that chokes on the list
		return ippAsk(ctx, c, target, [2]byte{1, 1}, []string{"all"})
	case a.Status >= 0x0100 && len(a.Attrs) == 0:
		return nil, fmt.Errorf("the printer refused the question (0x%04x)", a.Status)
	}
	return a, nil
}
