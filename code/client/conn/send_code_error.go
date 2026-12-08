package conn

import (
	"errors"
	"net/http"

	"org.mutantcat.chickreomte/code/network"
)

const maxCodeRequestFragment = 32 * 1024

// SendCodeRequestWithError sends one unfragmented code-server request and
// returns serialization, queueing, or transport write errors to the caller.
func (conn *Conn) SendCodeRequestWithError(to, linkID string, requestID uint64,
	method, uri string, body []byte, header http.Header) (uint64, error) {
	return conn.SendCodeRequestFragment(to, linkID, requestID, method, uri, body, header, 0, 1)
}

// SendCodeRequestFragment sends one body fragment. Fragments must be at most
// 32 KiB; only fragment zero should carry method, URI, and headers.
func (conn *Conn) SendCodeRequestFragment(to, linkID string, requestID uint64,
	method, uri string, body []byte, header http.Header, bodyIndex, bodyTotal uint32) (uint64, error) {
	if len(body) > maxCodeRequestFragment {
		return 0, errors.New("code request fragment exceeds 32 KiB")
	}
	if bodyTotal == 0 || bodyIndex >= bodyTotal {
		return 0, errors.New("invalid code request fragment index")
	}
	msg := &network.Msg{
		To:     to,
		XType:  network.Msg_code_request,
		LinkId: linkID,
		Payload: &network.Msg_Csreq{Csreq: &network.CodeRequest{
			RequestId: requestID,
			Method:    method,
			Uri:       uri,
			Body:      dup(body),
			Header:    makeCodeHeader(header),
			BodyIndex: bodyIndex,
			BodyTotal: bodyTotal,
		}},
	}
	return conn.sendMessage(msg)
}

// SendCodeConnectWithError sends a websocket connect request and reports
// transport failures to the caller.
func (conn *Conn) SendCodeConnectWithError(to, linkID string, requestID uint64,
	uri string, header http.Header) (uint64, error) {
	msg := &network.Msg{
		To:     to,
		XType:  network.Msg_code_connect,
		LinkId: linkID,
		Payload: &network.Msg_Csconn{Csconn: &network.CodeConnect{
			RequestId: requestID,
			Uri:       uri,
			Header:    makeCodeHeader(header),
		}},
	}
	return conn.sendMessage(msg)
}

// SendCodeResponseHeaderWithError sends a response header and reports
// transport failures to the caller.
func (conn *Conn) SendCodeResponseHeaderWithError(to, linkID string, requestID uint64,
	code uint32, header http.Header) (uint64, error) {
	msg := &network.Msg{
		To:     to,
		XType:  network.Msg_code_response_hdr,
		LinkId: linkID,
		Payload: &network.Msg_CsrepHdr{CsrepHdr: &network.CodeResponseHeader{
			RequestId: requestID,
			Code:      code,
			Header:    makeCodeHeader(header),
		}},
	}
	return conn.sendMessage(msg)
}

// SendCodeResponseBodyWithError sends a response body fragment and reports
// transport failures to the caller.
func (conn *Conn) SendCodeResponseBodyWithError(to, linkID string, requestID uint64,
	idx uint32, ok, done bool, data []byte) (uint64, error) {
	var mask uint32
	if ok {
		mask |= 1
	}
	if done {
		mask |= 2
	}
	msg := &network.Msg{
		To:     to,
		XType:  network.Msg_code_response_body,
		LinkId: linkID,
		Payload: &network.Msg_CsrepBody{CsrepBody: &network.CodeResponseBody{
			RequestId: requestID,
			Index:     idx,
			Mask:      mask,
			Body:      dup(data),
		}},
	}
	return conn.sendMessage(msg)
}

// SendCodeResponseConnectWithError sends a websocket connect response and
// reports transport failures to the caller.
func (conn *Conn) SendCodeResponseConnectWithError(to, linkID string, requestID uint64,
	ok bool, text string, header http.Header) (uint64, error) {
	msg := &network.Msg{
		To:     to,
		XType:  network.Msg_code_connect_response,
		LinkId: linkID,
		Payload: &network.Msg_CsconnRep{CsconnRep: &network.CodeConnectResponse{
			RequestId: requestID,
			Ok:        ok,
			Msg:       text,
			Header:    makeCodeHeader(header),
		}},
	}
	return conn.sendMessage(msg)
}

// SendCodeDataWithError sends websocket data and reports transport failures to
// the caller.
func (conn *Conn) SendCodeDataWithError(to, linkID string, requestID uint64,
	ok bool, dataType int, body []byte) (uint64, error) {
	msg := &network.Msg{
		To:     to,
		XType:  network.Msg_code_data,
		LinkId: linkID,
		Payload: &network.Msg_Csdata{Csdata: &network.CodeData{
			RequestId: requestID,
			Ok:        ok,
			Type:      uint32(dataType),
			Data:      dup(body),
		}},
	}
	return conn.sendMessage(msg)
}
