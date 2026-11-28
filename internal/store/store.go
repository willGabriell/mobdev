package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
)

const (
	DefaultLimit = 100
	MaxLimit     = 1000
)

// Query filtra a leitura. Since e Before são exclusivos; zero significa sem limite.
type Query struct {
	Since    int64
	Before   int64
	Limit    int
	Levels   []string
	Types    []string
	DeviceID string
	Contains string
}

func (q Query) match(e *Event) bool {
	if q.DeviceID != "" && e.DeviceID != q.DeviceID {
		return false
	}
	if len(q.Levels) > 0 && !slices.Contains(q.Levels, e.Level) {
		return false
	}
	if len(q.Types) > 0 && !slices.Contains(q.Types, e.Type) {
		return false
	}
	if q.Contains != "" && !strings.Contains(strings.ToLower(e.Message), strings.ToLower(q.Contains)) {
		return false
	}
	return true
}

type entry struct {
	seq int64
	off int64
	n   int64
}

// Store é um events.jsonl append only com índice seq -> offset em memória.
type Store struct {
	mu     sync.RWMutex
	f      *os.File
	idx    []entry
	size   int64
	notify chan struct{}
}

// Open abre (ou cria) o arquivo e reconstrói o índice.
func Open(path string) (*Store, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	s := &Store{f: f, notify: make(chan struct{})}
	if err := s.rebuild(); err != nil {
		f.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) rebuild() error {
	r := bufio.NewReader(s.f)
	var off int64
	for {
		line, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			break // linha final sem \n (escrita interrompida) é descartada abaixo
		}
		if err != nil {
			return err
		}
		var head struct {
			Seq int64 `json:"seq"`
		}
		if json.Unmarshal(line, &head) == nil && head.Seq > 0 {
			s.idx = append(s.idx, entry{seq: head.Seq, off: off, n: int64(len(line))})
		}
		off += int64(len(line))
	}
	s.size = off
	if err := s.f.Truncate(off); err != nil {
		return err
	}
	_, err := s.f.Seek(off, io.SeekStart)
	return err
}

// Append grava o evento como uma linha JSON.
func (s *Store) Append(e Event) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.f.Write(b); err != nil {
		return err
	}
	s.idx = append(s.idx, entry{seq: e.Seq, off: s.size, n: int64(len(b))})
	s.size += int64(len(b))
	close(s.notify)
	s.notify = make(chan struct{})
	return nil
}

func (s *Store) readEntry(en entry) (Event, error) {
	buf := make([]byte, en.n)
	var e Event
	if _, err := s.f.ReadAt(buf, en.off); err != nil {
		return e, err
	}
	err := json.Unmarshal(buf, &e)
	return e, err
}

// Read devolve até q.Limit eventos com seq > q.Since e o cursor para a próxima leitura.
// O cursor avança também sobre eventos descartados pelos filtros.
func (s *Store) Read(q Query) ([]Event, int64) {
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	s.mu.RLock()
	idx := s.idx
	s.mu.RUnlock()

	out := []Event{}
	cursor := q.Since
	i := sort.Search(len(idx), func(i int) bool { return idx[i].seq > q.Since })
	for ; i < len(idx) && len(out) < limit; i++ {
		en := idx[i]
		if q.Before > 0 && en.seq >= q.Before {
			break
		}
		cursor = en.seq
		e, err := s.readEntry(en)
		if err == nil && q.match(&e) {
			out = append(out, e)
		}
	}
	return out, cursor
}

// Tail devolve os últimos n eventos que casam com q (em ordem crescente). Since/Before valem.
func (s *Store) Tail(q Query, n int) []Event {
	s.mu.RLock()
	idx := s.idx
	s.mu.RUnlock()
	var rev []Event
	for i := len(idx) - 1; i >= 0 && len(rev) < n; i-- {
		en := idx[i]
		if en.seq <= q.Since {
			break
		}
		if q.Before > 0 && en.seq >= q.Before {
			continue
		}
		if e, err := s.readEntry(en); err == nil && q.match(&e) {
			rev = append(rev, e)
		}
	}
	out := make([]Event, len(rev))
	for i, e := range rev {
		out[len(rev)-1-i] = e
	}
	return out
}

// Count é o total de eventos gravados.
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.idx)
}

// LastSeq é o maior seq gravado (0 se vazio).
func (s *Store) LastSeq() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.idx) == 0 {
		return 0
	}
	return s.idx[len(s.idx)-1].seq
}

// Changed devolve um canal que fecha no próximo Append.
func (s *Store) Changed() <-chan struct{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.notify
}

// Close fecha o arquivo.
func (s *Store) Close() error { return s.f.Close() }
