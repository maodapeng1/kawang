package httpserver

import (
	"fmt"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/app/httpserver/middleware"
	autoteamtransport "github.com/dujiao-next/internal/modules/autoteam/transport/http"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func registerAutoteamRoutes(apiV1 *gin.RouterGroup, _ *container.Container, handler *autoteamtransport.Handler, redisClient *redis.Client, redisPrefix string) {
	if handler == nil {
		return
	}
	rule := middleware.RateLimitRule{
		Prefix:        fmt.Sprintf("%s:rate:autoteam_internal", redisPrefix),
		WindowSeconds: 60,
		MaxRequests:   300,
		BlockSeconds:  30,
		MessageKey:    "error.rate_limited",
	}
	group := apiV1.Group("/internal/autoteam")
	group.Use(middleware.RateLimitMiddleware(redisClient, rule, middleware.KeyByIP))
	autoteamtransport.RegisterRoutes(group, handler)
}