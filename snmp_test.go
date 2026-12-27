package main

import (
	"context"
	"net"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func answer(id int32, status, index int, values ...[]byte) []byte {
	pdu := append(berInt(int64(id)), berInt(int64(status))...)
	pdu = append(pdu, berInt(int64(index))...)
	pdu = append(pdu, berWrap(berSequence, slices.Concat(values...))...)
	return berWrap(berSequence, slices.Concat(berInt(1), berWrap(berString, []byte("public")), berWrap(pduResponse, pdu)))
}

func TestBERNumbers(t *testing.T) {
	for _, n := range []int64{0, 1, 127, 128, 255, 256, -1, -2, -3, -128, -129, 1 << 31, -(1 << 31), 1<<63 - 1} {
		body, _, err := berExpect(berInt(n), berInteger)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := berReadInt(body, true); err != nil || got != n {
			t.Errorf("%d: got %d %v (% x)", n, got, err, body)
		}
	}
	for _, o := range []oid{{1, 3, 6, 1, 4, 1, 4294967295, 0, 128, 16383}, {0, 39}, {2, 999 - 960, 1}} {
		body, _, _ := berExpect(berName(o), berOID)
		if got, err := berReadName(body); err != nil || !slices.Equal(got, o) {
			t.Error(o, got, err)
		}
	}
}

// An agent that never moves on, or answers with other people's names, must not
// keep the app busy for ever.
func TestAgentThatGoesInCircles(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	var asked atomic.Int32
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			asked.Add(1)
			msg, _, _ := berExpect(buf[:n], berSequence)
			_, msg, _ = berExpect(msg, berInteger)
			_, msg, _ = berExpect(msg, berString)
			pdu, _, _ := berExpect(msg, pduGetNext)
			id, _, _ := berExpect(pdu, berInteger)
			num, _ := berReadInt(id, true)
			var list [][]byte
			for _, c := range []uint32{3, 4, 5, 6, 7, 8, 9} {
				list = append(list, berWrap(berSequence, append(berName(append(slices.Clone(mibSupplies), c, 1, 1)), berInt(5)...)))
			}
			pc.WriteTo([]byte("rubbish"), from)
			pc.WriteTo(answer(int32(num)+1, 0, 0, list...), from) // for somebody else
			pc.WriteTo(answer(int32(num), 0, 0, list...), from)
		}
	}()
	conn, _ := net.Dial("udp4", pc.LocalAddr().String())
	defer conn.Close()
	talk := &snmpTalk{conn: conn, version: 1, community: "public", wait: time.Second, tries: 1, left: 100}
	rows, err := talk.table(context.Background(), mibSupplies, 3, 4, 5, 6, 7, 8, 9)
	if err != nil || len(rows) != 1 || asked.Load() != 2 {
		t.Error(rows, err, asked.Load())
	}
}

func FuzzSNMP(f *testing.F) {
	name := append(slices.Clone(mibSupplies), 9, 1, 1)
	f.Add(answer(7, 0, 0, berWrap(berSequence, append(berName(name), berInt(-3)...))))
	f.Add(answer(7, 2, 1, berWrap(berSequence, append(berName(name), berNull, 0))))
	f.Add(snmpNext(0, "public", 1, []oid{name}))
	f.Fuzz(func(t *testing.T, b []byte) {
		a, err := snmpParse(b)
		if err != nil {
			return
		}
		var rows []snmpRow
		for _, v := range a.Values {
			cells := map[uint32]snmpValue{}
			for c := range uint32(20) {
				cells[c] = v
			}
			rows = append(rows, snmpRow{Key: v.Name, Cells: cells})
		}
		check(t, fromSNMP(&snmpTables{rows, rows, rows, rows, rows, rows, rows, rows, rows}))
	})
}
