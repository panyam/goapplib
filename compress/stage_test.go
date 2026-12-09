package compress

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

func decode(t *testing.T, name string, b []byte) []byte {
	t.Helper()
	var r io.Reader
	var err error
	switch name {
	case "br":
		r = brotli.NewReader(bytes.NewReader(b))
	case "gzip":
		r, err = gzip.NewReader(bytes.NewReader(b))
	case "zstd":
		var d *zstd.Decoder
		d, err = zstd.NewReader(bytes.NewReader(b))
		if d != nil {
			defer d.Close()
		}
		r = d
	}
	if err != nil {
		t.Fatalf("opening the %s copy: %v", name, err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("reading the %s copy: %v", name, err)
	}
	return out
}

func payload(i int) []byte {
	return bytes.Repeat([]byte(fmt.Sprintf("part %d of the board, ", i)), 2000)
}

// waitIdle polls until s has no workers, and fails if that takes past a few seconds.
func waitIdle(t *testing.T, s *Stage) Stats {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		st := s.Stats()
		if st.Alive == 0 || time.Now().After(deadline) {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestAStageReusesItsEncoderAndDropsItWhenIdle(t *testing.T) {
	s := NewStage(StageOptions{Workers: 1, Idle: 100 * time.Millisecond, Encoders: []Encoder{Brotli(5, 0)}})
	for i := range 10 {
		out, err := s.Compress(context.Background(), "br", payload(i))
		if err != nil {
			t.Fatalf("job %d: %v", i, err)
		}
		if got := decode(t, "br", out); !bytes.Equal(got, payload(i)) {
			t.Fatalf("job %d decoded to %d bytes, want its %d", i, len(got), len(payload(i)))
		}
	}
	if st := s.Stats(); st.Made != 1 || st.Held != 1 || st.Alive != 1 {
		t.Errorf("after 10 jobs in a row the stage made %d encoders and holds %d in %d workers, want 1, 1 and 1", st.Made, st.Held, st.Alive)
	}
	if st := waitIdle(t, s); st.Alive != 0 || st.Held != 0 {
		t.Errorf("idle, the stage still runs %d workers holding %d encoders, want none", st.Alive, st.Held)
	}
	if _, err := s.Compress(context.Background(), "br", payload(0)); err != nil {
		t.Fatal(err)
	}
	if st := s.Stats(); st.Made != 2 || st.Held != 1 {
		t.Errorf("a job after the idle spell left %d made and %d held, want 2 and 1", st.Made, st.Held)
	}
}

// slowGzip writes through gzip after a pause, so jobs pile up behind the workers, and counts the
// writes in flight.
func slowGzip(inFlight, most *atomic.Int32) Encoder {
	g := Gzip(gzip.BestSpeed)
	return Encoder{Name: "gzip", NewWriter: func(dst io.Writer) (Writer, error) {
		w, err := g.NewWriter(dst)
		return &slowWriter{Writer: w, inFlight: inFlight, most: most}, err
	}}
}

type slowWriter struct {
	Writer
	inFlight, most *atomic.Int32
}

func (w *slowWriter) Write(b []byte) (int, error) {
	n := w.inFlight.Add(1)
	defer w.inFlight.Add(-1)
	for {
		m := w.most.Load()
		if n <= m || w.most.CompareAndSwap(m, n) {
			break
		}
	}
	time.Sleep(2 * time.Millisecond)
	return w.Writer.Write(b)
}

func TestAStageHoldsNoMoreEncodersThanWorkers(t *testing.T) {
	var inFlight, most atomic.Int32
	s := NewStage(StageOptions{Workers: 3, Idle: time.Second, Encoders: []Encoder{slowGzip(&inFlight, &most)}})
	stop := make(chan struct{})
	var mostHeld atomic.Int32
	var sampler sync.WaitGroup
	sampler.Go(func() {
		for {
			if h := int32(s.Stats().Held); h > mostHeld.Load() {
				mostHeld.Store(h)
			}
			select {
			case <-stop:
				return
			default:
			}
		}
	})
	var jobs sync.WaitGroup
	for i := range 48 {
		jobs.Go(func() {
			out, err := s.Compress(context.Background(), "gzip", payload(i))
			if err != nil {
				t.Errorf("job %d: %v", i, err)
				return
			}
			if !bytes.Equal(decode(t, "gzip", out), payload(i)) {
				t.Errorf("job %d didn't decode to its input", i)
			}
		})
	}
	jobs.Wait()
	close(stop)
	sampler.Wait()
	st := s.Stats()
	if st.Made > 3 || mostHeld.Load() > 3 || most.Load() > 3 {
		t.Errorf("48 jobs on 3 workers made %d encoders, held at most %d and wrote %d at once, want each 3 or fewer", st.Made, mostHeld.Load(), most.Load())
	}
	if most.Load() < 2 {
		t.Errorf("the jobs never ran side by side (at most %d at once), so the test shows no bound", most.Load())
	}
}

func TestAStageSwapsEncodersWithinItsBound(t *testing.T) {
	s := NewStage(StageOptions{Workers: 1, Idle: time.Second, Encoders: []Encoder{Brotli(5, 18), Zstd(3), Gzip(gzip.BestSpeed)}})
	names := []string{"br", "br", "zstd", "gzip", "gzip", "br"}
	for i, name := range names {
		out, err := s.Compress(context.Background(), name, payload(i))
		if err != nil {
			t.Fatalf("job %d (%s): %v", i, name, err)
		}
		if !bytes.Equal(decode(t, name, out), payload(i)) {
			t.Errorf("job %d (%s) didn't decode to its input", i, name)
		}
		if st := s.Stats(); st.Held != 1 {
			t.Errorf("after job %d the stage holds %d encoders, want 1", i, st.Held)
		}
	}
	if st := s.Stats(); st.Made != 4 {
		t.Errorf("%v made %d encoders, want 4, one per change of encoding", names, st.Made)
	}
}

func TestCompressToWritesTheWholeStreamToDst(t *testing.T) {
	s := NewStage(StageOptions{Encoders: []Encoder{Zstd(3)}})
	var b bytes.Buffer
	if err := s.CompressTo(context.Background(), "zstd", payload(1), &b); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decode(t, "zstd", b.Bytes()), payload(1)) {
		t.Error("the stream written to dst didn't decode to its input")
	}
	if err := s.CompressTo(context.Background(), "br", payload(1), &b); !errors.Is(err, ErrUnknownEncoding) {
		t.Errorf("a job naming br on a zstd stage answered %v, want ErrUnknownEncoding", err)
	}
}

// blockingGzip holds each Write until release is closed.
func blockingGzip(started chan<- struct{}, release <-chan struct{}) Encoder {
	g := Gzip(gzip.BestSpeed)
	return Encoder{Name: "gzip", NewWriter: func(dst io.Writer) (Writer, error) {
		w, err := g.NewWriter(dst)
		return &blockingWriter{Writer: w, started: started, release: release}, err
	}}
}

type blockingWriter struct {
	Writer
	started chan<- struct{}
	release <-chan struct{}
}

func (w *blockingWriter) Write(b []byte) (int, error) {
	w.started <- struct{}{}
	<-w.release
	return w.Writer.Write(b)
}

func TestACallerWaitingForAWorkerGivesUpWithItsContext(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	s := NewStage(StageOptions{Workers: 1, Encoders: []Encoder{blockingGzip(started, release)}})
	first := make(chan error, 1)
	go func() {
		_, err := s.Compress(context.Background(), "gzip", payload(0))
		first <- err
	}()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := s.Compress(ctx, "gzip", payload(1)); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("waiting behind a busy worker answered %v, want the context's deadline", err)
	}
	close(release)
	if err := <-first; err != nil {
		t.Errorf("the busy job: %v", err)
	}
}

func TestNewStagePanicsWithoutEncodersOrWithTwoOfOneName(t *testing.T) {
	for name, opts := range map[string]StageOptions{
		"none":      {},
		"two of br": {Encoders: []Encoder{Brotli(5, 0), Brotli(9, 0)}},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("NewStage with %s didn't panic", name)
				}
			}()
			NewStage(opts)
		}()
	}
}
