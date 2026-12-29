package sshkeys

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"

	"golang.org/x/crypto/ssh"
)

// Path is the way to a server that only others reach (doc 06 §63.3): this
// process enters each one, with its key and saved identity, and the last one
// opens the connection. The ssh's own ProxyJump is not used: it starts
// another ssh, without the protections of sshArgs. A nil Path is no path.
type Path struct {
	clients []*ssh.Client
	last    string // name of the last server
}

// Hop is one server of a path. Key is erased once used.
type Hop struct {
	Name string
	Target
	Key *Private
}

// OpenPath enters each server from the one before. All keys are erased when
// it returns.
func OpenPath(ctx context.Context, hops []Hop) (*Path, error) {
	defer func() {
		for _, h := range hops {
			h.Key.Wipe()
		}
	}()
	if len(hops) == 0 {
		return nil, nil
	}
	p := &Path{}
	for _, h := range hops {
		from := p
		if len(p.clients) == 0 {
			from = nil
		}
		c, err := Login(ctx, from, h.Target, h.Key)
		h.Key.Wipe()
		if err != nil {
			p.Close()
			if errors.Is(err, ErrLogin) {
				return nil, fmt.Errorf("%s, no caminho, não aceitou a chave dele para o usuário %s; teste a conexão com %s", h.Name, h.User, h.Name)
			}
			return nil, fmt.Errorf("em %s, no caminho: %w", h.Name, err)
		}
		p.clients, p.last = append(p.clients, c), h.Name
	}
	return p, nil
}

// Close leaves the servers, the last one first.
func (p *Path) Close() {
	if p == nil {
		return
	}
	for i := len(p.clients) - 1; i >= 0; i-- {
		_ = p.clients[i].Close()
	}
}

// dial connects to target from the end of the path.
func (p *Path) dial(ctx context.Context, target string) (net.Conn, error) {
	if p == nil {
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", target)
		if err != nil {
			return nil, &Unreachable{Addr: target}
		}
		return conn, nil
	}
	conn, err := p.clients[len(p.clients)-1].DialContext(ctx, "tcp", target)
	if err != nil {
		return nil, &Unreachable{Addr: target, From: p.last}
	}
	return conn, nil
}

// door is the local port where the system's ssh finds the end of the path. It
// takes one connection only.
func (p *Path) door(ctx context.Context, target string) (port int, closeDoor func(), err error) {
	dialCtx, cancel := context.WithTimeout(ctx, dialLimit)
	defer cancel()
	far, err := p.dial(dialCtx, target)
	if err != nil {
		return 0, nil, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		_ = far.Close()
		return 0, nil, errors.New("não foi possível preparar o caminho até o servidor")
	}
	go func() {
		near, err := ln.Accept()
		_ = ln.Close()
		if err != nil {
			_ = far.Close()
			return
		}
		go func() {
			_, _ = io.Copy(far, near)
			_ = far.Close()
		}()
		_, _ = io.Copy(near, far)
		_ = near.Close()
		_ = far.Close()
	}()
	return ln.Addr().(*net.TCPAddr).Port, func() { _ = ln.Close(); _ = far.Close() }, nil
}

// PortFree reports whether a port of this computer can be opened now.
func PortFree(port int) bool {
	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}
