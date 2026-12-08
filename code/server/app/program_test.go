package app

import (
	"testing"

	"org.mutantcat.chickreomte/code/server/global"
)

func TestStartRejectsPartialTLSConfiguration(t *testing.T) {
	p := newProgram().setConfigure(&global.Configure{TLSKey: "key.pem"})
	if err := p.Start(nil); err == nil {
		t.Fatal("service started with a partial TLS configuration")
	}
}

func TestLoadCertificateRejectsInvalidCertificate(t *testing.T) {
	p := newProgram().setConfigure(&global.Configure{
		TLSKey: "missing-key.pem",
		TLSCrt: "missing-crt.pem",
	})
	if _, err := p.loadCertificate(); err == nil {
		t.Fatal("invalid TLS certificate pair was accepted")
	}
}

func TestStartRejectsInvalidCertificate(t *testing.T) {
	p := newProgram().setConfigure(&global.Configure{
		TLSKey: "missing-key.pem",
		TLSCrt: "missing-crt.pem",
	})
	if err := p.Start(nil); err == nil {
		t.Fatal("service started with an invalid TLS certificate")
	}
}
