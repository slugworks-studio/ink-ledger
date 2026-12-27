package main

// SNMP v1 and v2c: GetNext only, over UDP, for reading a few table columns.
// BER as in X.690, messages as in RFC 1157 and RFC 3416.

import (
	"context"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"net"
	"slices"
	"time"
)

const (
	berInteger  = 0x02
	berString   = 0x04
	berNull     = 0x05
	berOID      = 0x06
	berSequence = 0x30
	berCounter  = 0x41
	berGauge    = 0x42
	berTicks    = 0x43
	pduGetNext  = 0xa1
	pduResponse = 0xa2

	snmpMaxPacket = 65507
	snmpMaxRows   = 64 // per table; a printer has a dozen supplies and trays
)

var errSNMP = errors.New("the SNMP answer could not be read")

type oid []uint32

func (o oid) under(p oid) bool { return len(o) > len(p) && slices.Equal(o[:len(p)], p) }

// snmpValue is one variable of an answer. Kind is the BER tag; 0x80 to 0x82
// are the v2c markers for "nothing here".
type snmpValue struct {
	Name oid
	Kind byte
	Int  int64
	Text []byte
}

func berWrap(tag byte, body []byte) []byte {
	out := []byte{tag}
	switch n := len(body); {
	case n < 0x80:
		out = append(out, byte(n))
	case n < 0x100:
		out = append(out, 0x81, byte(n))
	default:
		out = append(out, 0x82, byte(n>>8), byte(n))
	}
	return append(out, body...)
}

func berInt(v int64) []byte {
	b := binary.BigEndian.AppendUint64(nil, uint64(v))
	for len(b) > 1 && (b[0] == 0 && b[1] < 0x80 || b[0] == 0xff && b[1] >= 0x80) {
		b = b[1:]
	}
	return berWrap(berInteger, b)
}

func berName(o oid) []byte {
	b := []byte{byte(o[0]*40 + o[1])}
	for _, n := range o[2:] {
		part := []byte{byte(n & 0x7f)}
		for n >>= 7; n > 0; n >>= 7 {
			part = append([]byte{byte(n&0x7f) | 0x80}, part...)
		}
		b = append(b, part...)
	}
	return berWrap(berOID, b)
}

func snmpNext(version int, community string, id int32, names []oid) []byte {
	var list []byte
	for _, n := range names {
		list = append(list, berWrap(berSequence, append(berName(n), berNull, 0))...)
	}
	pdu := append(berInt(int64(id)), berInt(0)...)
	pdu = append(pdu, berInt(0)...)
	pdu = append(pdu, berWrap(berSequence, list)...)
	msg := append(berInt(int64(version)), berWrap(berString, []byte(community))...)
	return berWrap(berSequence, append(msg, berWrap(pduGetNext, pdu)...))
}

// berTake cuts one element off the front.
func berTake(b []byte) (tag byte, body, rest []byte, err error) {
	if len(b) < 2 || b[0]&0x1f == 0x1f {
		return 0, nil, nil, errSNMP
	}
	tag = b[0]
	n, at := int(b[1]), 2
	if n >= 0x80 {
		size := n & 0x7f
		if size < 1 || size > 4 || len(b) < 2+size {
			return 0, nil, nil, errSNMP
		}
		n = 0
		for _, c := range b[2 : 2+size] {
			n = n<<8 | int(c)
		}
		at += size
	}
	if n > snmpMaxPacket || len(b)-at < n {
		return 0, nil, nil, errSNMP
	}
	return tag, b[at : at+n], b[at+n:], nil
}

func berExpect(b []byte, want byte) (body, rest []byte, err error) {
	tag, body, rest, err := berTake(b)
	if err == nil && tag != want {
		err = errSNMP
	}
	return body, rest, err
}

func berReadInt(b []byte, signed bool) (int64, error) {
	if len(b) < 1 || len(b) > 9 || len(b) == 9 && b[0] != 0 {
		return 0, errSNMP
	}
	v := int64(0)
	if signed && b[0] >= 0x80 {
		v = -1
	}
	for _, c := range b {
		v = v<<8 | int64(c)
	}
	return v, nil
}

func berReadName(b []byte) (oid, error) {
	if len(b) < 1 {
		return nil, errSNMP
	}
	o := oid{min(uint32(b[0])/40, 2), 0}
	o[1] = uint32(b[0]) - o[0]*40
	n, open := uint64(0), false
	for _, c := range b[1:] {
		n = n<<7 | uint64(c&0x7f)
		if n > 1<<32-1 {
			return nil, errSNMP
		}
		if open = c >= 0x80; !open {
			o, n = append(o, uint32(n)), 0
		}
	}
	if open || len(o) > 128 {
		return nil, errSNMP
	}
	return o, nil
}

type snmpAnswer struct {
	ID, Status, Index int
	Values            []snmpValue
}

