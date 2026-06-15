package main

// H264Depacketizer extracts NAL units from RTP H264 payloads, maintaining
// per-instance state for FU-A fragment reassembly.
type H264Depacketizer struct {
	fuaBuf      []byte
	fuaStarted  bool
	expectedSeq uint16
}

// NewH264Depacketizer returns a depacketizer with its own reassembly buffer.
func NewH264Depacketizer() H264Depacketizer {
	return H264Depacketizer{}
}

// depacketize extracts NAL units from an RTP H264 payload, handling single-NAL,
// STAP-A, and FU-A packet types.
func (id *H264Depacketizer) depacketize(sequenceNumber uint16, payload []byte) [][]byte {
	if len(payload) < 1 {
		return nil
	}

	naluType := payload[0] & 0x1f
	switch {
	case naluType >= 1 && naluType <= 23:
		return [][]byte{payload}
	case naluType == 24:
		return id.depacketizeSTAPA(payload)
	case naluType == 28:
		return id.depacketizeFUA(sequenceNumber, payload)
	default:
		return nil
	}
}

// depacketizeSTAPA splits an aggregation packet into its constituent NAL units.
func (id *H264Depacketizer) depacketizeSTAPA(payload []byte) [][]byte {
	var nalus [][]byte
	offset := 1 // skip STAP-A header byte
	for offset+2 <= len(payload) {
		size := int(payload[offset])<<8 | int(payload[offset+1])
		offset += 2
		if size == 0 || offset+size > len(payload) {
			break
		}
		nalus = append(nalus, payload[offset:offset+size])
		offset += size
	}
	return nalus
}

// depacketizeFUA reassembles a fragmented NAL unit across FU-A packets.
func (id *H264Depacketizer) depacketizeFUA(sequenceNumber uint16, payload []byte) [][]byte {
	if len(payload) < 2 {
		return nil
	}

	fnri := payload[0] & 0xe0 // F + NRI bits from the FU indicator
	fuHeader := payload[1]
	start := fuHeader&0x80 != 0
	end := fuHeader&0x40 != 0
	naluType := fuHeader & 0x1f

	if start {
		// Reconstruct the NAL header: F+NRI from the FU indicator, type from
		// the FU header.
		id.fuaBuf = []byte{fnri | naluType}
		id.fuaStarted = true
		id.expectedSeq = sequenceNumber + 1
		id.fuaBuf = append(id.fuaBuf, payload[2:]...)
		if end {
			nalu := id.fuaBuf
			id.fuaBuf = nil
			id.fuaStarted = false
			return [][]byte{nalu}
		}
		return nil
	}

	// Drop orphan middle/end fragments.
	if !id.fuaStarted {
		return nil
	}
	// A sequence discontinuity means a missing/reordered fragment: drop the NAL.
	if sequenceNumber != id.expectedSeq {
		id.fuaBuf = nil
		id.fuaStarted = false
		return nil
	}

	id.expectedSeq = sequenceNumber + 1
	id.fuaBuf = append(id.fuaBuf, payload[2:]...)
	if end {
		nalu := id.fuaBuf
		id.fuaBuf = nil
		id.fuaStarted = false
		return [][]byte{nalu}
	}
	return nil
}
