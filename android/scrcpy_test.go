package android

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

func TestATouchDownEncodesAsScrcpyExpects(t *testing.T) {
	got := encodeTouch(device.Touch{Phase: device.Down, X: .5, Y: .25}, device.Screen{Width: 1080, Height: 2400})
	want := []byte{
		2,                                      // INJECT_TOUCH_EVENT
		0,                                      // ACTION_DOWN
		255, 255, 255, 255, 255, 255, 255, 254, // pointer id -2, the virtual finger
		0, 0, 2, 28, // x = 540
		0, 0, 2, 88, // y = 600
		4, 56, 9, 96, // screen 1080x2400
		255, 255, // pressure 1.0
		0, 0, 0, 0, // action button
		0, 0, 0, 0, // buttons
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

func TestATouchUpHasNoPressureAndMoveHasActionTwo(t *testing.T) {
	s := device.Screen{Width: 100, Height: 200}
	up := encodeTouch(device.Touch{Phase: device.Up, X: 1, Y: 1}, s)
	if up[1] != 1 || up[22] != 0 || up[23] != 0 {
		t.Errorf("up = %v", up)
	}
	if move := encodeTouch(device.Touch{Phase: device.Move}, s); move[1] != 2 {
		t.Errorf("move action = %d", move[1])
	}
}

func TestATouchOutsideTheScreenStaysOnIt(t *testing.T) {
	b := encodeTouch(device.Touch{Phase: device.Move, X: 1.5, Y: -.5}, device.Screen{Width: 100, Height: 200})
	if x, y := binary.BigEndian.Uint32(b[10:]), binary.BigEndian.Uint32(b[14:]); x != 99 || y != 0 {
		t.Fatalf("x, y = %d, %d", x, y)
	}
}

func TestAPressIsAKeyDownThenUp(t *testing.T) {
	got := encodePress(keycodes[device.Home])
	want := []byte{
		0, 0, 0, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 1, 0, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0, 0,
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

func TestEveryButtonHasAKeycode(t *testing.T) {
	for _, b := range []device.Button{device.Home, device.Lock, device.VolumeUp, device.VolumeDown, device.Back, device.AppSwitch} {
		if _, ok := keycodes[b]; !ok {
			t.Errorf("%s has no keycode", b)
		}
	}
}

func TestTextIsALengthPrefixedUTF8String(t *testing.T) {
	got := encodeText("hé")
	want := []byte{1, 0, 0, 0, 3, 'h', 0xc3, 0xa9}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestMaxSizeRoundsTheScaledLongSideToEight(t *testing.T) {
	screen := device.Screen{Width: 1080, Height: 2424}
	for _, c := range []struct {
		scale float64
		want  int
	}{{1, 0}, {1.5, 0}, {0, 0}, {.5, 1216}, {.33, 800}, {.001, 8}} {
		if got := maxSize(screen, c.scale); got != c.want {
			t.Errorf("scale %v: got %d, want %d", c.scale, got, c.want)
		}
	}
	if got := maxSize(device.Screen{Width: 2424, Height: 1080}, .5); got != 1216 {
		t.Errorf("landscape: got %d", got)
	}
}

func TestStreamServerArgsAskForH264AtTheRequestedRate(t *testing.T) {
	args := serverArgs(serverOptions{
		scid:    0xabc,
		maxSize: 800,
		stream:  device.StreamOptions{Bitrate: 700_000, FPS: 60, KeyInterval: 1500 * time.Millisecond},
	})
	for _, want := range []string{
		"5.1", "scid=00000abc", "tunnel_forward=true", "audio=false", "cleanup=false", "video=true", "control=false",
		"video_codec=h264", "video_bit_rate=700000", "max_fps=60", "max_size=800", "video_codec_options=i-frame-interval:float=1.5",
	} {
		if !slices.Contains(args, want) {
			t.Errorf("missing %q in %v", want, args)
		}
	}
}

func TestAControlServerHasNoVideo(t *testing.T) {
	args := serverArgs(serverOptions{scid: 1, control: true})
	for _, want := range []string{"video=false", "control=true"} {
		if !slices.Contains(args, want) {
			t.Errorf("missing %q in %v", want, args)
		}
	}
	for _, a := range args {
		if a == "video_codec=h264" {
			t.Errorf("control server asks for video: %v", args)
		}
	}
}

func header(flags uint64, pts uint64, size uint32) [headerSize]byte {
	var h [headerSize]byte
	binary.BigEndian.PutUint64(h[:8], flags|pts)
	binary.BigEndian.PutUint32(h[8:], size)
	return h
}

func TestAHeaderTellsConfigKeyAndSize(t *testing.T) {
	for _, c := range []struct {
		name string
		h    [headerSize]byte
		want packet
	}{
		{"config", header(1<<62, 0, 30), packet{config: true, size: 30}},
		{"key", header(1<<61, 123456, 5000), packet{key: true, size: 5000}},
		{"delta", header(0, 1<<60, 70), packet{size: 70}},
	} {
		got, err := parseHeader(c.h)
		if err != nil || got != c.want {
			t.Errorf("%s: got %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}
}

func TestASessionHeaderCarriesTheVideoSize(t *testing.T) {
	var h [headerSize]byte
	binary.BigEndian.PutUint32(h[0:], 1<<31)
	binary.BigEndian.PutUint32(h[4:], 540)
	binary.BigEndian.PutUint32(h[8:], 1212)
	got, err := parseHeader(h)
	if err != nil || got != (packet{session: true, width: 540, height: 1212}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestAnAbsurdPacketSizeIsAnError(t *testing.T) {
	if _, err := parseHeader(header(0, 0, 1<<31)); err == nil {
		t.Fatal("no error")
	}
}

var (
	sps = []byte{0, 0, 0, 1, 0x67, 1, 2}
	pps = []byte{0, 0, 0, 1, 0x68, 3}
	idr = []byte{0, 0, 0, 1, 0x65, 9, 9, 9}
)

func TestAKeyFrameGetsTheConfigAheadOfItsSlice(t *testing.T) {
	var f framer
	config := slices.Concat(sps, pps)
	if _, ok := f.frame(packet{config: true}, config, time.Time{}); ok {
		t.Fatal("a config packet is not a frame")
	}
	at := time.Unix(5, 0)
	frame, ok := f.frame(packet{key: true}, bytes.Clone(idr), at)
	if !ok || !frame.Key || frame.At != at || !bytes.Equal(frame.Data, slices.Concat(sps, pps, idr)) {
		t.Fatalf("got %+v", frame)
	}
	delta := []byte{0, 0, 0, 1, 0x41, 7}
	if frame, _ := f.frame(packet{}, delta, at); frame.Key || !bytes.Equal(frame.Data, delta) {
		t.Fatalf("a delta frame changed: %+v", frame)
	}
}

func TestAKeyFrameThatCarriesItsConfigIsLeftAlone(t *testing.T) {
	var f framer
	f.frame(packet{config: true}, slices.Concat(sps, pps), time.Time{})
	full := slices.Concat(sps, pps, idr)
	if frame, _ := f.frame(packet{key: true}, full, time.Time{}); !bytes.Equal(frame.Data, full) {
		t.Fatalf("got %v", frame.Data)
	}
}

func TestANewConfigReplacesTheOldOne(t *testing.T) {
	var f framer
	f.frame(packet{config: true}, slices.Concat(sps, pps), time.Time{})
	newSPS := []byte{0, 0, 1, 0x67, 0xaa}
	f.frame(packet{config: true}, newSPS, time.Time{})
	if frame, _ := f.frame(packet{key: true}, idr, time.Time{}); !bytes.HasPrefix(frame.Data, newSPS) {
		t.Fatalf("got %v", frame.Data)
	}
}

func TestTheMetaReadingChecksTheCodec(t *testing.T) {
	meta := make([]byte, deviceMetaSize)
	good := binary.BigEndian.AppendUint32(slices.Clone(meta), codecH264)
	if err := readMeta(bytes.NewReader(good), true); err != nil {
		t.Fatal(err)
	}
	bad := binary.BigEndian.AppendUint32(slices.Clone(meta), 0x68323635)
	if err := readMeta(bytes.NewReader(bad), true); err == nil {
		t.Fatal("h265 accepted")
	}
	if err := readMeta(bytes.NewReader(meta), false); err != nil {
		t.Fatal(err)
	}
}
