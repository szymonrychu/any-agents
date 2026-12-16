package storetest_test

import (
	"testing"

	"github.com/szymonrychu/any-agents/internal/oidcsession"
	"github.com/szymonrychu/any-agents/internal/oidcsession/storetest"
)

func TestMemoryKeepsTheContract(t *testing.T) {
	storetest.Run(t, func(*testing.T) oidcsession.Store { return storetest.NewMemory() })
}
