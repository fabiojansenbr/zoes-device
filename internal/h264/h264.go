// Package h264 turns Annex-B access units into what WebCodecs takes: length-prefixed NAL units and an avcC record.
package h264

import (
	"encoding/binary"
	"fmt"
)

const (
	typeIDR = 5
	typeSPS = 7
	typePPS = 8
)

// Split returns the NAL units of an Annex-B buffer, without their start codes.
func Split(b []byte) [][]byte {
	var nals [][]byte
	start := -1
	for i := 0; i+2 < len(b); {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			if start >= 0 {
				nals = append(nals, trimZeros(b[start:i]))
			}
			i += 3
			start = i
			continue
		}
		i++
	}
	if start >= 0 && start < len(b) {
		nals = append(nals, b[start:])
	}
	return nals
}

// trimZeros drops the zero byte that a four-byte start code leaves at the end of the NAL before it.
func trimZeros(nal []byte) []byte {
	for len(nal) > 0 && nal[len(nal)-1] == 0 {
		nal = nal[:len(nal)-1]
	}
	return nal
}

func nalType(nal []byte) byte { return nal[0] & 0x1f }

// Unit is an access unit split for a decoder: Params is set when it carries an SPS and PPS.
type Unit struct {
	AVCC   []byte
	Key    bool
	Params *Params
}

type Params struct {
	SPS, PPS []byte
}

// Convert splits an Annex-B access unit. The SPS and PPS leave the picture data: a decoder takes them as its
// configuration instead.
func Convert(annexB []byte) Unit {
	var u Unit
	var sps, pps []byte
	size := 0
	nals := Split(annexB)
	for _, n := range nals {
		if len(n) == 0 {
			continue
		}
		switch nalType(n) {
		case typeSPS:
			sps = n
			continue
		case typePPS:
			pps = n
			continue
		case typeIDR:
			u.Key = true
		}
		size += 4 + len(n)
	}
	u.AVCC = make([]byte, 0, size)
	for _, n := range nals {
		if len(n) == 0 || nalType(n) == typeSPS || nalType(n) == typePPS {
			continue
		}
		u.AVCC = binary.BigEndian.AppendUint32(u.AVCC, uint32(len(n)))
		u.AVCC = append(u.AVCC, n...)
	}
	if sps != nil && pps != nil {
		u.Params = &Params{SPS: sps, PPS: pps}
	}
	return u
}

// Record is the avcC decoder configuration record for p, with 4-byte NAL lengths.
func (p Params) Record() []byte {
	b := []byte{1, p.SPS[1], p.SPS[2], p.SPS[3], 0xff, 0xe1}
	b = binary.BigEndian.AppendUint16(b, uint16(len(p.SPS)))
	b = append(b, p.SPS...)
	b = append(b, 1)
	b = binary.BigEndian.AppendUint16(b, uint16(len(p.PPS)))
	return append(b, p.PPS...)
}

// Codec is the RFC 6381 name WebCodecs wants, e.g. "avc1.640028".
func (p Params) Codec() string {
	return fmt.Sprintf("avc1.%02x%02x%02x", p.SPS[1], p.SPS[2], p.SPS[3])
}

func (p Params) Equal(o *Params) bool {
	return o != nil && string(p.SPS) == string(o.SPS) && string(p.PPS) == string(o.PPS)
}
