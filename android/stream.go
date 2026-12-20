package android

import (
	"bufio"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/mingo023/zoes-device/device"
)

type stream struct {
	sess     *session
	srv      *server
	frames   chan device.Frame
	done     chan struct{}
	finished chan struct{}
	once     sync.Once

	mu  sync.Mutex
	err error
}

func (st *stream) Frames() <-chan device.Frame { return st.frames }

func (st *stream) Err() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.err
}

// Close stops the server and waits for the reader to finish, so nothing of the stream outlives it.
func (st *stream) Close() error {
	st.once.Do(func() {
		close(st.done)
		st.srv.stop()
		<-st.finished
		st.sess.mu.Lock()
		delete(st.sess.streams, st)
		st.sess.mu.Unlock()
	})
	return nil
}

func (st *stream) run() {
	defer close(st.finished)
	defer close(st.frames)
	err := st.read()
	select {
	case <-st.done:
		return
	default:
	}
	if errors.Is(err, io.EOF) {
		err = errors.New("the scrcpy server stopped: " + st.srv.output.String())
	}
	st.mu.Lock()
	st.err = err
	st.mu.Unlock()
	go st.Close() // frees the server and its forward; the caller may never call Close on a failed stream
}

func (st *stream) read() error {
	r := bufio.NewReaderSize(st.srv.conn, 256<<10)
	var f framer
	for {
		var h [headerSize]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return err
		}
		p, err := parseHeader(h)
		if err != nil {
			return err
		}
		if p.session {
			st.sess.follow(p.width, p.height)
			continue
		}
		payload := make([]byte, p.size)
		if _, err := io.ReadFull(r, payload); err != nil {
			return err
		}
		frame, ok := f.frame(p, payload, time.Now())
		if !ok {
			continue
		}
		select {
		case st.frames <- frame:
		case <-st.done:
			return nil
		}
	}
}
