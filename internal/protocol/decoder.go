package protocol

import (
	"encoding/binary"
	"io"
)

func ReadFrame(r io.Reader) (msgType byte, payload []byte, err error) {
	header := make([]byte, 5)
	if _, err = io.ReadFull(r, header); err != nil {
		return 0, nil, err
	}
	msgType = header[0]
	n := binary.BigEndian.Uint32(header[1:])
	if n == 0 {
		return msgType, nil, nil
	}
	payload = make([]byte, n)
	if _, err = io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	return msgType, payload, nil
}
