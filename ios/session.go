package ios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/mingo023/zoes-device/device"
	pb "github.com/mingo023/zoes-device/internal/idbpb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type session struct {
	info   device.Info
	screen device.Screen
	// points is the screen in points, which is what idb's touches use.
	pw, ph float64
	cmd    *exec.Cmd
	sock   string
	conn   *grpc.ClientConn
	c      pb.CompanionServiceClient

	hidMu  sync.Mutex
	hid    pb.CompanionService_HidClient
	cancel context.CancelFunc
	ctx    context.Context
}

// macOS caps a Unix socket's path at 104 bytes.
const maxSocketPath = 100

func open(ctx context.Context, bin, sock string, info device.Info) (*session, error) {
	if len(sock) > maxSocketPath {
		sock = fmt.Sprintf("%s/idb-%s.sock", os.TempDir(), info.ID[:8])
	}
	os.Remove(sock)
	life, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(life, bin, "--udid", info.ID, "--grpc-domain-sock", sock, "--log-level", "info")
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("couldn't start idb_companion: %w", err)
	}
	s := &session{info: info, cmd: cmd, sock: sock, cancel: cancel, ctx: life}
	go cmd.Wait()
	if err := s.connect(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *session) connect(ctx context.Context) error {
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := os.Stat(s.sock); err == nil {
			break
		}
		if s.cmd.ProcessState != nil || time.Now().After(deadline) {
			return errors.New("idb_companion didn't start")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	conn, err := grpc.NewClient("unix://"+s.sock, grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(64<<20)))
	if err != nil {
		return err
	}
	s.conn, s.c = conn, pb.NewCompanionServiceClient(conn)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	d, err := s.c.Describe(ctx, &pb.TargetDescriptionRequest{}, grpc.WaitForReady(true))
	if err != nil {
		return fmt.Errorf("idb_companion didn't answer: %w", err)
	}
	dim := d.GetTargetDescription().GetScreenDimensions()
	s.screen = device.Screen{Width: int(dim.GetWidth()), Height: int(dim.GetHeight())}
	s.pw, s.ph = float64(dim.GetWidthPoints()), float64(dim.GetHeightPoints())
	if s.pw == 0 || s.ph == 0 {
		return errors.New("idb_companion reported no screen size")
	}
	return nil
}

func (s *session) Info() device.Info     { return s.info }
func (s *session) Screen() device.Screen { return s.screen }

func (s *session) Close() error {
	s.hidMu.Lock()
	if s.hid != nil {
		s.hid.CloseAndRecv()
	}
	s.hidMu.Unlock()
	if s.conn != nil {
		s.conn.Close()
	}
	s.cancel()
	os.Remove(s.sock)
	return nil
}

type stream struct {
	frames  chan device.Frame
	vs      pb.CompanionService_VideoStreamClient
	cancel  context.CancelFunc
	closing chan struct{}
	done    chan struct{}
	once    sync.Once
	mu      sync.Mutex
	err     error
}

func (st *stream) Frames() <-chan device.Frame { return st.frames }

// Close asks the companion to stop before cancelling: a cancelled call alone leaves its encoder running, and each one
// left behind takes frames from every other stream.
func (st *stream) Close() error {
	st.once.Do(func() {
		close(st.closing)
		go func() {
			st.vs.Send(&pb.VideoStreamRequest{Control: &pb.VideoStreamRequest_Stop_{Stop: &pb.VideoStreamRequest_Stop{}}})
			st.vs.CloseSend()
			select {
			case <-st.done:
			case <-time.After(2 * time.Second):
			}
			st.cancel()
		}()
	})
	return nil
}
func (st *stream) Err() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.err
}

func (s *session) OpenStream(ctx context.Context, opts device.StreamOptions) (device.Stream, error) {
	life, cancel := context.WithCancel(s.ctx)
	vs, err := s.c.VideoStream(life)
	if err != nil {
		cancel()
		return nil, err
	}
	start := &pb.VideoStreamRequest_Start{Fps: uint64(opts.FPS), Format: pb.VideoStreamRequest_H264,
		AvgBitrate: float64(opts.Bitrate), KeyFrameRate: opts.KeyInterval.Seconds()}
	if opts.Scale > 0 && opts.Scale < 1 {
		start.ScaleFactor = opts.Scale
	}
	if err := vs.Send(&pb.VideoStreamRequest{Control: &pb.VideoStreamRequest_Start_{Start: start}}); err != nil {
		cancel()
		return nil, err
	}
	st := &stream{frames: make(chan device.Frame, 8), vs: vs, cancel: cancel, closing: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(st.done)
		defer close(st.frames)
		for {
			r, err := vs.Recv()
			if err != nil {
				if life.Err() == nil {
					st.mu.Lock()
					st.err = err
					st.mu.Unlock()
				}
				return
			}
			data := r.GetPayload().GetData()
			if len(data) == 0 {
				continue
			}
			select {
			case st.frames <- device.Frame{Data: data, Key: hasIDR(data), At: time.Now()}:
			case <-st.closing:
			case <-life.Done():
				return
			}
		}
	}()
	return st, nil
}

func hasIDR(b []byte) bool {
	for i := 0; i+3 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 && b[i+3]&0x1f == 5 {
			return true
		}
	}
	return false
}

