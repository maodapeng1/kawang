package autoteamwiring

import (
	"github.com/dujiao-next/internal/app/container"
	autoteamtransport "github.com/dujiao-next/internal/modules/autoteam/transport/http"
)

// NewHandler wires auto-team internal API.
func NewHandler(c *container.Container) *autoteamtransport.Handler {
	return autoteamtransport.NewHandler(c.AutoTeamService)
}