func snmpParse(b []byte) (*snmpAnswer, error) {
	msg, _, err := berExpect(b, berSequence)
	if err != nil {
		return nil, err
	}
	if _, msg, err = berExpect(msg, berInteger); err != nil { // version
		return nil, err
	}
	if _, msg, err = berExpect(msg, berString); err != nil { // community
		return nil, err
	}
	pdu, _, err := berExpect(msg, pduResponse)
	if err != nil {
		return nil, err
	}
	a := &snmpAnswer{}
	for _, to := range []*int{&a.ID, &a.Status, &a.Index} {
		var body []byte
		if body, pdu, err = berExpect(pdu, berInteger); err != nil {
			return nil, err
		}
		n, err := berReadInt(body, true)
		if err != nil {
			return nil, err
		}
		*to = int(n)
	}
	list, _, err := berExpect(pdu, berSequence)
	for err == nil && len(list) > 0 {
		var one, body []byte
		if one, list, err = berExpect(list, berSequence); err != nil {
			break
		}
		if body, one, err = berExpect(one, berOID); err != nil {
			break
		}
		v := snmpValue{}
		if v.Name, err = berReadName(body); err != nil {
			break
		}
		if v.Kind, body, _, err = berTake(one); err != nil {
			break
		}
		switch v.Kind {
		case berInteger:
			v.Int, err = berReadInt(body, true)
		case berCounter, berGauge, berTicks, 0x46:
			v.Int, err = berReadInt(body, false)
		default:
			v.Text = slices.Clone(body)
		}
		if a.Values = append(a.Values, v); len(a.Values) > 256 {
			err = errSNMP
		}
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

// snmpTalk is a conversation with one printer.
type snmpTalk struct {
	conn      net.Conn
	version   int // 0 is v1, 1 is v2c
	community string
	wait      time.Duration
	tries     int
	left      int // questions that may still be asked in this conversation
}

var errSilent = errors.New("no answer")

func (t *snmpTalk) next(ctx context.Context, names []oid) (*snmpAnswer, error) {
	if t.left--; t.left < 0 {
		return nil, errSNMP
	}
	id := rand.Int32()
	ask := snmpNext(t.version, t.community, id, names)
	buf := make([]byte, 16<<10)
	for range t.tries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := t.conn.Write(ask); err != nil {
			return nil, err
		}
		end := time.Now().Add(t.wait)
		if d, ok := ctx.Deadline(); ok && d.Before(end) {
			end = d
		}
		t.conn.SetReadDeadline(end)
		for {
			n, err := t.conn.Read(buf)
			if err != nil {
				var late net.Error
				if errors.As(err, &late) && late.Timeout() {
					break
				}
				return nil, err // closed port
			}
			a, err := snmpParse(buf[:n])
			if err != nil || a.ID != int(id) {
				continue // late, damaged or not for us
			}
			return a, nil
		}
	}
	return nil, errSilent
}

// table reads columns below entry row by row. Each row is one question with one
// variable per column. The result is keyed by the part of the name after the
// column, so it does not matter how the printer numbers its device (some use 0).
func (t *snmpTalk) table(ctx context.Context, entry oid, columns ...uint32) ([]snmpRow, error) {
	type at struct {
		column uint32
		last   oid
	}
	var open []at
	for _, c := range columns {
		open = append(open, at{c, append(slices.Clone(entry), c)})
	}
	var rows []snmpRow
	find := func(key oid) *snmpRow {
		for i := range rows {
			if slices.Equal(rows[i].Key, key) {
				return &rows[i]
			}
		}
		rows = append(rows, snmpRow{Key: slices.Clone(key), Cells: map[uint32]snmpValue{}})
		return &rows[len(rows)-1]
	}
	for step := 0; len(open) > 0 && step < snmpMaxRows; step++ {
		names := make([]oid, len(open))
		for i, o := range open {
			names[i] = o.last
		}
		a, err := t.next(ctx, names)
		if err != nil {
			return rows, err
		}
		if a.Status != 0 {
			// v1 answers a question about one missing column with an error for all.
			if a.Index >= 1 && a.Index <= len(open) {
				open = slices.Delete(open, a.Index-1, a.Index)
				continue
			}
			if len(open) > 1 { // too big, or an agent that takes one name at a time
				for _, o := range open {
					part, err := t.table(ctx, entry, o.column)
					for _, r := range part {
						find(r.Key).Cells[o.column] = r.Cells[o.column]
					}
					if err != nil {
						return rows, err
					}
				}
			}
			return rows, nil
		}
		if len(a.Values) != len(open) {
			return rows, errSNMP
		}
		var still []at
		for i, v := range a.Values {
			column := append(slices.Clone(entry), open[i].column)
			// A name that does not grow would go round in circles.
			if v.Kind >= 0x80 || !v.Name.under(column) || slices.Compare(v.Name, open[i].last) <= 0 {
				continue
			}
			find(v.Name[len(column):]).Cells[open[i].column] = v
			still = append(still, at{open[i].column, v.Name})
		}
		open = still
	}
	return rows, nil
}

type snmpRow struct {
	Key   oid
	Cells map[uint32]snmpValue
}

func (r snmpRow) int(c uint32, none int) int {
	if v, ok := r.Cells[c]; ok && (v.Kind == berInteger || v.Kind == berCounter || v.Kind == berGauge) {
		return int(v.Int)
	}
	return none
}

func (r snmpRow) text(c uint32) string {
	if v, ok := r.Cells[c]; ok && v.Kind == berString {
		return string(v.Text)
	}
	return ""
}

func (r snmpRow) last() int {
	if len(r.Key) == 0 {
		return 0
	}
	return int(r.Key[len(r.Key)-1])
}
