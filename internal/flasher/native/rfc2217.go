//go:build linux || darwin

package native

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

const rfc2217Scheme = "rfc2217"

const (
	telnetSE   = 240
	telnetSB   = 250
	telnetWill = 251
	telnetWont = 252
	telnetDo   = 253
	telnetDont = 254
	telnetIAC  = 255
)

const (
	telnetOptBinary          = 0
	telnetOptSuppressGoAhead = 3
	telnetOptComPort         = 44
)

const (
	rfc2217SetBaudRate = 1
	rfc2217SetDataSize = 2
	rfc2217SetParity   = 3
	rfc2217SetStopSize = 4
	rfc2217SetControl  = 5
)

const (
	rfc2217ParityNone  = 1
	rfc2217StopSize1   = 1
	rfc2217ControlNone = 1
	rfc2217DTRon       = 8
	rfc2217DTRoff      = 9
	rfc2217RTSon       = 11
	rfc2217RTSoff      = 12
)

type rfc2217Transport struct {
	conn           net.Conn
	readMu         sync.Mutex
	writeMu        sync.Mutex
	weRFC2217      bool
	theyRFC2217    bool
	weBinary       bool
	theyBinary     bool
	weSuppressGA   bool
	theySuppressGA bool
}

func isRFC2217Port(port string) bool {
	return strings.HasPrefix(strings.ToLower(port), rfc2217Scheme+"://")
}

func newRFC2217Transport(ctx context.Context, rawURL string) (*rfc2217Transport, error) {
	address, err := rfc2217Address(rawURL)
	if err != nil {
		return nil, err
	}

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("connect RFC2217 %s: %w", address, err)
	}
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetNoDelay(true)
	}

	t := &rfc2217Transport{conn: conn}
	if err := t.negotiate(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return t, nil
}

func rfc2217Address(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse RFC2217 URL: %w", err)
	}
	if strings.ToLower(u.Scheme) != rfc2217Scheme {
		return "", fmt.Errorf("unsupported RFC2217 URL scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return "", fmt.Errorf("RFC2217 URL must include host and port")
	}
	if _, _, err := net.SplitHostPort(u.Host); err != nil {
		return "", fmt.Errorf("RFC2217 URL must be in form rfc2217://host:port: %w", err)
	}
	return u.Host, nil
}

func (t *rfc2217Transport) Close() error {
	return t.conn.Close()
}

func (t *rfc2217Transport) SetBaud(baud uint32) error {
	payload := []byte{
		byte(baud >> 24),
		byte(baud >> 16),
		byte(baud >> 8),
		byte(baud),
	}
	if err := t.sendSubneg(rfc2217SetBaudRate, payload); err != nil {
		return err
	}
	if err := t.sendSubneg(rfc2217SetDataSize, []byte{8}); err != nil {
		return err
	}
	if err := t.sendSubneg(rfc2217SetParity, []byte{rfc2217ParityNone}); err != nil {
		return err
	}
	if err := t.sendSubneg(rfc2217SetStopSize, []byte{rfc2217StopSize1}); err != nil {
		return err
	}
	return t.sendSubneg(rfc2217SetControl, []byte{rfc2217ControlNone})
}

func (t *rfc2217Transport) SetDTRRTS(dtr, rts bool) error {
	dtrValue := byte(rfc2217DTRoff)
	if dtr {
		dtrValue = rfc2217DTRon
	}
	if err := t.sendSubneg(rfc2217SetControl, []byte{dtrValue}); err != nil {
		return err
	}

	rtsValue := byte(rfc2217RTSoff)
	if rts {
		rtsValue = rfc2217RTSon
	}
	return t.sendSubneg(rfc2217SetControl, []byte{rtsValue})
}

func (t *rfc2217Transport) ReadFull(buf []byte, timeout time.Duration) error {
	t.readMu.Lock()
	defer t.readMu.Unlock()

	deadline := time.Now().Add(timeout)
	for i := range buf {
		b, err := t.readDataByte(deadline)
		if err != nil {
			return err
		}
		buf[i] = b
	}
	return nil
}

