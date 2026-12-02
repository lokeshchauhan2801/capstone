package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/pkg/response"
	"golang.org/x/time/rate"
)

// SecurityHeaders adds safe default headers to every response.
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		h.Set("Cache-Control", "no-store")
		c.Next()
	}
}

// CORS allows browser calls, with credentials, only from the listed origins.
// Requests from any other origin get no CORS headers, so browsers block them.
func CORS(allowedOrigins []string) gin.HandlerFunc {
	return cors.New(cors.Config{
		AllowOrigins:     allowedOrigins,
		AllowMethods:     []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete},
		AllowHeaders:     []string{"Authorization", "Content-Type"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	})
}

var errRateLimited = &response.AppError{
	Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many requests, try again later",
}

// RateLimit allows n requests per period from each client IP, and answers
// 429 after that. c.ClientIP() only believes X-Forwarded-For from the proxies
// set with SetTrustedProxies, so clients cannot fake their IP.
func RateLimit(n int, period time.Duration) gin.HandlerFunc {
	type visitor struct {
		limiter  *rate.Limiter
		lastSeen time.Time
	}
	var (
		mu        sync.Mutex
		visitors  = map[string]*visitor{}
		lastSweep = time.Now()
	)
	every := period / time.Duration(n)

	return func(c *gin.Context) {
		ip := c.ClientIP()
		now := time.Now()

		mu.Lock()
		// Forget idle clients now and then so the map cannot grow forever.
		if now.Sub(lastSweep) > period {
			for k, v := range visitors {
				if now.Sub(v.lastSeen) > period {
					delete(visitors, k)
				}
			}
			lastSweep = now
		}
		v, ok := visitors[ip]
		if !ok {
			v = &visitor{limiter: rate.NewLimiter(rate.Every(every), n)}
			visitors[ip] = v
		}
		v.lastSeen = now
		allowed := v.limiter.Allow()
		mu.Unlock()

		if !allowed {
			_ = c.Error(errRateLimited)
			c.Abort()
			return
		}
		c.Next()
	}
}
