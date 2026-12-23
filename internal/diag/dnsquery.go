package diag

import (
	"context"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/probe"
)

// resendAfter repeats the question once, because one UDP packet can get lost.
const resendAfter = time.Second

// askDNS sends one question to one server. The Go resolver is not used: it
// follows the system configuration and hides whether the server answered.
func (t Tester) askDNS(ctx context.Context, server, host string) Test {
	start := time.Now()
	answer, detail := t.exchange(ctx, server, host)
	return Test{Answer: answer, Took: time.Since(start), Server: server, Detail: detail}
}

func (t Tester) exchange(ctx context.Context, server, host string) (Answer, string) {
	id := uint16(rand.Uint32())
	query, err := buildQuery(id, host)
	if err != nil {
		return Unknown, "name_not_valid"
	}
	conn, err := t.Dial(ctx, "udp", net.JoinHostPort(server, "53"))
	if err != nil {
		return dialAnswer(err), probe.ErrorCode(err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()

	buf := make([]byte, 1500)
	for range 2 {
		if _, err := conn.Write(query); err != nil {
			return dialAnswer(err), probe.ErrorCode(err)
		}
		conn.SetReadDeadline(time.Now().Add(resendAfter))
		for {
			n, err := conn.Read(buf)
			if ctx.Err() != nil {
				return Timeout, "timeout"
			}
			if err != nil {
				if code := probe.ErrorCode(err); code != "timeout" {
					return dialAnswer(err), code
				}
				break
			}
			if code, ok := replyCode(buf[:n], id); ok {
				if code == 0 {
					return OK, ""
				}
				return Failed, rcodeName(code)
			}
		}
	}
	// Wait for a late answer to the second question.
	conn.SetReadDeadline(time.Time{})
	if ctx.Err() == nil {
		if n, err := conn.Read(buf); err == nil {
			if code, ok := replyCode(buf[:n], id); ok && code == 0 {
				return OK, "slow"
			} else if ok {
				return Failed, rcodeName(code)
			}
		}
	}
	return Timeout, "timeout"
}

// buildQuery encodes a recursive question for the IPv4 address of host.
func buildQuery(id uint16, host string) ([]byte, error) {
	msg := binary.BigEndian.AppendUint16(nil, id)
	msg = append(msg, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0) // recursion desired, one question
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if len(label) == 0 || len(label) > 63 {
			return nil, errors.New("invalid host name")
		}
		msg = append(append(msg, byte(len(label))), label...)
	}
	if len(msg) > 12+254 {
		return nil, errors.New("host name too long")
	}
	return append(msg, 0, 0, 1, 0, 1), nil // end of name, type A, class IN
}

// replyCode returns the result code when msg answers question id.
func replyCode(msg []byte, id uint16) (int, bool) {
	if len(msg) < 12 || binary.BigEndian.Uint16(msg) != id || msg[2]&0x80 == 0 {
		return 0, false
	}
	return int(msg[3] & 0x0f), true
}

func rcodeName(code int) string {
	switch code {
	case 1:
		return "format_error"
	case 2:
		return "server_failure"
	case 3:
		return "name_not_found"
	case 5:
		return "query_refused"
	}
	return "code_" + strconv.Itoa(code)
}
