package main

import (
	"github.com/leonisauro/castui/pkg/core"
)

// newHeadlessApplication demonstrates the only supported import boundary for
// an external host. Constructing it does not perform discovery.
func newHeadlessApplication() (*core.Core, error) {
	return core.New(core.Options{})
}

func main() {}
