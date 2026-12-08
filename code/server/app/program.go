package app

import (
	"crypto/tls"
	"fmt"
	"net"
	rt "runtime"

	"github.com/common-nighthawk/go-figure"
	"github.com/kardianos/service"
	"github.com/lwch/logging"
	"github.com/lwch/runtime"
	"org.mutantcat.chickreomte/code/server/global"
	"org.mutantcat.chickreomte/code/server/handler"
)

type program struct {
	cfg  *global.Configure
	cert *tls.Certificate
}

func newProgram() *program {
	return &program{}
}

func (p *program) setConfigure(cfg *global.Configure) *program {
	p.cfg = cfg
	return p
}

func (p *program) Start(s service.Service) error {
	if p.cfg != nil {
		cert, err := p.loadCertificate()
		if err != nil {
			return err
		}
		p.cert = cert
	}
	go p.run()
	return nil
}

func (p *program) run() {
	// initialize logging
	stdout := true
	if rt.GOOS == "windows" {
		stdout = false
	}
	logging.SetSizeRotate(logging.SizeRotateConfig{
		Dir:         p.cfg.LogDir,
		Name:        "chickreomte-svr",
		Size:        int64(p.cfg.LogSize.Bytes()),
		Rotate:      p.cfg.LogRotate,
		WriteStdout: stdout,
		WriteFile:   true,
	})
	defer logging.Flush()

	fg := figure.NewFigure("ChickReomte", "alligator2", false)
	figure.Write(&logging.DefaultLogger, fg)
	logging.DefaultLogger.Write(nil)

	// go func() {
	// 	http.ListenAndServe(":7878", nil)
	// }()

	l, err := p.listen()
	runtime.Assert(err)
	logging.Info("listen on %d", p.cfg.Listen)
	p.serve(l)
}

func (p *program) listen() (net.Listener, error) {
	enabled, err := p.cfg.TLSMode()
	if err != nil {
		return nil, err
	}
	addr := fmt.Sprintf(":%d", p.cfg.Listen)
	if !enabled {
		return net.Listen("tcp", addr)
	}
	cert := p.cert
	if cert == nil {
		loaded, err := tls.LoadX509KeyPair(p.cfg.TLSCrt, p.cfg.TLSKey)
		if err != nil {
			return nil, err
		}
		cert = &loaded
	}
	return tls.Listen("tcp", addr, &tls.Config{
		Certificates: []tls.Certificate{*cert},
		MinVersion:   tls.VersionTLS12,
	})
}

func (p *program) loadCertificate() (*tls.Certificate, error) {
	enabled, err := p.cfg.TLSMode()
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, nil
	}
	cert, err := tls.LoadX509KeyPair(p.cfg.TLSCrt, p.cfg.TLSKey)
	if err != nil {
		return nil, fmt.Errorf("load TLS certificate: %w", err)
	}
	return &cert, nil
}

func (p *program) Stop(s service.Service) error {
	return nil
}

func (p *program) serve(l net.Listener) {
	h := handler.New(p.cfg)
	for {
		conn, err := l.Accept()
		if err != nil {
			continue
		}
		go h.Handle(conn)
	}
}
