package store_test

import (
	"testing"

	"github.com/szymonrychu/any-agents/internal/oidcsession"
	"github.com/szymonrychu/any-agents/internal/oidcsession/storetest"
	"github.com/szymonrychu/any-agents/internal/store"
	dbtest "github.com/szymonrychu/any-agents/internal/store/storetest"
)

func TestLoginsKeepTheSessionStoreContract(t *testing.T) {
	storetest.Run(t, func(t *testing.T) oidcsession.Store { return store.NewLogins(dbtest.New(t)) })
}
