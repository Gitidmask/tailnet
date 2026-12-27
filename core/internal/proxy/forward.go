package proxy

import (
	"context"
	"errors"
	"net"

	"github.com/Gitidmask/tailnet/core/internal/config"
)

type forwardRuntime struct {
	listen    string
	target    string
	listener  net.Listener
	tracker   *connTracker
	listening bool
	err       string
}

type forwardHandle struct {
	listener net.Listener
	tracker  *connTracker
}

func makeForwardRuntimes(rules []config.Forward) []*forwardRuntime {
	runtimes := make([]*forwardRuntime, 0, len(rules))
	for _, rule := range rules {
		runtimes = append(runtimes, &forwardRuntime{
			listen: rule.Listen,
			target: rule.Target,
		})
	}
	return runtimes
}

func (s *Server) SetForwards(rules []config.Forward) {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	s.mu.Lock()
	handles := s.detachForwardsLocked()
	s.forwards = makeForwardRuntimes(rules)
	shouldStart := s.wanted && s.listening
	s.mu.Unlock()

	shutdownForwardHandles(handles)
	if shouldStart {
		s.startForwards()
	}
}

func (s *Server) SetProxyAuth(auth config.ProxyAuth) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	s.mu.Lock()
	configDir := s.configDir
	s.mu.Unlock()
	credentials, err := config.ResolveProxyAuth(auth, configDir)
	if err != nil {
		s.setAuth(credentials, err)
		s.mu.Lock()
		main := s.detachMainLocked()
		handles := s.detachForwardsLocked()
		s.mu.Unlock()
		shutdownMain(main)
		shutdownForwardHandles(handles)
		s.transport.CloseIdleConnections()
		return err
	}
	s.setAuth(credentials, nil)

	s.mu.Lock()
	shouldRestart := s.wanted && !s.listening
	address := s.address
	s.mu.Unlock()
	if shouldRestart {
		return s.startAllLocked(address)
	}
	return nil
}

func (s *Server) startForwards() {
	s.mu.Lock()
	runtimes := append([]*forwardRuntime(nil), s.forwards...)
	s.mu.Unlock()
	for _, runtime := range runtimes {
		s.startForward(runtime)
	}
}

func (s *Server) startForwardsIfNeeded() {
	s.mu.Lock()
	runtimes := append([]*forwardRuntime(nil), s.forwards...)
	s.mu.Unlock()
	for _, runtime := range runtimes {
		s.mu.Lock()
		alreadyListening := runtime.listener != nil
		s.mu.Unlock()
		if !alreadyListening {
			s.startForward(runtime)
		}
	}
}

func (s *Server) startForward(runtime *forwardRuntime) {
	listener, err := net.Listen("tcp", runtime.listen)
	s.mu.Lock()
	current := s.containsForwardLocked(runtime) && s.wanted && s.listening
	if !current {
		s.mu.Unlock()
		if listener != nil {
			_ = listener.Close()
		}
		return
	}
	if err != nil {
		runtime.listener = nil
		runtime.tracker = nil
		runtime.listening = false
		runtime.err = err.Error()
		listen := runtime.listen
		s.mu.Unlock()
		s.logf("proxy: forward listen %s: %v", listen, err)
		return
	}
	tracker := newConnTracker()
	runtime.listener = listener
	runtime.tracker = tracker
	runtime.listening = true
	runtime.err = ""
	s.mu.Unlock()

	go s.acceptForward(runtime, listener, tracker)
}

func (s *Server) containsForwardLocked(candidate *forwardRuntime) bool {
	for _, runtime := range s.forwards {
		if runtime == candidate {
			return true
		}
	}
	return false
}

func (s *Server) acceptForward(runtime *forwardRuntime, listener net.Listener, tracker *connTracker) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			s.mu.Lock()
			current := s.containsForwardLocked(runtime) && runtime.listener == listener
			if current {
				runtime.listening = false
				runtime.listener = nil
				runtime.tracker = nil
				runtime.err = err.Error()
			}
			s.mu.Unlock()
			if current && !errors.Is(err, net.ErrClosed) {
				s.logf("proxy: forward %s accept: %v", runtime.listen, err)
			}
			return
		}
		if !tracker.add(conn) {
			continue
		}
		clientConn := &trackedConn{Conn: conn, tracker: tracker}
		go s.handleForwardConn(runtime, clientConn, tracker)
	}
}

func (s *Server) handleForwardConn(runtime *forwardRuntime, clientConn net.Conn, tracker *connTracker) {
	defer clientConn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), s.dialTimeout)
	defer cancel()
	upstream, err := s.dialTarget(ctx, "tcp", runtime.target)
	if err != nil {
		s.logf("proxy: forward %s -> %s denied or failed: %v", runtime.listen, runtime.target, err)
		return
	}
	if !tracker.add(upstream) {
		_ = upstream.Close()
		return
	}
	upstreamConn := &trackedConn{Conn: upstream, tracker: tracker}
	defer upstreamConn.Close()
	tunnel(clientConn, upstreamConn)
}

func (s *Server) detachForwardsLocked() []forwardHandle {
	handles := make([]forwardHandle, 0, len(s.forwards))
	for _, runtime := range s.forwards {
		if runtime.listener != nil || runtime.tracker != nil {
			handles = append(handles, forwardHandle{
				listener: runtime.listener,
				tracker:  runtime.tracker,
			})
		}
		runtime.listener = nil
		runtime.tracker = nil
		runtime.listening = false
		runtime.err = ""
	}
	return handles
}

func shutdownForwardHandles(handles []forwardHandle) {
	for _, handle := range handles {
		if handle.listener != nil {
			_ = handle.listener.Close()
		}
		if handle.tracker != nil {
			handle.tracker.CloseAll()
		}
	}
}

func (s *Server) ForwardsStatus() []ForwardStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	statuses := make([]ForwardStatus, 0, len(s.forwards))
	for _, runtime := range s.forwards {
		statuses = append(statuses, ForwardStatus{
			Listen:    runtime.listen,
			Target:    runtime.target,
			Listening: runtime.listening,
			Error:     runtime.err,
		})
	}
	return statuses
}
