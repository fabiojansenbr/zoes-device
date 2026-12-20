package android

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"strconv"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// serverVersion is the scrcpy server this package speaks; the server refuses to start on any other version.
const serverVersion = "5.1"

const (
	typeInjectKeycode = 0
	typeInjectText    = 1
	typeInjectTouch   = 2

	actionDown = 0
	actionUp   = 1
	actionMove = 2

	// pointerFinger is scrcpy's virtual finger; the server injects it as a touchscreen, unlike -1, the mouse.
	pointerFinger = ^uint64(1)

	deviceMetaSize = 64
	headerSize     = 12
	maxPacketSize  = 32 << 20
)

const (
	keyHome      = 3
	keyBack      = 4
	keyVolumeUp  = 24
	keyVolumeDwn = 25
	keyPower     = 26
	keyAppSwitch = 187
)

var keycodes = map[device.Button]uint32{
	device.Home:       keyHome,
	device.Back:       keyBack,
	device.AppSwitch:  keyAppSwitch,
	device.VolumeUp:   keyVolumeUp,
	device.VolumeDown: keyVolumeDwn,
	device.Lock:       keyPower,
}

// encodeTouch builds INJECT_TOUCH_EVENT. The position carries the screen size it was computed against.
func encodeTouch(t device.Touch, s device.Screen) []byte {
	var action byte
	var pressure uint16
	switch t.Phase {
	case device.Down:
		action, pressure = actionDown, 0xffff
	case device.Move:
		action, pressure = actionMove, 0xffff
	case device.Up:
		action = actionUp
	}
	b := make([]byte, 0, 32)
	b = append(b, typeInjectTouch, action)
	b = binary.BigEndian.AppendUint64(b, pointerFinger)
	b = binary.BigEndian.AppendUint32(b, uint32(pixel(t.X, s.Width)))
	b = binary.BigEndian.AppendUint32(b, uint32(pixel(t.Y, s.Height)))
	b = binary.BigEndian.AppendUint16(b, uint16(s.Width))
	b = binary.BigEndian.AppendUint16(b, uint16(s.Height))
	b = binary.BigEndian.AppendUint16(b, pressure)
	b = binary.BigEndian.AppendUint32(b, 0) // action button
	b = binary.BigEndian.AppendUint32(b, 0) // buttons
	return b
}

func pixel(frac float64, size int) int {
	return min(max(int(math.Round(frac*float64(size))), 0), size-1)
}

// encodePress builds a key down followed by a key up.
func encodePress(code uint32) []byte {
	var b []byte
	for _, action := range []byte{actionDown, actionUp} {
		b = append(b, typeInjectKeycode, action)
		b = binary.BigEndian.AppendUint32(b, code)
		b = binary.BigEndian.AppendUint32(b, 0) // repeat
		b = binary.BigEndian.AppendUint32(b, 0) // meta state
	}
	return b
}

func encodeText(text string) []byte {
	b := []byte{typeInjectText}
	b = binary.BigEndian.AppendUint32(b, uint32(len(text)))
	return append(b, text...)
}

// maxSize is the server's max_size for a stream of the given scale: the screen's long side times scale, rounded to a
// multiple of 8. 0 means no limit.
func maxSize(s device.Screen, scale float64) int {
	if scale <= 0 || scale >= 1 {
		return 0
	}
	long := float64(max(s.Width, s.Height)) * scale
	return max(int(math.Round(long/8))*8, 8)
}

type serverOptions struct {
	scid    int32
	control bool
	stream  device.StreamOptions
	maxSize int
}

// serverArgs are the arguments after the server's class name. A control server only injects input; a stream server
// only encodes video.
func serverArgs(o serverOptions) []string {
	args := []string{
		serverVersion,
		fmt.Sprintf("scid=%08x", o.scid),
		"tunnel_forward=true",
		"audio=false",
		// cleanup would delete the jar, which the next server of the session still needs.
		"cleanup=false",
	}
	if o.control {
		return append(args, "video=false", "control=true", "clipboard_autosync=false")
	}
	args = append(args, "video=true", "control=false", "video_codec=h264")
	if o.stream.Bitrate > 0 {
		args = append(args, "video_bit_rate="+strconv.Itoa(o.stream.Bitrate))
	}
	if o.stream.FPS > 0 {
		args = append(args, "max_fps="+strconv.Itoa(o.stream.FPS))
	}
	if o.maxSize > 0 {
		args = append(args, "max_size="+strconv.Itoa(o.maxSize))
	}
	if o.stream.KeyInterval > 0 {
		sec := strconv.FormatFloat(o.stream.KeyInterval.Seconds(), 'f', -1, 64)
		args = append(args, "video_codec_options=i-frame-interval:float="+sec)
	}
	return args
}

// packet is one 12-byte header of the video socket, with the payload still to be read.
type packet struct {
	session       bool
	config, key   bool
	size          int
	width, height int
}

// parseHeader decodes a session packet (a width and height) or a media packet (flags, pts and payload size).
func parseHeader(h [headerSize]byte) (packet, error) {
	head := binary.BigEndian.Uint64(h[:8])
	if head>>63 != 0 {
		return packet{
			session: true,
			width:   int(binary.BigEndian.Uint32(h[4:8])),
			height:  int(binary.BigEndian.Uint32(h[8:12])),
		}, nil
	}
	size := int(binary.BigEndian.Uint32(h[8:12]))
	if size > maxPacketSize {
		return packet{}, fmt.Errorf("scrcpy sent a %d byte packet", size)
	}
	return packet{config: head>>62&1 != 0, key: head>>61&1 != 0, size: size}, nil
}

// framer turns media packets into frames. scrcpy sends SPS and PPS as a separate config packet; a key frame needs
// them ahead of its IDR slice.
type framer struct{ config []byte }

// frame returns false for a config packet, which only updates the framer.
func (f *framer) frame(p packet, payload []byte, at time.Time) (device.Frame, bool) {
	if p.config {
		f.config = payload
		return device.Frame{}, false
	}
	if p.key && !hasSPS(payload) {
		payload = append(bytes.Clone(f.config), payload...)
	}
	return device.Frame{Data: payload, Key: p.key, At: at}, true
}

func hasSPS(annexB []byte) bool {
	for i := 0; i+3 < len(annexB); i++ {
		if annexB[i] == 0 && annexB[i+1] == 0 && annexB[i+2] == 1 {
			if annexB[i+3]&0x1f == 7 {
				return true
			}
			i += 3
		}
	}
	return false
}

// readMeta consumes what follows the dummy byte on a server's first socket: the device name and, on a video socket,
// the codec id.
func readMeta(r io.Reader, video bool) error {
	n := deviceMetaSize
	if video {
		n += 4
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return err
	}
	if video {
		if id := binary.BigEndian.Uint32(b[deviceMetaSize:]); id != codecH264 {
			return fmt.Errorf("scrcpy answered with codec %#x, want h264", id)
		}
	}
	return nil
}

const codecH264 = 0x68323634
