package protocol

import "encoding/json"

const (
	MsgRegister      byte = 0x01
	MsgRegisterAck   byte = 0x02
	MsgNewConn       byte = 0x03
	MsgNewConnReady  byte = 0x04
	MsgPing          byte = 0x05
	MsgPong          byte = 0x06
	MsgError         byte = 0xff
)

type TunnelSpec struct {
	Name       string `json:"name"`
	RemotePort int    `json:"remote_port"`
	LocalPort  int    `json:"local_port"`
	LocalHost  string `json:"local_host"`
}

type RegisterPayload struct {
	Token    string       `json:"token"`
	ClientID string       `json:"client_id"`
	Tunnels  []TunnelSpec `json:"tunnels"`
}

type RegisterAckPayload struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

type NewConnPayload struct {
	ConnID     string `json:"conn_id"`
	TunnelName string `json:"tunnel_name"`
}

type NewConnReadyPayload struct {
	ConnID string `json:"conn_id"`
}

type ErrorPayload struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func MarshalPayload(v any) ([]byte, error) {
	return json.Marshal(v)
}

func UnmarshalRegister(b []byte) (*RegisterPayload, error) {
	var p RegisterPayload
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func UnmarshalRegisterAck(b []byte) (*RegisterAckPayload, error) {
	var p RegisterAckPayload
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func UnmarshalNewConn(b []byte) (*NewConnPayload, error) {
	var p NewConnPayload
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func UnmarshalNewConnReady(b []byte) (*NewConnReadyPayload, error) {
	var p NewConnReadyPayload
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func UnmarshalError(b []byte) (*ErrorPayload, error) {
	var p ErrorPayload
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return &p, nil
}