// sendHID keeps one HID stream open for the session, so a drag's moves go out as they come rather than each opening
// a call. A broken stream is reopened once.
func (s *session) sendHID(e *pb.HIDEvent) error {
	s.hidMu.Lock()
	defer s.hidMu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if s.hid == nil {
			h, err := s.c.Hid(s.ctx)
			if err != nil {
				return err
			}
			s.hid = h
		}
		err := s.hid.Send(e)
		if err == nil {
			return nil
		}
		s.hid = nil
		if attempt == 1 {
			return err
		}
	}
	return nil
}

func (s *session) Touch(ctx context.Context, t device.Touch) error {
	dir := pb.HIDEvent_DOWN
	if t.Phase == device.Up {
		dir = pb.HIDEvent_UP
	}
	p := &pb.Point{X: t.X * s.pw, Y: t.Y * s.ph}
	return s.sendHID(&pb.HIDEvent{Event: &pb.HIDEvent_Press{Press: &pb.HIDEvent_HIDPress{
		Action:    &pb.HIDEvent_HIDPressAction{Action: &pb.HIDEvent_HIDPressAction_Touch{Touch: &pb.HIDEvent_HIDTouch{Point: p}}},
		Direction: dir}}})
}

var buttons = map[device.Button]pb.HIDEvent_HIDButtonType{
	device.Home: pb.HIDEvent_HOME, device.Lock: pb.HIDEvent_LOCK,
	device.VolumeUp: pb.HIDEvent_VOLUME_UP, device.VolumeDown: pb.HIDEvent_VOLUME_DOWN,
}

func (s *session) Press(ctx context.Context, b device.Button) error {
	kind, ok := buttons[b]
	if !ok {
		return device.ErrUnsupported
	}
	for _, dir := range []pb.HIDEvent_HIDDirection{pb.HIDEvent_DOWN, pb.HIDEvent_UP} {
		err := s.sendHID(&pb.HIDEvent{Event: &pb.HIDEvent_Press{Press: &pb.HIDEvent_HIDPress{
			Action:    &pb.HIDEvent_HIDPressAction{Action: &pb.HIDEvent_HIDPressAction_Button{Button: &pb.HIDEvent_HIDButton{Button: kind}}},
			Direction: dir}}})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *session) key(code uint64, dir pb.HIDEvent_HIDDirection) error {
	return s.sendHID(&pb.HIDEvent{Event: &pb.HIDEvent_Press{Press: &pb.HIDEvent_HIDPress{
		Action:    &pb.HIDEvent_HIDPressAction{Action: &pb.HIDEvent_HIDPressAction_Key{Key: &pb.HIDEvent_HIDKey{Keycode: code}}},
		Direction: dir}}})
}

// Type presses the keys of a US keyboard; idb 1.7.8 has no text event.
func (s *session) Type(ctx context.Context, text string) error {
	for _, r := range text {
		k, ok := usKey(r)
		if !ok {
			return fmt.Errorf("can't type %q on a US keyboard", r)
		}
		if k.shift {
			if err := s.key(leftShift, pb.HIDEvent_DOWN); err != nil {
				return err
			}
		}
		if err := s.key(k.code, pb.HIDEvent_DOWN); err != nil {
			return err
		}
		if err := s.key(k.code, pb.HIDEvent_UP); err != nil {
			return err
		}
		if k.shift {
			if err := s.key(leftShift, pb.HIDEvent_UP); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *session) Screenshot(ctx context.Context) ([]byte, error) {
	r, err := s.c.Screenshot(ctx, &pb.ScreenshotRequest{Format: pb.ScreenshotRequest_PNG})
	if err != nil {
		return nil, err
	}
	return r.GetImageData(), nil
}

type axElement struct {
	PID     int    `json:"pid"`
	Type    string `json:"type"`
	Label   string `json:"AXLabel"`
	ID      string `json:"AXUniqueId"`
	Value   string `json:"AXValue"`
	Enabled bool   `json:"enabled"`
	Frame   struct {
		X, Y, Width, Height float64
	} `json:"frame"`
}

func (s *session) UI(ctx context.Context) ([]device.Element, error) {
	r, err := s.c.AccessibilityInfo(ctx, &pb.AccessibilityInfoRequest{Format: pb.AccessibilityInfoRequest_LEGACY})
	if err != nil {
		return nil, err
	}
	return flatten([]byte(r.GetJson()), s.pw, s.ph)
}

func parseAX(b []byte) ([]axElement, error) {
	var els []axElement
	if err := json.Unmarshal(b, &els); err != nil {
		return nil, fmt.Errorf("unreadable accessibility tree: %w", err)
	}
	return els, nil
}

func flatten(b []byte, pw, ph float64) ([]device.Element, error) {
	els, err := parseAX(b)
	if err != nil {
		return nil, err
	}
	out := make([]device.Element, 0, len(els))
	for _, e := range els {
		out = append(out, device.Element{Type: e.Type, Label: e.Label, ID: e.ID, Value: e.Value, Enabled: e.Enabled,
			Frame: device.Rect{X: e.Frame.X / pw, Y: e.Frame.Y / ph, W: e.Frame.Width / pw, H: e.Frame.Height / ph}})
	}
	return out, nil
}
