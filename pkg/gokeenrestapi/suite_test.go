package gokeenrestapi

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestGokeenrestapi(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Gokeenrestapi Suite")
}

// restySpecLogger keeps expected request diagnostics with the spec that emitted them.
type restySpecLogger struct{}

func (restySpecLogger) Errorf(format string, args ...any) {
	GinkgoWriter.Printf("ERROR RESTY "+format+"\n", args...)
}

func (restySpecLogger) Warnf(format string, args ...any) {
	GinkgoWriter.Printf("WARN RESTY "+format+"\n", args...)
}

func (restySpecLogger) Debugf(format string, args ...any) {
	GinkgoWriter.Printf("DEBUG RESTY "+format+"\n", args...)
}
