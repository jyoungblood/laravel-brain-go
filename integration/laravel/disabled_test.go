//go:build !braindev

package brainlaravel

import (
	"strings"
	"testing"
)

func TestOrdinaryBuildCannotRegisterBrain(t *testing.T) {
	err := New(Options{}).Register(nil)
	if err == nil || !strings.Contains(err.Error(), "braindev") {
		t.Fatalf("unexpected registration result: %v", err)
	}
}
