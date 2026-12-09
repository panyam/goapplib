package compress

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

// ErrUnknownEncoding answers a job whose encoding the Stage wasn't given.
var ErrUnknownEncoding = errors.New("compress: the stage has no encoder by that name")

// StageOptions configures a Stage.
type StageOptions struct {
	// Workers caps how many jobs run at once, and so how many encoders the Stage holds. Below 1
	// means 1.
	Workers int
	// Idle is how long a worker waits for its next job before it drops its encoder and stops. 0
	// means a second. A caller that sends a copy and then prepares the next one empties the queue
	// between jobs, so a worker that stopped the moment the queue emptied would never reuse its
	// encoder.
	Idle time.Duration
	// Encoders lists the encodings a job may name. NewStage panics when it is empty or two share a
	// Name.
	Encoders []Encoder
}

// A Stage compresses jobs with at most Workers workers. Each worker holds one encoder and reuses it
// through Reset while its jobs keep naming the same encoding. A job naming another encoding makes
// the worker drop its encoder and set up that one, so the Stage never holds more than Workers
// encoders. Workers start as jobs arrive and stop after Idle with no job, so an idle Stage holds no
// goroutines and no encoders and needs no Close. It is safe for concurrent use.
type Stage struct {
	workers  int
	idle     time.Duration
	encoders []Encoder
	byName   map[string]*Encoder
	jobs     chan job

	mu    sync.Mutex
	alive int
	held  int
	made  int64
	// exited is closed and replaced each time a worker stops, to wake a caller waiting on a send.
	exited chan struct{}
}

// Stats reports what a Stage holds now, so a host can say what it costs in memory.
type Stats struct {
	// Workers is the most workers, and so encoders, the Stage may hold.
	Workers int
	// Alive is how many workers run now.
	Alive int
	// Held is how many encoders the workers hold now. It is at most Alive.
	Held int
	// Made counts the encoders the Stage has set up since NewStage. Made well above Workers means
	// the workers seldom reuse theirs: Idle is short for the callers' pace, or jobs alternate
	// encodings.
	Made int64
}

type job struct {
	enc  *Encoder
	data []byte
	dst  io.Writer
	done chan error
}

// NewStage returns a Stage with no workers running yet.
func NewStage(opts StageOptions) *Stage {
	if len(opts.Encoders) == 0 {
		panic("compress: NewStage needs at least one Encoder")
	}
	s := &Stage{
		workers:  max(1, opts.Workers),
		idle:     opts.Idle,
		encoders: append([]Encoder(nil), opts.Encoders...),
		byName:   map[string]*Encoder{},
		jobs:     make(chan job),
		exited:   make(chan struct{}),
	}
	if s.idle <= 0 {
		s.idle = time.Second
	}
	for i := range s.encoders {
		e := &s.encoders[i]
		if _, dup := s.byName[e.Name]; dup {
			panic("compress: NewStage got two Encoders named " + e.Name)
		}
		s.byName[e.Name] = e
	}
	return s
}

// Encoders returns a copy of the encodings the Stage was given, in their order.
func (s *Stage) Encoders() []Encoder {
	return append([]Encoder(nil), s.encoders...)
}

// Stats reports the Stage's workers and encoders now.
func (s *Stage) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Stats{Workers: s.workers, Alive: s.alive, Held: s.held, Made: s.made}
}

// Compress returns data compressed with the encoding called name. It waits for a free worker, or
// answers ctx's error if ctx ends first. Once a worker takes the job, Compress waits for it.
func (s *Stage) Compress(ctx context.Context, name string, data []byte) ([]byte, error) {
	var b bytes.Buffer
	if err := s.CompressTo(ctx, name, data, &b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// CompressTo writes data compressed with the encoding called name to dst, a whole stream from start
// to Close. It answers ErrUnknownEncoding for a name the Stage wasn't given, and ctx's error if ctx
// ends before a worker is free. Once a worker takes the job, CompressTo waits for it, since the
// worker writes to dst. A failed job may have written part of a stream to dst.
func (s *Stage) CompressTo(ctx context.Context, name string, data []byte, dst io.Writer) error {
	enc, ok := s.byName[name]
	if !ok {
		return ErrUnknownEncoding
	}
	j := job{enc: enc, data: data, dst: dst, done: make(chan error, 1)}
	if err := s.submit(ctx, j); err != nil {
		return err
	}
	return <-j.done
}

// submit hands j to a waiting worker, or starts one when fewer than s.workers run, or waits for a
// worker to take it. A worker that stops wakes the waiters, so one may start in its place.
func (s *Stage) submit(ctx context.Context, j job) error {
	for {
		select {
		case s.jobs <- j:
			return nil
		default:
		}
		s.mu.Lock()
		if s.alive < s.workers {
			s.alive++
			s.mu.Unlock()
			go s.work(j)
			return nil
		}
		exited := s.exited
		s.mu.Unlock()
		select {
		case s.jobs <- j:
			return nil
		case <-exited:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// work runs j, then each job it takes after, until none comes for s.idle. It stops in the lock, after
// a last look for a job, so a caller that saw it alive either hands it the job or is woken to start
// another worker.
func (s *Stage) work(j job) {
	var w Writer
	var name string
	for {
		w, name = s.run(w, name, j)
		t := time.NewTimer(s.idle)
		select {
		case j = <-s.jobs:
			t.Stop()
			continue
		case <-t.C:
		}
		s.mu.Lock()
		select {
		case j = <-s.jobs:
			s.mu.Unlock()
			continue
		default:
		}
		s.alive--
		if w != nil {
			s.held--
		}
		close(s.exited)
		s.exited = make(chan struct{})
		s.mu.Unlock()
		return
	}
}

// run compresses j with w when w is for j's encoding, and with a new encoder otherwise. It returns
// the encoder it now holds, nil when setting one up failed.
func (s *Stage) run(w Writer, name string, j job) (Writer, string) {
	if w != nil && name == j.enc.Name {
		w.Reset(j.dst)
	} else {
		if w != nil {
			s.mu.Lock()
			s.held--
			s.mu.Unlock()
		}
		var err error
		w, err = j.enc.NewWriter(j.dst)
		if err != nil {
			j.done <- err
			return nil, ""
		}
		name = j.enc.Name
		s.mu.Lock()
		s.held++
		s.made++
		s.mu.Unlock()
	}
	_, err := w.Write(j.data)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	j.done <- err
	return w, name
}
