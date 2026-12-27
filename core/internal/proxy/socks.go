package proxy

import (
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

const socksHandshakeTimeout = 30 * time.Second

type socksHandshakeListener struct {
	net.Listener
	server *Server
}

func (l *socksHandshakeListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &socksHandshakeConn{
		Conn:   conn,
		server: l.server,
	}, nil
}

type socksHandshakeConn struct {
	net.Conn
	server *Server

	prepareOnce  sync.Once
	prepareErr   error
	readBuf      []byte
	discardWrite bool
	suppress     int
}

func (c *socksHandshakeConn) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	c.prepareOnce.Do(func() {
		c.prepareErr = c.prepare()
	})
	if c.prepareErr != nil {
		return 0, c.prepareErr
	}
	if len(c.readBuf) > 0 {
		read := copy(buffer, c.readBuf)
		c.readBuf = c.readBuf[read:]
		return read, nil
	}
	return c.Conn.Read(buffer)
}

func (c *socksHandshakeConn) Write(buffer []byte) (int, error) {
	if c.discardWrite {
		return len(buffer), nil
	}
	if c.suppress > 0 {
		if len(buffer) <= c.suppress {
			c.suppress -= len(buffer)
			return len(buffer), nil
		}
		buffer = buffer[c.suppress:]
		c.suppress = 0
	}
	return c.Conn.Write(buffer)
}

func (c *socksHandshakeConn) CloseWrite() error {
	closeWrite(c.Conn)
	return nil
}

func (c *socksHandshakeConn) prepare() error {
	if err := c.Conn.SetReadDeadline(time.Now().Add(socksHandshakeTimeout)); err != nil {
		c.discardWrite = true
		return err
	}
	defer func() {
		_ = c.Conn.SetReadDeadline(time.Time{})
	}()

	var header [2]byte
	if _, err := io.ReadFull(c.Conn, header[:]); err != nil {
		c.discardWrite = true
		return errors.New("failed to read SOCKS5 greeting")
	}
	if header[0] != 5 {
		c.discardWrite = true
		return errors.New("invalid SOCKS5 version")
	}
	if header[1] == 0 {
		c.discardWrite = true
		_ = c.writeRaw([]byte{5, 255})
		return errors.New("no SOCKS5 authentication methods offered")
	}
	methods := make([]byte, int(header[1]))
	if _, err := io.ReadFull(c.Conn, methods); err != nil {
		c.discardWrite = true
		return errors.New("failed to read SOCKS5 authentication methods")
	}

	auth := c.server.currentAuth()
	requiredMethod := byte(0)
	if auth.enabled {
		requiredMethod = 2
	}
	if !containsByte(methods, requiredMethod) {
		c.discardWrite = true
		_ = c.writeRaw([]byte{5, 255})
		return errors.New("no acceptable SOCKS5 authentication method")
	}
	if err := c.writeRaw([]byte{5, requiredMethod}); err != nil {
		c.discardWrite = true
		return fmt.Errorf("write SOCKS5 method reply: %w", err)
	}
	if auth.enabled {
		if err := c.authenticate(auth); err != nil {
			c.discardWrite = true
			return err
		}
	}

	var requestHeader [4]byte
	if _, err := io.ReadFull(c.Conn, requestHeader[:]); err != nil {
		c.discardWrite = true
		return errors.New("failed to read SOCKS5 request")
	}
	if requestHeader[0] != 5 {
		c.discardWrite = true
		_ = c.writeRaw(socksReply(1))
		return errors.New("invalid SOCKS5 request version")
	}
	if requestHeader[1] != 1 {
		c.discardWrite = true
		_ = c.writeRaw(socksReply(7))
		return errors.New("unsupported SOCKS5 command")
	}
	if requestHeader[3] != 1 && requestHeader[3] != 3 && requestHeader[3] != 4 {
		c.discardWrite = true
		_ = c.writeRaw(socksReply(8))
		return errors.New("unsupported SOCKS5 address type")
	}

	c.readBuf = append([]byte{5, 1, 0}, requestHeader[:]...)
	c.suppress = 2
	return nil
}

func (c *socksHandshakeConn) authenticate(auth authSnapshot) error {
	var header [2]byte
	if _, err := io.ReadFull(c.Conn, header[:]); err != nil {
		return errors.New("failed to read SOCKS5 auth header")
	}
	if header[0] != 1 {
		_ = c.writeRaw([]byte{1, 1})
		return errors.New("invalid SOCKS5 auth version")
	}
	username := make([]byte, int(header[1]))
	if _, err := io.ReadFull(c.Conn, username); err != nil {
		return errors.New("failed to read SOCKS5 auth username")
	}
	var passwordLength [1]byte
	if _, err := io.ReadFull(c.Conn, passwordLength[:]); err != nil {
		return errors.New("failed to read SOCKS5 auth password length")
	}
	password := make([]byte, int(passwordLength[0]))
	if _, err := io.ReadFull(c.Conn, password); err != nil {
		return errors.New("failed to read SOCKS5 auth password")
	}
	if !auth.matches(string(username), string(password)) {
		_ = c.writeRaw([]byte{1, 1})
		return errors.New("SOCKS5 authentication failed")
	}
	if err := c.writeRaw([]byte{1, 0}); err != nil {
		return fmt.Errorf("write SOCKS5 auth reply: %w", err)
	}
	return nil
}

func (c *socksHandshakeConn) writeRaw(data []byte) error {
	_, err := c.Conn.Write(data)
	return err
}

func containsByte(values []byte, want byte) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func socksReply(code byte) []byte {
	return []byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0}
}
