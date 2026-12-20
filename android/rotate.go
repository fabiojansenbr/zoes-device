package android

import (
	"context"
	"time"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Rotator = (*session)(nil)

// rotations are Android's user_rotation values: the number of quarter turns the device is turned counter-clockwise.
var rotations = map[device.Orientation]string{
	device.Portrait:           "0",
	device.LandscapeLeft:      "1",
	device.PortraitUpsideDown: "2",
	device.LandscapeRight:     "3",
}

const rotateSettle = 2 * time.Second

func (s *session) Rotate(ctx context.Context, o device.Orientation) error {
	rotation, ok := rotations[o]
	if !ok {
		return device.ErrUnsupported
	}
	if _, err := adbShell(ctx, s.info.ID, "settings put system accelerometer_rotation 0; settings put system user_rotation "+rotation); err != nil {
		return err
	}
	// The display turns a moment later, and an app that holds its orientation never does; so look for a while, then
	// leave Screen as it is.
	landscape := o == device.LandscapeLeft || o == device.LandscapeRight
	deadline := time.Now().Add(rotateSettle)
	for time.Now().Before(deadline) {
		if err := s.refreshScreen(ctx); err != nil {
			return err
		}
		if sc := s.Screen(); (sc.Width > sc.Height) == landscape {
			return nil
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