func (t *rfc2217Transport) WriteFull(buf []byte, timeout time.Duration) error {
	if timeout > 0 {
		if err := t.conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
			return err
		}
	} else if err := t.conn.SetWriteDeadline(time.Time{}); err != nil {
		return err
	}

	t.writeMu.Lock()
	defer t.writeMu.Unlock()

	for _, b := range buf {
		if err := t.writeBytes([]byte{b}); err != nil {
			return err
		}
		if b == telnetIAC {
			if err := t.writeBytes([]byte{telnetIAC}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t *rfc2217Transport) FlushInput() error {
	t.readMu.Lock()
	defer t.readMu.Unlock()

	for {
		_, err := t.readDataByte(time.Now())
		if errorsIsTimeout(err) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (t *rfc2217Transport) negotiate() error {
	commands := [][2]byte{
		{telnetDo, telnetOptBinary},
		{telnetWill, telnetOptBinary},
		{telnetDo, telnetOptSuppressGoAhead},
		{telnetWill, telnetOptSuppressGoAhead},
		{telnetDo, telnetOptComPort},
		{telnetWill, telnetOptComPort},
	}
	for _, command := range commands {
		if err := t.sendCommand(command[0], command[1]); err != nil {
			return err
		}
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if t.weRFC2217 && t.theyRFC2217 {
			return nil
		}
		if err := t.processNegotiationByte(deadline); err != nil {
			if errorsIsTimeout(err) {
				break
			}
			return err
		}
	}
	if !t.weRFC2217 || !t.theyRFC2217 {
		return fmt.Errorf("remote does not seem to support RFC2217")
	}
	return nil
}

func (t *rfc2217Transport) sendCommand(command, option byte) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	return t.writeBytes([]byte{telnetIAC, command, option})
}

func (t *rfc2217Transport) sendSubneg(command byte, payload []byte) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()

	if err := t.writeBytes([]byte{telnetIAC, telnetSB, telnetOptComPort, command}); err != nil {
		return err
	}
	for _, b := range payload {
		if err := t.writeBytes([]byte{b}); err != nil {
			return err
		}
		if b == telnetIAC {
			if err := t.writeBytes([]byte{telnetIAC}); err != nil {
				return err
			}
		}
	}
	return t.writeBytes([]byte{telnetIAC, telnetSE})
}

func (t *rfc2217Transport) readDataByte(deadline time.Time) (byte, error) {
	for {
		b, err := t.readRawByte(deadline)
		if err != nil {
			return 0, err
		}
		if b != telnetIAC {
			return b, nil
		}

		command, err := t.readRawByte(deadline)
		if err != nil {
			return 0, err
		}
		if command == telnetIAC {
			return telnetIAC, nil
		}
		if err := t.handleTelnetCommand(command, deadline); err != nil {
			return 0, err
		}
	}
}

func (t *rfc2217Transport) processNegotiationByte(deadline time.Time) error {
	b, err := t.readRawByte(deadline)
	if err != nil {
		return err
	}
	if b != telnetIAC {
		return nil
	}

	command, err := t.readRawByte(deadline)
	if err != nil {
		return err
	}
	if command == telnetIAC {
		return nil
	}
	return t.handleTelnetCommand(command, deadline)
}

func (t *rfc2217Transport) handleTelnetCommand(command byte, deadline time.Time) error {
	switch command {
	case telnetSB:
		return t.skipSubneg(deadline)
	case telnetDo, telnetDont, telnetWill, telnetWont:
		option, err := t.readRawByte(deadline)
		if err != nil {
			return err
		}
		return t.replyNegotiation(command, option)
	default:
		return nil
	}
}

func (t *rfc2217Transport) readRawByte(deadline time.Time) (byte, error) {
	if err := t.conn.SetReadDeadline(deadline); err != nil {
		return 0, err
	}
	var b [1]byte
	_, err := io.ReadFull(t.conn, b[:])
	if errorsIsTimeout(err) {
		return 0, errTransportTimeout
	}
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func (t *rfc2217Transport) skipSubneg(deadline time.Time) error {
	seenIAC := false
	for {
		b, err := t.readRawByte(deadline)
		if err != nil {
			return err
		}
		if seenIAC {
			if b == telnetSE {
				return nil
			}
			seenIAC = b != telnetIAC
			continue
		}
		seenIAC = b == telnetIAC
	}
}

func (t *rfc2217Transport) replyNegotiation(command, option byte) error {
	switch command {
	case telnetDo:
		if supportedTelnetOption(option) {
			t.markLocalOption(option, true)
			return t.sendCommand(telnetWill, option)
		}
		t.markLocalOption(option, false)
		return t.sendCommand(telnetWont, option)
	case telnetWill:
		if supportedTelnetOption(option) {
			t.markRemoteOption(option, true)
			return t.sendCommand(telnetDo, option)
		}
		t.markRemoteOption(option, false)
		return t.sendCommand(telnetDont, option)
	case telnetDont:
		t.markLocalOption(option, false)
		return t.sendCommand(telnetWont, option)
	case telnetWont:
		t.markRemoteOption(option, false)
		return t.sendCommand(telnetDont, option)
	default:
		return nil
	}
}

func (t *rfc2217Transport) markLocalOption(option byte, active bool) {
	switch option {
	case telnetOptBinary:
		t.weBinary = active
	case telnetOptSuppressGoAhead:
		t.weSuppressGA = active
	case telnetOptComPort:
		t.weRFC2217 = active
	}
}

func (t *rfc2217Transport) markRemoteOption(option byte, active bool) {
	switch option {
	case telnetOptBinary:
		t.theyBinary = active
	case telnetOptSuppressGoAhead:
		t.theySuppressGA = active
	case telnetOptComPort:
		t.theyRFC2217 = active
	}
}

func supportedTelnetOption(option byte) bool {
	switch option {
	case telnetOptBinary, telnetOptSuppressGoAhead, telnetOptComPort:
		return true
	default:
		return false
	}
}

func (t *rfc2217Transport) writeBytes(buf []byte) error {
	for len(buf) > 0 {
		n, err := t.conn.Write(buf)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		buf = buf[n:]
	}
	return nil
}

func errorsIsTimeout(err error) bool {
	if err == nil {
		return false
	}
	if err == errTransportTimeout {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
