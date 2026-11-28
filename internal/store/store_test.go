package store

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func fill(t *testing.T, s *Store, n int) {
	t.Helper()
	levels := []string{"log", "warn", "error"}
	for i := 1; i <= n; i++ {
		dev := "d_a"
		if i%2 == 0 {
			dev = "d_b"
		}
		if err := s.Append(Event{Seq: int64(i), Type: "console", Level: levels[i%3], DeviceID: dev, Message: fmt.Sprintf("Msg %d", i)}); err != nil {
			t.Fatal(err)
		}
	}
}

func open(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestAppendRead(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "events.jsonl"))
	fill(t, s, 5)
	evs, cur := s.Read(Query{})
	if len(evs) != 5 || cur != 5 || evs[0].Message != "Msg 1" {
		t.Fatalf("got %d eventos cursor %d", len(evs), cur)
	}
	if s.Count() != 5 || s.LastSeq() != 5 {
		t.Fatal("count/lastseq")
	}
}

func TestCursorPagination(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "events.jsonl"))
	fill(t, s, 250)
	seen := map[int64]bool{}
	var cur int64
	for {
		evs, next := s.Read(Query{Since: cur, Limit: 7})
		if len(evs) == 0 {
			break
		}
		for _, e := range evs {
			if seen[e.Seq] {
				t.Fatalf("duplicado %d", e.Seq)
			}
			seen[e.Seq] = true
		}
		cur = next
	}
	if len(seen) != 250 {
		t.Fatalf("viu %d de 250", len(seen))
	}
	// Eventos novos depois do cursor aparecem.
	s.Append(Event{Seq: 251, Type: "console", Message: "novo"})
	if evs, _ := s.Read(Query{Since: cur}); len(evs) != 1 || evs[0].Seq != 251 {
		t.Fatalf("novo evento: %+v", evs)
	}
}

func TestFilters(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "events.jsonl"))
	fill(t, s, 30)
	evs, cur := s.Read(Query{Levels: []string{"error", "warn"}, DeviceID: "d_b", Contains: "msg 1"})
	// pares (d_b) entre 10..19 cujo i%3 != 0 -> 10, 14, 16
	want := []int64{10, 14, 16}
	if len(evs) != len(want) {
		t.Fatalf("got %+v", evs)
	}
	for i, e := range evs {
		if e.Seq != want[i] {
			t.Fatalf("seq %d, want %d", e.Seq, want[i])
		}
	}
	if cur != 30 {
		t.Fatalf("cursor deve avançar até o fim mesmo filtrando: %d", cur)
	}
	if evs, _ := s.Read(Query{Types: []string{"network"}}); len(evs) != 0 {
		t.Fatal("filtro de tipo")
	}
	tail := s.Tail(Query{Levels: []string{"error"}}, 2)
	if len(tail) != 2 || tail[0].Seq != 26 || tail[1].Seq != 29 {
		t.Fatalf("tail: %+v", tail)
	}
	if ctx := s.Tail(Query{Before: 29}, 3); len(ctx) != 3 || ctx[2].Seq != 28 {
		t.Fatalf("tail before: %+v", ctx)
	}
}

func TestReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	fill(t, s, 10)
	s.Close()
	// Linha final incompleta (escrita interrompida) é descartada.
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"seq":11,"type":"cons`)
	f.Close()

	s2 := open(t, path)
	if s2.Count() != 10 || s2.LastSeq() != 10 {
		t.Fatalf("count %d last %d", s2.Count(), s2.LastSeq())
	}
	s2.Append(Event{Seq: 11, Type: "console", Message: "depois"})
	evs, _ := s2.Read(Query{Since: 9})
	if len(evs) != 2 || evs[1].Message != "depois" {
		t.Fatalf("got %+v", evs)
	}
}
