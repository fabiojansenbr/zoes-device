package h264

import (
	"bytes"
	"testing"
)

var (
	sps   = []byte{0x67, 0x64, 0x00, 0x28, 0xac, 0xd9}
	pps   = []byte{0x68, 0xeb, 0xe3, 0xcb}
	idr   = []byte{0x65, 0x88, 0x84, 0x00, 0x10}
	slice = []byte{0x41, 0x9a, 0x02}
)

func annexB(nals ...[]byte) []byte {
	var b []byte
	for i, n := range nals {
		if i == 0 {
			b = append(b, 0, 0, 0, 1)
		} else {
			b = append(b, 0, 0, 1)
		}
		b = append(b, n...)
	}
	return b
}

func TestSplitFindsUnitsBehindThreeAndFourByteStartCodes(t *testing.T) {
	got := Split(annexB(sps, pps, idr))
	if len(got) != 3 || !bytes.Equal(got[0], sps) || !bytes.Equal(got[1], pps) || !bytes.Equal(got[2], idr) {
		t.Fatalf("got %x", got)
	}
}

func TestAKeyFrameGivesItsParametersAndKeepsOnlyThePictureAsAVCC(t *testing.T) {
	u := Convert(annexB(sps, pps, idr))
	if !u.Key || u.Params == nil || !bytes.Equal(u.Params.SPS, sps) || !bytes.Equal(u.Params.PPS, pps) {
		t.Fatalf("got %+v", u)
	}
	want := append([]byte{0, 0, 0, byte(len(idr))}, idr...)
	if !bytes.Equal(u.AVCC, want) {
		t.Fatalf("avcc %x, want %x", u.AVCC, want)
	}
}

func TestADeltaFrameIsNotKeyAndHasNoParameters(t *testing.T) {
	u := Convert(annexB(slice))
	if u.Key || u.Params != nil || len(u.AVCC) != 4+len(slice) {
		t.Fatalf("got %+v", u)
	}
}

func TestTheRecordAndCodecComeFromTheSPS(t *testing.T) {
	p := Params{SPS: sps, PPS: pps}
	if p.Codec() != "avc1.640028" {
		t.Fatalf("codec %s", p.Codec())
	}
	r := p.Record()
	if r[0] != 1 || r[1] != 0x64 || r[4] != 0xff || r[5] != 0xe1 || !bytes.Contains(r, sps) || !bytes.HasSuffix(r, pps) {
		t.Fatalf("record %x", r)
	}
}
