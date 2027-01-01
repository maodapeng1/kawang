package http

import "github.com/gin-gonic/gin"

// RegisterRoutes mounts auto-team internal API (caller must apply rate limit / network controls).
func RegisterRoutes(group *gin.RouterGroup, handler *Handler) {
	if handler == nil {
		return
	}
	group.GET("/mailboxes", handler.ListMailboxes)
	group.GET("/mailboxes/by-email", handler.GetMailboxByEmail)
	group.POST("/mailboxes/reserve", handler.ReserveMailbox)
	group.POST("/mailboxes/release", handler.ReleaseMailbox)
	group.PUT("/mailboxes/mailbox-refresh-token", handler.WriteMailboxRefreshToken)
	group.POST("/mailboxes/reclassify", handler.Reclassify)
}